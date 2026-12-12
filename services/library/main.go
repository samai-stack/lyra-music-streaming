// Сервис Library: плейлисты, лайки, подписки на исполнителей (С5, С6, С8).
// Хранилище — ScyllaDB: много записей, доступ всегда по ключу пользователя или плейлиста,
// запись принимается даже при сбое части узлов (AP, этап 7.1).
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gocql/gocql"
	"github.com/twmb/franz-go/pkg/kgo"

	"lyra/pkg/bus"
	"lyra/pkg/cfg"
	"lyra/pkg/cql"
	"lyra/pkg/events"
	"lyra/pkg/httpx"
	"lyra/pkg/ids"
)

type app struct {
	s      *gocql.Session
	webURL string
}

func main() {
	c := cfg.Load()
	ctx := context.Background()
	a := &app{s: cql.Connect(cfg.Str("SCYLLA_HOSTS", "scylla"), "lyra_library"), webURL: cfg.Str("PUBLIC_WEB", "http://localhost:5173")}
	go bus.Consume(ctx, c.Brokers, "library", []string{bus.TopicReleasePublished, bus.TopicTrackRemoved}, a.onEvent)

	r := httpx.Base("library")
	r.Route("/v1", func(r chi.Router) {
		r.Method("GET", "/shared/{token}", httpx.H(a.shared))
		r.Method("GET", "/playlists/{id}", httpx.H(a.getPlaylist))
		r.Group(func(r chi.Router) {
			r.Use(httpx.Auth())
			r.Method("POST", "/playlists", httpx.H(a.createPlaylist))
			r.Method("PATCH", "/playlists/{id}", httpx.H(a.patchPlaylist))
			r.Method("DELETE", "/playlists/{id}", httpx.H(a.deletePlaylist))
			r.Method("PATCH", "/playlists/{id}/tracks", httpx.H(a.patchTracks))
			r.Method("POST", "/playlists/{id}/share-link", httpx.H(a.shareLink))
			r.Method("GET", "/me/playlists", httpx.H(a.myPlaylists))

			r.Method("GET", "/me/likes", httpx.H(a.listLikes))
			r.Method("GET", "/me/likes/contains", httpx.H(a.likesContain))
			r.Method("PUT", "/me/likes/{track_id}", httpx.H(a.like))
			r.Method("DELETE", "/me/likes/{track_id}", httpx.H(a.unlike))

			r.Method("GET", "/me/follows", httpx.H(a.listFollows))
			r.Method("GET", "/me/follows/contains", httpx.H(a.followsContain))
			r.Method("PUT", "/me/follows/{artist_id}", httpx.H(a.follow))
			r.Method("DELETE", "/me/follows/{artist_id}", httpx.H(a.unfollow))
		})
	})
	r.Method("GET", "/internal/artists/{id}/followers", httpx.H(a.followers))
	httpx.Serve(c.Addr, r)
}

// ───────────── Карточки треков ─────────────

func (a *app) cards(ctx context.Context, trackIDs []string) map[string]*events.TrackCard {
	out := map[string]*events.TrackCard{}
	if len(trackIDs) == 0 {
		return out
	}
	iter := a.s.Query(`SELECT track_id, card, removed FROM track_cards WHERE track_id IN ?`, uniq(trackIDs)).WithContext(ctx).Iter()
	var id, raw string
	var removed bool
	for iter.Scan(&id, &raw, &removed) {
		if removed {
			continue
		}
		var c events.TrackCard
		if json.Unmarshal([]byte(raw), &c) == nil {
			out[id] = &c
		}
	}
	_ = iter.Close()
	return out
}

// ───────────── Плейлисты ─────────────

