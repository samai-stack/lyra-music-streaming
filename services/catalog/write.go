package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/twmb/franz-go/pkg/kgo"

	"lyra/pkg/bus"
	"lyra/pkg/events"
	"lyra/pkg/httpx"
	"lyra/pkg/ids"
	"lyra/pkg/rpc"
)

// ───────────── gRPC: права на трек ─────────────

func (a *app) Check(ctx context.Context, req *rpc.CheckRequest) (*rpc.CheckResponse, error) {
	out := &rpc.CheckResponse{Countries: []string{}, ArtistIDs: []string{}, Qualities: []int32{}}
	var qualities []int32
	err := a.db.QueryRow(ctx, `SELECT t.title, t.published AND NOT t.removed, t.countries, al.label_id,
			coalesce(m.hls_prefix, ''), coalesce(m.qualities, '{}'), coalesce(m.duration_ms, 0),
			coalesce(array_agg(ta.artist_id ORDER BY ta.ord) FILTER (WHERE ta.artist_id IS NOT NULL), '{}')
		FROM tracks t JOIN albums al ON al.id = t.album_id
		LEFT JOIN track_media m ON m.track_id = t.id AND m.ok
		LEFT JOIN track_artists ta ON ta.track_id = t.id
		WHERE t.id = $1 GROUP BY t.id, al.id, m.track_id`, req.TrackID).
		Scan(&out.Title, &out.Published, &out.Countries, &out.LabelID, &out.HLSPrefix, &qualities, &out.DurationMS, &out.ArtistIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	out.Exists = true
	out.Qualities = qualities
	return out, nil
}

func (a *app) invalidateRights(ctx context.Context, trackIDs ...string) {
	for _, id := range trackIDs {
		a.rds.Del(ctx, "rights:"+id)
	}
}

// ───────────── События ─────────────

func (a *app) onEvent(ctx context.Context, rec *kgo.Record) error {
	switch rec.Topic {
	case bus.TopicReleaseSubmitted:
		var e events.ReleaseSubmitted
		if err := bus.Unmarshal(rec, &e); err != nil {
			slog.Error("bad release.submitted", "err", err)
			return nil
		}
		return a.onSubmitted(ctx, e)
	case bus.TopicTranscodeDone:
		var e events.TranscodeCompleted
		if err := bus.Unmarshal(rec, &e); err != nil {
			return nil
		}
		_, err := a.db.Exec(ctx, `INSERT INTO track_media (track_id, ok, error, duration_ms, hls_prefix, qualities, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6, now())
			ON CONFLICT (track_id) DO UPDATE SET ok = $2, error = $3, duration_ms = $4, hls_prefix = $5, qualities = $6, updated_at = now()`,
			e.TrackID, e.OK, e.Error, e.DurationMS, e.HLSPrefix, e.Qualities)
		a.invalidateRights(ctx, e.TrackID)
		return err
	}
	return nil
}

// onSubmitted заводит релиз в каталоге со статусом «на модерации». Обработчик
// идемпотентен: повторная доставка события просто обновит те же строки.
func (a *app) onSubmitted(ctx context.Context, e events.ReleaseSubmitted) error {
	cover := ""
	if e.CoverKey != "" {
		cover = a.publicCDN + "/covers/" + e.CoverKey
	}
	date, err := time.Parse("2006-01-02", e.ReleaseDate)
	if err != nil {
		date = time.Now()
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO labels (id, name) VALUES ($1, $2) ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name`, e.LabelID, e.LabelName); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO artists (id, name, label_id) VALUES ($1, $2, $3) ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name`, e.ArtistID, e.ArtistName, e.LabelID); err != nil {
		return err
	}
	typ := e.Type
	if typ != "single" && typ != "ep" {
		typ = "album"
	}
	if _, err := tx.Exec(ctx, `INSERT INTO albums (id, title, type, artist_id, label_id, release_date, cover_url, genre, status, submitted_by, submitted_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'moderation',$9, now())
		ON CONFLICT (id) DO UPDATE SET title = $2, type = $3, release_date = $6, cover_url = $7, genre = $8,
			status = 'moderation', reject_reason = NULL, submitted_at = now()`,
		e.ReleaseID, e.Title, typ, e.ArtistID, e.LabelID, date, cover, e.Genre, e.OwnerUserID); err != nil {
		return err
	}
	for _, t := range e.Tracks {
		if t.Countries == nil {
			t.Countries = []string{}
		}
		_, err := tx.Exec(ctx, `INSERT INTO tracks (id, album_id, title, position, isrc, explicit, countries)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (id) DO UPDATE SET title = $3, position = $4, isrc = $5, explicit = $6, countries = $7`,
			t.TrackID, e.ReleaseID, t.Title, t.Position, t.ISRC, t.Explicit, t.Countries)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			// ISRC уже занят другим треком — релиз сразу возвращается лейблу.
			tx.Rollback(ctx)
			return a.autoReject(ctx, e, "ISRC "+t.ISRC+" уже используется другим треком")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO track_artists (track_id, artist_id, role, ord) VALUES ($1, $2, 'main', 0) ON CONFLICT DO NOTHING`, t.TrackID, e.ArtistID); err != nil {
			return err
		}
		for i, name := range t.Feat {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			var fid string
			err := tx.QueryRow(ctx, `SELECT id FROM artists WHERE lower(name) = lower($1) ORDER BY created_at LIMIT 1`, name).Scan(&fid)
			if errors.Is(err, pgx.ErrNoRows) {
				fid = ids.New("art")
				if _, err := tx.Exec(ctx, `INSERT INTO artists (id, name) VALUES ($1, $2)`, fid, name); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO track_artists (track_id, artist_id, role, ord) VALUES ($1, $2, 'feat', $3) ON CONFLICT DO NOTHING`, t.TrackID, fid, i+1); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

func (a *app) autoReject(ctx context.Context, e events.ReleaseSubmitted, reason string) error {
	date, _ := time.Parse("2006-01-02", e.ReleaseDate)
	_, err := a.db.Exec(ctx, `INSERT INTO albums (id, title, artist_id, label_id, release_date, status, reject_reason, submitted_by)
		VALUES ($1,$2,$3,$4,$5,'rejected',$6,$7)
		ON CONFLICT (id) DO UPDATE SET status = 'rejected', reject_reason = $6`,
		e.ReleaseID, e.Title, e.ArtistID, e.LabelID, date, reason, e.OwnerUserID)
	if err != nil {
		return err
	}
	return a.prod.Publish(ctx, bus.TopicReleaseModerated, e.ReleaseID, events.ReleaseModerated{ReleaseID: e.ReleaseID, Decision: "rejected", Reason: reason})
}

// ───────────── Администратор ─────────────

// GET /v1/admin/moderation/releases?status=pending — очередь релизов на проверку.
func (a *app) moderationQueue(w http.ResponseWriter, r *http.Request) error {
	status := r.URL.Query().Get("status")
	switch status {
	case "", "pending":
		status = "moderation"
	case "approved", "rejected", "published", "removed":
	default:
		return httpx.BadRequest("Неизвестный статус")
	}
	limit := httpx.Limit(r, 20, 100)
	cursor := r.URL.Query().Get("cursor")
	rows, err := a.db.Query(r.Context(), `SELECT id FROM albums WHERE status = $1 AND ($2 = '' OR id > $2) ORDER BY id LIMIT $3`, status, cursor, limit+1)
	if err != nil {
		return err
	}
	var idsList []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		idsList = append(idsList, id)
	}
	rows.Close()
	next := ""
	if len(idsList) > limit {
		idsList = idsList[:limit]
		next = idsList[limit-1]
	}
	type item struct {
		*album
		RejectReason *string    `json:"reject_reason,omitempty"`
		SubmittedAt  time.Time  `json:"submitted_at"`
		ModeratedAt  *time.Time `json:"moderated_at,omitempty"`
		MediaErrors  []string   `json:"media_errors"`
	}
	items := []item{}
	for _, id := range idsList {
		al, err := a.loadAlbum(r.Context(), id)
		if err != nil {
			return err
		}
		it := item{album: al, MediaErrors: []string{}}
		_ = a.db.QueryRow(r.Context(), `SELECT reject_reason, submitted_at, moderated_at FROM albums WHERE id = $1`, id).Scan(&it.RejectReason, &it.SubmittedAt, &it.ModeratedAt)
		for _, t := range al.Tracks {
			if !t.MediaReady {
				it.MediaErrors = append(it.MediaErrors, fmt.Sprintf("Трек %d «%s»: аудио ещё не перекодировано", t.Position, t.Title))
			}
		}
		items = append(items, it)
	}
	httpx.JSON(w, 200, map[string]any{"items": items, "next_cursor": next})
	return nil
}

// POST /v1/admin/releases/{id}/decision — одобрить или отклонить релиз с причиной.
func (a *app) decision(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Decision string `json:"decision"` // approve | reject
		Reason   string `json:"reason"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	id := chi.URLParam(r, "id")
	var status, decision string
	switch in.Decision {
	case "approve", "approved":
		status, decision = "approved", "approved"
	case "reject", "rejected":
		if strings.TrimSpace(in.Reason) == "" {
			return httpx.BadRequest("Укажите причину отказа")
		}
		status, decision = "rejected", "rejected"
	default:
		return httpx.BadRequest("decision: approve или reject")
	}
	tag, err := a.db.Exec(r.Context(), `UPDATE albums SET status = $2, reject_reason = NULLIF($3,''), moderated_at = now(), moderated_by = $4
		WHERE id = $1 AND status = 'moderation'`, id, status, in.Reason, httpx.Who(r).UserID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.E(409, "NOT_IN_MODERATION", "Релиз не находится на модерации")
	}
	if err := a.prod.Publish(r.Context(), bus.TopicReleaseModerated, id, events.ReleaseModerated{ReleaseID: id, Decision: decision, Reason: in.Reason}); err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]string{"id": id, "status": status})
	return nil
}

// PUT /v1/admin/tracks/{id}/territories — страны, где трек доступен по лицензии.
func (a *app) territories(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Countries []string `json:"countries"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	clean := []string{}
	for _, c := range in.Countries {
		c = strings.ToUpper(strings.TrimSpace(c))
		if len(c) != 2 {
			return httpx.BadRequest("Код страны — две буквы ISO 3166 (KZ, RU, US…)")
		}
		clean = append(clean, c)
	}
	id := chi.URLParam(r, "id")
	tag, err := a.db.Exec(r.Context(), `UPDATE tracks SET countries = $2 WHERE id = $1`, id, clean)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.ErrNotFound
	}
	// Права — CP (этап 7.1): кэш у Playback сбрасываем сразу, а не ждём часа.
	a.invalidateRights(r.Context(), id)
	httpx.JSON(w, 200, map[string]any{"track_id": id, "countries": clean})
	return nil
}

// DELETE /v1/admin/tracks/{id} — снять трек по требованию правообладателя.
func (a *app) removeTrack(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Reason string `json:"reason"`
	}
	_ = httpx.Decode(r, &in)
	id := chi.URLParam(r, "id")
	tag, err := a.db.Exec(r.Context(), `UPDATE tracks SET removed = true WHERE id = $1 AND NOT removed`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.ErrNotFound
	}
	a.invalidateRights(r.Context(), id)
	// Library уберёт трек из плейлистов и коллекций, Search — из индекса.
	if err := a.prod.Publish(r.Context(), bus.TopicTrackRemoved, id, events.TrackRemoved{TrackID: id, Reason: in.Reason}); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