type playlist struct {
	ID          string    `json:"id"`
	OwnerID     string    `json:"owner_id"`
	OwnerName   string    `json:"owner_name"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	IsPublic    bool      `json:"is_public"`
	ShareToken  string    `json:"share_token,omitempty"`
	CoverURL    string    `json:"cover_url"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type entry struct {
	EntryID  string            `json:"entry_id"`
	Position float64           `json:"position"`
	AddedAt  time.Time         `json:"added_at"`
	Track    *events.TrackCard `json:"track"`
}

func (a *app) loadPlaylist(ctx context.Context, id string) (*playlist, error) {
	p := &playlist{}
	err := a.s.Query(`SELECT playlist_id, owner_id, owner_name, title, description, is_public, share_token, cover_url, created_at, updated_at
		FROM playlists WHERE playlist_id = ?`, id).WithContext(ctx).
		Scan(&p.ID, &p.OwnerID, &p.OwnerName, &p.Title, &p.Description, &p.IsPublic, &p.ShareToken, &p.CoverURL, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, gocql.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	return p, err
}

func (a *app) ownPlaylist(r *http.Request) (*playlist, error) {
	p, err := a.loadPlaylist(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return nil, err
	}
	if p.OwnerID != httpx.Who(r).UserID {
		return nil, httpx.ErrForbidden
	}
	return p, nil
}

func (a *app) createPlaylist(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		IsPublic    bool   `json:"is_public"`
		OwnerName   string `json:"owner_name"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Title) == "" {
		in.Title = "Новый плейлист"
	}
	who := httpx.Who(r)
	now := time.Now().UTC()
	p := &playlist{ID: ids.New("pl"), OwnerID: who.UserID, OwnerName: in.OwnerName, Title: strings.TrimSpace(in.Title),
		Description: in.Description, IsPublic: in.IsPublic, CreatedAt: now, UpdatedAt: now}
	b := a.s.NewBatch(gocql.LoggedBatch).WithContext(r.Context())
	b.Query(`INSERT INTO playlists (playlist_id, owner_id, owner_name, title, description, is_public, share_token, cover_url, created_at, updated_at)
		VALUES (?,?,?,?,?,?,'','',?,?)`, p.ID, p.OwnerID, p.OwnerName, p.Title, p.Description, p.IsPublic, now, now)
	b.Query(`INSERT INTO playlists_by_user (user_id, playlist_id, title) VALUES (?,?,?)`, who.UserID, p.ID, p.Title)
	if err := a.s.ExecuteBatch(b); err != nil {
		return err
	}
	httpx.JSON(w, 201, p)
	return nil
}

func (a *app) patchPlaylist(w http.ResponseWriter, r *http.Request) error {
	p, err := a.ownPlaylist(r)
	if err != nil {
		return err
	}
	var in struct {
		Title       *string `json:"title"`
		Description *string `json:"description"`
		IsPublic    *bool   `json:"is_public"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.Title != nil && strings.TrimSpace(*in.Title) != "" {
		p.Title = strings.TrimSpace(*in.Title)
	}
	if in.Description != nil {
		p.Description = *in.Description
	}
	if in.IsPublic != nil {
		p.IsPublic = *in.IsPublic
	}
	p.UpdatedAt = time.Now().UTC()
	b := a.s.NewBatch(gocql.LoggedBatch).WithContext(r.Context())
	b.Query(`UPDATE playlists SET title = ?, description = ?, is_public = ?, updated_at = ? WHERE playlist_id = ?`, p.Title, p.Description, p.IsPublic, p.UpdatedAt, p.ID)
	b.Query(`UPDATE playlists_by_user SET title = ? WHERE user_id = ? AND playlist_id = ?`, p.Title, p.OwnerID, p.ID)
	if err := a.s.ExecuteBatch(b); err != nil {
		return err
	}
	httpx.JSON(w, 200, p)
	return nil
}

func (a *app) deletePlaylist(w http.ResponseWriter, r *http.Request) error {
	p, err := a.ownPlaylist(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	entries, err := a.entries(ctx, p.ID, "", 100000)
	if err != nil {
		return err
	}
	for _, e := range entries {
		_ = a.s.Query(`DELETE FROM playlists_by_track WHERE track_id = ? AND playlist_id = ? AND entry_id = ?`, e.trackID, p.ID, e.EntryID).WithContext(ctx).Exec()
	}
	b := a.s.NewBatch(gocql.LoggedBatch).WithContext(ctx)
	b.Query(`DELETE FROM playlists WHERE playlist_id = ?`, p.ID)
	b.Query(`DELETE FROM playlists_by_user WHERE user_id = ? AND playlist_id = ?`, p.OwnerID, p.ID)
	b.Query(`DELETE FROM playlist_tracks WHERE playlist_id = ?`, p.ID)
	b.Query(`DELETE FROM playlist_entries WHERE playlist_id = ?`, p.ID)
	if p.ShareToken != "" {
		b.Query(`DELETE FROM playlist_by_share WHERE share_token = ?`, p.ShareToken)
	}
	if err := a.s.ExecuteBatch(b); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

type rawEntry struct {
	entry
	trackID string
}

func (a *app) entries(ctx context.Context, playlistID, cursor string, limit int) ([]rawEntry, error) {
	var iter *gocql.Iter
	if cursor != "" {
		parts := strings.SplitN(cursor, "|", 2)
		pos, err := strconv.ParseFloat(parts[0], 64)
		if err != nil || len(parts) != 2 {
			return nil, httpx.BadRequest("Некорректный cursor")
		}
		// Курсор — (позиция, entry_id) последней строки: при вставке трека строки не сдвигаются.
		iter = a.s.Query(`SELECT position, entry_id, track_id, added_at FROM playlist_tracks
			WHERE playlist_id = ? AND (position, entry_id) > (?, ?) LIMIT ?`, playlistID, pos, parts[1], limit).WithContext(ctx).Iter()
	} else {
		iter = a.s.Query(`SELECT position, entry_id, track_id, added_at FROM playlist_tracks WHERE playlist_id = ? LIMIT ?`, playlistID, limit).WithContext(ctx).Iter()
	}
	var out []rawEntry
	var e rawEntry
	for iter.Scan(&e.Position, &e.EntryID, &e.trackID, &e.AddedAt) {
		out = append(out, e)
	}
	return out, iter.Close()
}

func (a *app) canRead(p *playlist, who httpx.Identity, token string) bool {
	return p.IsPublic || p.OwnerID == who.UserID || (token != "" && token == p.ShareToken) || who.Role == "admin"
}

// GET /v1/playlists/{id}?cursor=...&limit=50 — плейлист с треками постранично.
func (a *app) getPlaylist(w http.ResponseWriter, r *http.Request) error {
	p, err := a.loadPlaylist(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	if !a.canRead(p, httpx.Who(r), r.URL.Query().Get("share")) {
		return httpx.ErrNotFound
	}
	return a.writePlaylist(w, r, p)
}

func (a *app) writePlaylist(w http.ResponseWriter, r *http.Request, p *playlist) error {
	if p.OwnerID != httpx.Who(r).UserID {
		p.ShareToken = ""
	}
	limit := httpx.Limit(r, 100, 500)
	raw, err := a.entries(r.Context(), p.ID, r.URL.Query().Get("cursor"), limit+1)
	if err != nil {
		return err
	}
	next := ""
	if len(raw) > limit {
		raw = raw[:limit]
		last := raw[limit-1]
		next = strconv.FormatFloat(last.Position, 'g', -1, 64) + "|" + last.EntryID
	}
	idsList := make([]string, len(raw))
	for i, e := range raw {
		idsList[i] = e.trackID
	}
	cards := a.cards(r.Context(), idsList)
	items := []entry{}
	for _, e := range raw {
		if c := cards[e.trackID]; c != nil {
			e.Track = c
			items = append(items, e.entry)
		}
	}
	var total int
	_ = a.s.Query(`SELECT count(*) FROM playlist_entries WHERE playlist_id = ?`, p.ID).WithContext(r.Context()).Scan(&total)
	httpx.JSON(w, 200, map[string]any{"playlist": p, "tracks": items, "total": total, "next_cursor": next})
	return nil
}

// GET /v1/shared/{token} — плейлист по ссылке открывается без входа.
func (a *app) shared(w http.ResponseWriter, r *http.Request) error {
	var id string
	err := a.s.Query(`SELECT playlist_id FROM playlist_by_share WHERE share_token = ?`, chi.URLParam(r, "token")).WithContext(r.Context()).Scan(&id)
	if errors.Is(err, gocql.ErrNotFound) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	p, err := a.loadPlaylist(r.Context(), id)
	if err != nil {
		return err
	}
	return a.writePlaylist(w, r, p)
}

func (a *app) shareLink(w http.ResponseWriter, r *http.Request) error {
	p, err := a.ownPlaylist(r)
	if err != nil {
		return err
	}
	if p.ShareToken == "" {
		b := make([]byte, 12)
		_, _ = rand.Read(b)
		p.ShareToken = hex.EncodeToString(b)
		batch := a.s.NewBatch(gocql.LoggedBatch).WithContext(r.Context())
		batch.Query(`UPDATE playlists SET share_token = ? WHERE playlist_id = ?`, p.ShareToken, p.ID)
		batch.Query(`INSERT INTO playlist_by_share (share_token, playlist_id) VALUES (?, ?)`, p.ShareToken, p.ID)
		if err := a.s.ExecuteBatch(batch); err != nil {
			return err
		}
	}
	httpx.JSON(w, 200, map[string]string{"token": p.ShareToken, "url": a.webURL + "/shared/" + p.ShareToken})
	return nil
}

func (a *app) myPlaylists(w http.ResponseWriter, r *http.Request) error {
	iter := a.s.Query(`SELECT playlist_id FROM playlists_by_user WHERE user_id = ?`, httpx.Who(r).UserID).WithContext(r.Context()).Iter()
	var id string
	items := []*playlist{}
	for iter.Scan(&id) {
		if p, err := a.loadPlaylist(r.Context(), id); err == nil {
			items = append(items, p)
		}
	}
	if err := iter.Close(); err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"items": items})
	return nil
}

// PATCH /v1/playlists/{id}/tracks — несколько правок одним запросом (этап 8.3).
// Трек адресуется по entry_id: один трек может стоять в плейлисте дважды.
func (a *app) patchTracks(w http.ResponseWriter, r *http.Request) error {
	p, err := a.ownPlaylist(r)
	if err != nil {
		return err
	}
	var in struct {
		Ops []struct {
			Op       string   `json:"op"`
			EntryID  string   `json:"entry_id"`
			TrackID  string   `json:"track_id"`
			Position *float64 `json:"position"`
			After    *string  `json:"after"` // альтернатива position: вставить после entry_id ("" — в начало)
		} `json:"ops"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if len(in.Ops) == 0 || len(in.Ops) > 100 {
		return httpx.BadRequest("ops: от 1 до 100 операций")
	}
	ctx := r.Context()
	now := time.Now().UTC()
	added := []map[string]any{}
	for _, op := range in.Ops {
		switch op.Op {
		case "add":
			if op.TrackID == "" {
				return httpx.BadRequest("add: нужен track_id")
			}
			if len(a.cards(ctx, []string{op.TrackID})) == 0 {
				return httpx.E(404, "TRACK_NOT_FOUND", "Трек не найден в каталоге")
			}
			pos, err := a.resolvePosition(ctx, p.ID, op.Position, op.After)
			if err != nil {
				return err
			}
			eid := ids.New("e")
			b := a.s.NewBatch(gocql.LoggedBatch).WithContext(ctx)
			b.Query(`INSERT INTO playlist_tracks (playlist_id, position, entry_id, track_id, added_at) VALUES (?,?,?,?,?)`, p.ID, pos, eid, op.TrackID, now)
			b.Query(`INSERT INTO playlist_entries (playlist_id, entry_id, position) VALUES (?,?,?)`, p.ID, eid, pos)
			b.Query(`INSERT INTO playlists_by_track (track_id, playlist_id, entry_id) VALUES (?,?,?)`, op.TrackID, p.ID, eid)
			if err := a.s.ExecuteBatch(b); err != nil {
				return err
			}
			added = append(added, map[string]any{"entry_id": eid, "track_id": op.TrackID, "position": pos})
		case "move":
			old, trackID, err := a.entryPos(ctx, p.ID, op.EntryID)
			if err != nil {
				return err
			}
			pos, err := a.resolvePosition(ctx, p.ID, op.Position, op.After)
			if err != nil {
				return err
			}
			b := a.s.NewBatch(gocql.LoggedBatch).WithContext(ctx)
			b.Query(`DELETE FROM playlist_tracks WHERE playlist_id = ? AND position = ? AND entry_id = ?`, p.ID, old, op.EntryID)
			b.Query(`INSERT INTO playlist_tracks (playlist_id, position, entry_id, track_id, added_at) VALUES (?,?,?,?,?)`, p.ID, pos, op.EntryID, trackID, now)
			b.Query(`UPDATE playlist_entries SET position = ? WHERE playlist_id = ? AND entry_id = ?`, pos, p.ID, op.EntryID)
			if err := a.s.ExecuteBatch(b); err != nil {
				return err
			}
		case "remove":
			old, trackID, err := a.entryPos(ctx, p.ID, op.EntryID)
			if errors.Is(err, httpx.ErrNotFound) {
				continue // удаление идемпотентно
			}
			if err != nil {
				return err
			}
			a.removeEntry(ctx, p.ID, op.EntryID, old, trackID)
		default:
			return httpx.BadRequest("op: add, move или remove")
		}
	}
	if err := a.s.Query(`UPDATE playlists SET updated_at = ? WHERE playlist_id = ?`, now, p.ID).WithContext(ctx).Exec(); err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"playlist_id": p.ID, "updated_at": now, "added": added})
	return nil
}

func (a *app) removeEntry(ctx context.Context, playlistID, entryID string, pos float64, trackID string) {
	b := a.s.NewBatch(gocql.LoggedBatch).WithContext(ctx)
	b.Query(`DELETE FROM playlist_tracks WHERE playlist_id = ? AND position = ? AND entry_id = ?`, playlistID, pos, entryID)
	b.Query(`DELETE FROM playlist_entries WHERE playlist_id = ? AND entry_id = ?`, playlistID, entryID)
	b.Query(`DELETE FROM playlists_by_track WHERE track_id = ? AND playlist_id = ? AND entry_id = ?`, trackID, playlistID, entryID)
	if err := a.s.ExecuteBatch(b); err != nil {
		slog.Error("remove entry", "err", err)
	}
}

func (a *app) entryPos(ctx context.Context, playlistID, entryID string) (float64, string, error) {
	var pos float64
	if err := a.s.Query(`SELECT position FROM playlist_entries WHERE playlist_id = ? AND entry_id = ?`, playlistID, entryID).WithContext(ctx).Scan(&pos); err != nil {
		if errors.Is(err, gocql.ErrNotFound) {
			return 0, "", httpx.ErrNotFound
		}
		return 0, "", err
	}
	var trackID string
	if err := a.s.Query(`SELECT track_id FROM playlist_tracks WHERE playlist_id = ? AND position = ? AND entry_id = ?`, playlistID, pos, entryID).WithContext(ctx).Scan(&trackID); err != nil {
		return 0, "", err
	}
	return pos, trackID, nil
}

// resolvePosition: явная позиция, «после entry_id» или в конец.
func (a *app) resolvePosition(ctx context.Context, playlistID string, pos *float64, after *string) (float64, error) {
	if pos != nil {
		return *pos, nil
	}
	if after != nil {
		if *after == "" { // в начало
			var first float64
			err := a.s.Query(`SELECT position FROM playlist_tracks WHERE playlist_id = ? LIMIT 1`, playlistID).WithContext(ctx).Scan(&first)
			if errors.Is(err, gocql.ErrNotFound) {
				return Between(0, false, 0, false), nil
			}
			return Between(0, false, first, true), err
		}
		prev, _, err := a.entryPos(ctx, playlistID, *after)
		if err != nil {
			return 0, err
		}
		var next float64
		err = a.s.Query(`SELECT position FROM playlist_tracks WHERE playlist_id = ? AND position > ? LIMIT 1`, playlistID, prev).WithContext(ctx).Scan(&next)
		if errors.Is(err, gocql.ErrNotFound) {
			return Between(prev, true, 0, false), nil
		}
		if err != nil {
			return 0, err
		}
		if NeedsRebalance(prev, next) {
			return 0, httpx.E(409, "REBALANCE_NEEDED", "Слишком много вставок подряд, передайте явную позицию")
		}
		return Between(prev, true, next, true), nil
	}
	var last float64
	err := a.s.Query(`SELECT position FROM playlist_tracks WHERE playlist_id = ? ORDER BY position DESC, entry_id DESC LIMIT 1`, playlistID).WithContext(ctx).Scan(&last)
	if errors.Is(err, gocql.ErrNotFound) {
		return Between(0, false, 0, false), nil
	}
	return Between(last, true, 0, false), err
}

// ───────────── Лайки (С6) ─────────────

// PUT /v1/me/likes/{track_id} — идемпотентно: составной ключ (user_id, track_id).
func (a *app) like(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	trackID := chi.URLParam(r, "track_id")
	ctx := r.Context()
	var existing time.Time
	if err := a.s.Query(`SELECT liked_at FROM likes WHERE user_id = ? AND track_id = ?`, who.UserID, trackID).WithContext(ctx).Scan(&existing); err == nil {
		w.WriteHeader(204)
		return nil
	}
	if len(a.cards(ctx, []string{trackID})) == 0 {
		return httpx.E(404, "TRACK_NOT_FOUND", "Трек не найден в каталоге")
	}
	now := time.Now().UTC()
	b := a.s.NewBatch(gocql.LoggedBatch).WithContext(ctx)
	b.Query(`INSERT INTO likes (user_id, track_id, liked_at) VALUES (?,?,?)`, who.UserID, trackID, now)
	b.Query(`INSERT INTO likes_by_time (user_id, liked_at, track_id) VALUES (?,?,?)`, who.UserID, now, trackID)
	b.Query(`INSERT INTO likes_by_track (track_id, user_id) VALUES (?,?)`, trackID, who.UserID)
	if err := a.s.ExecuteBatch(b); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func (a *app) unlike(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	a.removeLike(r.Context(), who.UserID, chi.URLParam(r, "track_id"))
	w.WriteHeader(204)
	return nil
}

func (a *app) removeLike(ctx context.Context, userID, trackID string) {
	var at time.Time
	if err := a.s.Query(`SELECT liked_at FROM likes WHERE user_id = ? AND track_id = ?`, userID, trackID).WithContext(ctx).Scan(&at); err != nil {
		return
	}
	b := a.s.NewBatch(gocql.LoggedBatch).WithContext(ctx)
	b.Query(`DELETE FROM likes WHERE user_id = ? AND track_id = ?`, userID, trackID)
	b.Query(`DELETE FROM likes_by_time WHERE user_id = ? AND liked_at = ? AND track_id = ?`, userID, at, trackID)
	b.Query(`DELETE FROM likes_by_track WHERE track_id = ? AND user_id = ?`, trackID, userID)
	_ = a.s.ExecuteBatch(b)
}

// GET /v1/me/likes?cursor= — коллекция, новые сверху.
func (a *app) listLikes(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	limit := httpx.Limit(r, 50, 200)
	var iter *gocql.Iter
	if c := r.URL.Query().Get("cursor"); c != "" {
		ms, err := strconv.ParseInt(c, 10, 64)
		if err != nil {
			return httpx.BadRequest("Некорректный cursor")
		}
		iter = a.s.Query(`SELECT liked_at, track_id FROM likes_by_time WHERE user_id = ? AND liked_at < ? LIMIT ?`, who.UserID, time.UnixMilli(ms), limit+1).WithContext(r.Context()).Iter()
	} else {
		iter = a.s.Query(`SELECT liked_at, track_id FROM likes_by_time WHERE user_id = ? LIMIT ?`, who.UserID, limit+1).WithContext(r.Context()).Iter()
	}
	type liked struct {
		at time.Time
		id string
	}
	var rows []liked
	var l liked
	for iter.Scan(&l.at, &l.id) {
		rows = append(rows, l)
	}
	if err := iter.Close(); err != nil {
		return err
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = fmt.Sprint(rows[limit-1].at.UnixMilli())
	}
	idsList := make([]string, len(rows))
	for i, x := range rows {
		idsList[i] = x.id
	}
	cards := a.cards(r.Context(), idsList)
	type item struct {
		LikedAt time.Time         `json:"liked_at"`
		Track   *events.TrackCard `json:"track"`
	}
	items := []item{}
	for _, x := range rows {
		if c := cards[x.id]; c != nil {
			items = append(items, item{x.at, c})
		}
	}
	var total int
	_ = a.s.Query(`SELECT count(*) FROM likes WHERE user_id = ?`, who.UserID).WithContext(r.Context()).Scan(&total)
	httpx.JSON(w, 200, map[string]any{"items": items, "total": total, "next_cursor": next})
	return nil
}

func (a *app) likesContain(w http.ResponseWriter, r *http.Request) error {
	idsList := splitIDs(r.URL.Query().Get("ids"))
	out := map[string]bool{}
	for _, id := range idsList {
		out[id] = false
	}
	if len(idsList) > 0 {
		iter := a.s.Query(`SELECT track_id FROM likes WHERE user_id = ? AND track_id IN ?`, httpx.Who(r).UserID, idsList).WithContext(r.Context()).Iter()
		var id string
		for iter.Scan(&id) {
			out[id] = true
		}
		if err := iter.Close(); err != nil {
			return err
		}
	}
	httpx.JSON(w, 200, out)
	return nil
}

// ───────────── Подписки на исполнителей (С8) ─────────────

func (a *app) follow(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ArtistName string `json:"artist_name"`
	}
	_ = httpx.Decode(r, &in)
	who := httpx.Who(r)
	artistID := chi.URLParam(r, "artist_id")
	b := a.s.NewBatch(gocql.LoggedBatch).WithContext(r.Context())
	b.Query(`INSERT INTO follows_by_user (user_id, artist_id, artist_name, followed_at) VALUES (?,?,?,?)`, who.UserID, artistID, in.ArtistName, time.Now().UTC())
	b.Query(`INSERT INTO followers_by_artist (artist_id, user_id) VALUES (?,?)`, artistID, who.UserID)
	if err := a.s.ExecuteBatch(b); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func (a *app) unfollow(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	artistID := chi.URLParam(r, "artist_id")
	b := a.s.NewBatch(gocql.LoggedBatch).WithContext(r.Context())
	b.Query(`DELETE FROM follows_by_user WHERE user_id = ? AND artist_id = ?`, who.UserID, artistID)
	b.Query(`DELETE FROM followers_by_artist WHERE artist_id = ? AND user_id = ?`, artistID, who.UserID)
	if err := a.s.ExecuteBatch(b); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func (a *app) listFollows(w http.ResponseWriter, r *http.Request) error {
	iter := a.s.Query(`SELECT artist_id, artist_name, followed_at FROM follows_by_user WHERE user_id = ?`, httpx.Who(r).UserID).WithContext(r.Context()).Iter()
	type item struct {
		ArtistID   string    `json:"artist_id"`
		ArtistName string    `json:"artist_name"`
		FollowedAt time.Time `json:"followed_at"`
	}
	items := []item{}
	var it item
	for iter.Scan(&it.ArtistID, &it.ArtistName, &it.FollowedAt) {
		items = append(items, it)
	}
	if err := iter.Close(); err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"items": items})
	return nil
}

func (a *app) followsContain(w http.ResponseWriter, r *http.Request) error {
	idsList := splitIDs(r.URL.Query().Get("ids"))
	out := map[string]bool{}
	for _, id := range idsList {
		out[id] = false
	}
	if len(idsList) > 0 {
		iter := a.s.Query(`SELECT artist_id FROM follows_by_user WHERE user_id = ? AND artist_id IN ?`, httpx.Who(r).UserID, idsList).WithContext(r.Context()).Iter()
		var id string
		for iter.Scan(&id) {
			out[id] = true
		}
		if err := iter.Close(); err != nil {
			return err
		}
	}
	httpx.JSON(w, 200, out)
	return nil
}

// /internal/artists/{id}/followers?cursor= — для Notification.
func (a *app) followers(w http.ResponseWriter, r *http.Request) error {
	limit := httpx.Limit(r, 500, 5000)
	iter := a.s.Query(`SELECT user_id FROM followers_by_artist WHERE artist_id = ? AND user_id > ? LIMIT ?`,
		chi.URLParam(r, "id"), r.URL.Query().Get("cursor"), limit).WithContext(r.Context()).Iter()
	users := []string{}
	var u string
	for iter.Scan(&u) {
		users = append(users, u)
	}
	if err := iter.Close(); err != nil {
		return err
	}
	next := ""
	if len(users) == limit {
		next = users[len(users)-1]
	}
	httpx.JSON(w, 200, map[string]any{"user_ids": users, "next_cursor": next})
	return nil
}

// ───────────── События ─────────────

func (a *app) onEvent(ctx context.Context, rec *kgo.Record) error {
	switch rec.Topic {
	case bus.TopicReleasePublished:
		var e events.ReleasePublished
		if bus.Unmarshal(rec, &e) != nil {
			return nil
		}
		for _, t := range e.Tracks {
			b, _ := json.Marshal(t)
			if err := a.s.Query(`INSERT INTO track_cards (track_id, card, removed) VALUES (?, ?, false)`, t.ID, string(b)).WithContext(ctx).Exec(); err != nil {
				return err
			}
		}
	case bus.TopicTrackRemoved:
		// Трек сняли по требованию правообладателя — убираем из плейлистов и коллекций.
		var e events.TrackRemoved
		if bus.Unmarshal(rec, &e) != nil {
			return nil
		}
		if err := a.s.Query(`UPDATE track_cards SET removed = true WHERE track_id = ?`, e.TrackID).WithContext(ctx).Exec(); err != nil {
			return err
		}
		iter := a.s.Query(`SELECT playlist_id, entry_id FROM playlists_by_track WHERE track_id = ?`, e.TrackID).WithContext(ctx).Iter()
		var pid, eid string
		for iter.Scan(&pid, &eid) {
			if pos, _, err := a.entryPos(ctx, pid, eid); err == nil {
				a.removeEntry(ctx, pid, eid, pos, e.TrackID)
			}
		}
		_ = iter.Close()
		uiter := a.s.Query(`SELECT user_id FROM likes_by_track WHERE track_id = ?`, e.TrackID).WithContext(ctx).Iter()
		var uid string
		for uiter.Scan(&uid) {
			a.removeLike(ctx, uid, e.TrackID)
		}
		_ = uiter.Close()
		slog.Info("track removed from library", "track", e.TrackID)
	}
	return nil
}

func splitIDs(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	if len(out) > 200 {
		out = out[:200]
	}
	return out
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
