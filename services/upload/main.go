// Сервис Upload: приём релизов от исполнителей и лейблов (этап 8.2).
// Файлы уходят по подписанной ссылке прямо в S3, мимо наших серверов;
// S3 сообщает о загрузке, и Upload публикует upload.received.
package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/redis/go-redis/v9"
	"github.com/twmb/franz-go/pkg/kgo"

	"lyra/pkg/bus"
	"lyra/pkg/breaker"
	"lyra/pkg/cfg"
	"lyra/pkg/events"
	"lyra/pkg/httpx"
	"lyra/pkg/ids"
	"lyra/pkg/pg"
	"lyra/pkg/rdb"
	"lyra/pkg/s3"
)

//go:embed schema.sql
var schema string

type app struct {
	db      *pgxpool.Pool
	rds     *redis.Client
	prod    *bus.Producer
	s3      *minio.Client // внутренний адрес
	s3pub   *minio.Client // публичный адрес — для подписи ссылок клиенту
	authURL string
	cdn     string
	http    *http.Client
}

func main() {
	c := cfg.Load()
	ctx := context.Background()
	access, secret := cfg.Str("S3_ACCESS_KEY", ""), cfg.Str("S3_SECRET_KEY", "")
	a := &app{
		db:      pg.Connect(ctx, cfg.Str("PG_DSN", ""), schema),
		rds:     rdb.Connect(c.Redis),
		prod:    bus.NewProducer(c.Brokers),
		s3:      s3.New(cfg.Str("S3_ENDPOINT", "minio:9000"), access, secret),
		s3pub:   s3.New(cfg.Str("S3_PUBLIC_ENDPOINT", "http://localhost:9000"), access, secret),
		authURL: cfg.Str("AUTH_URL", "http://auth:8080"),
		cdn:     cfg.Str("PUBLIC_CDN", "http://localhost:8088"),
		http:    breaker.Client("auth", 3*time.Second),
	}
	go bus.Consume(ctx, c.Brokers, "upload", []string{bus.TopicMinioEvents, bus.TopicTranscodeDone,
		bus.TopicReleaseModerated, bus.TopicReleasePublished}, a.onEvent)

	r := httpx.Base("upload")
	r.Route("/v1/releases", func(r chi.Router) {
		r.Use(httpx.Auth("artist", "label"))
		r.Method("GET", "/", httpx.H(a.list))
		r.Method("POST", "/", httpx.H(a.create))
		r.Method("GET", "/{id}", httpx.H(a.get))
		r.Method("PATCH", "/{id}", httpx.H(a.update))
		r.Method("DELETE", "/{id}", httpx.H(a.deleteDraft))
		r.Method("POST", "/{id}/files", httpx.H(a.fileURL))
		r.Method("POST", "/{id}/files/complete", httpx.H(a.fileComplete))
		r.Method("POST", "/{id}/submit", httpx.H(a.submit))
	})
	httpx.Serve(c.Addr, r)
}

// ───────────── Модель ─────────────

type track struct {
	TrackID     string   `json:"track_id"`
	Title       string   `json:"title"`
	Position    int      `json:"position"`
	ISRC        string   `json:"isrc"`
	Explicit    bool     `json:"explicit"`
	Countries   []string `json:"countries"`
	Feat        []string `json:"feat"`
	MediaStatus string   `json:"media_status"`
	MediaError  *string  `json:"media_error,omitempty"`
	DurationMS  *int64   `json:"duration_ms,omitempty"`
	FileKey     *string  `json:"file_key,omitempty"`
}

type release struct {
	ID           string     `json:"id"`
	Title        string     `json:"title"`
	Type         string     `json:"type"`
	ReleaseDate  string     `json:"release_date"`
	Genre        string     `json:"genre"`
	ArtistID     string     `json:"artist_id"`
	ArtistName   string     `json:"artist_name"`
	LabelID      string     `json:"label_id"`
	LabelName    string     `json:"label_name"`
	CoverKey     *string    `json:"cover_key,omitempty"`
	CoverURL     string     `json:"cover_url,omitempty"`
	Status       string     `json:"status"`
	RejectReason *string    `json:"reject_reason,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	SubmittedAt  *time.Time `json:"submitted_at,omitempty"`
	Tracks       []track    `json:"tracks"`
	owner        string
}

func (a *app) load(ctx context.Context, id string, who httpx.Identity) (*release, error) {
	rl := &release{Tracks: []track{}}
	err := a.db.QueryRow(ctx, `SELECT id, title, type, release_date::text, genre, artist_id, artist_name, label_id, label_name,
		cover_key, status, reject_reason, created_at, submitted_at, owner_user_id FROM releases WHERE id = $1`, id).
		Scan(&rl.ID, &rl.Title, &rl.Type, &rl.ReleaseDate, &rl.Genre, &rl.ArtistID, &rl.ArtistName, &rl.LabelID, &rl.LabelName,
			&rl.CoverKey, &rl.Status, &rl.RejectReason, &rl.CreatedAt, &rl.SubmittedAt, &rl.owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	// Релиз видит владелец и его лейбл.
	if who.UserID != rl.owner && (who.LabelID == "" || who.LabelID != rl.LabelID) {
		return nil, httpx.ErrNotFound
	}
	if rl.CoverKey != nil {
		rl.CoverURL = a.cdn + "/covers/" + *rl.CoverKey
	}
	rows, err := a.db.Query(ctx, `SELECT track_id, title, position, isrc, explicit, countries, feat, media_status, media_error, duration_ms, file_key
		FROM release_tracks WHERE release_id = $1 ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t track
		if err := rows.Scan(&t.TrackID, &t.Title, &t.Position, &t.ISRC, &t.Explicit, &t.Countries, &t.Feat, &t.MediaStatus, &t.MediaError, &t.DurationMS, &t.FileKey); err != nil {
			return nil, err
		}
		rl.Tracks = append(rl.Tracks, t)
	}
	return rl, rows.Err()
}

// ───────────── Создание и редактирование ─────────────

type releaseIn struct {
	Title       string    `json:"title"`
	Type        string    `json:"type"`
	ReleaseDate string    `json:"release_date"`
	Genre       string    `json:"genre"`
	ArtistName  string    `json:"artist_name"` // только для лейбла
	Tracks      []trackIn `json:"tracks"`
}

type trackIn struct {
	TrackID   string   `json:"track_id"`
	Title     string   `json:"title"`
	ISRC      string   `json:"isrc"`
	Explicit  bool     `json:"explicit"`
	Countries []string `json:"countries"`
	Feat      []string `json:"feat"`
}

type owner struct {
	ArtistName *string `json:"artist_name"`
	LabelName  *string `json:"label_name"`
	ArtistID   *string `json:"artist_id"`
	LabelID    *string `json:"label_id"`
}

func (a *app) ownerInfo(ctx context.Context, userID string) (*owner, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", a.authURL+"/internal/users/"+userID, nil)
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	o := &owner{}
	return o, json.NewDecoder(resp.Body).Decode(o)
}

func validDate(s string) error {
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return httpx.BadRequest("release_date в формате ГГГГ-ММ-ДД")
	}
	return nil
}

// POST /v1/releases — черновик релиза; обязателен Idempotency-Key (этап 8.1).
func (a *app) create(w http.ResponseWriter, r *http.Request) error {
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		return httpx.BadRequest("Нужен заголовок Idempotency-Key")
	}
	who := httpx.Who(r)
	var in releaseIn
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Title) == "" {
		return httpx.BadRequest("Укажите название релиза")
	}
	if in.ReleaseDate == "" {
		in.ReleaseDate = time.Now().Format("2006-01-02")
	}
	if err := validDate(in.ReleaseDate); err != nil {
		return err
	}
	id, replay, err := rdb.Idempotent(r.Context(), a.rds, "release:"+who.UserID+":"+key, 24*time.Hour, func() (string, error) {
		return a.insert(r.Context(), who, in)
	})
	if err != nil {
		return err
	}
	rl, err := a.load(r.Context(), id, who)
	if err != nil {
		return err
	}
	status := 201
	if replay {
		status = 200
	}
	httpx.JSON(w, status, rl)
	return nil
}

func (a *app) insert(ctx context.Context, who httpx.Identity, in releaseIn) (string, error) {
	o, err := a.ownerInfo(ctx, who.UserID)
	if err != nil {
		return "", err
	}
	labelID, labelName := deref(o.LabelID), deref(o.LabelName)
	var artistID, artistName string
	if who.Role == "artist" {
		artistID, artistName = deref(o.ArtistID), deref(o.ArtistName)
	} else {
		artistName = strings.TrimSpace(in.ArtistName)
		if artistName == "" {
			return "", httpx.BadRequest("Лейбл должен указать исполнителя (artist_name)")
		}
		// исполнитель лейбла уже выпускался — берём его id
		err := a.db.QueryRow(ctx, `SELECT artist_id FROM releases WHERE label_id = $1 AND lower(artist_name) = lower($2) LIMIT 1`, labelID, artistName).Scan(&artistID)
		if errors.Is(err, pgx.ErrNoRows) {
			artistID = ids.New("art")
		} else if err != nil {
			return "", err
		}
	}
	if labelID == "" || artistID == "" {
		return "", httpx.ErrForbidden
	}
	id := ids.New("rel")
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO releases (id, owner_user_id, label_id, label_name, artist_id, artist_name, title, type, release_date, genre)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, id, who.UserID, labelID, labelName, artistID, artistName,
		strings.TrimSpace(in.Title), normType(in.Type), in.ReleaseDate, in.Genre); err != nil {
		return "", err
	}
	if err := a.replaceTracks(ctx, tx, id, in.Tracks); err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}

func (a *app) replaceTracks(ctx context.Context, tx pgx.Tx, releaseID string, tracks []trackIn) error {
	keep := []string{}
	for i, t := range tracks {
		if strings.TrimSpace(t.Title) == "" {
			return httpx.BadRequest(fmt.Sprintf("Трек %d: укажите название", i+1))
		}
		if t.ISRC == "" {
			t.ISRC = genISRC()
		}
		t.ISRC = strings.ToUpper(strings.ReplaceAll(t.ISRC, "-", ""))
		if len(t.ISRC) != 12 {
			return httpx.BadRequest(fmt.Sprintf("Трек %d: ISRC — 12 символов (например KZLYR2600001)", i+1))
		}
		if t.Countries == nil {
			t.Countries = []string{}
		}
		if t.Feat == nil {
			t.Feat = []string{}
		}
		if t.TrackID == "" {
			t.TrackID = ids.New("trk")
		}
		keep = append(keep, t.TrackID)
		if _, err := tx.Exec(ctx, `INSERT INTO release_tracks (track_id, release_id, title, position, isrc, explicit, countries, feat)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (track_id) DO UPDATE SET title=$3, position=$4, isrc=$5, explicit=$6, countries=$7, feat=$8
			WHERE release_tracks.release_id = $2`,
			t.TrackID, releaseID, strings.TrimSpace(t.Title), i+1, t.ISRC, t.Explicit, t.Countries, t.Feat); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `DELETE FROM release_tracks WHERE release_id = $1 AND NOT (track_id = ANY($2))`, releaseID, keep)
	return err
}

func (a *app) update(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	rl, err := a.load(r.Context(), chi.URLParam(r, "id"), who)
	if err != nil {
		return err
	}
	if rl.Status != "draft" && rl.Status != "rejected" {
		return httpx.E(409, "NOT_EDITABLE", "Релиз уже отправлен на модерацию")
	}
	var in releaseIn
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.ReleaseDate != "" {
		if err := validDate(in.ReleaseDate); err != nil {
			return err
		}
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		return err
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `UPDATE releases SET title = coalesce(NULLIF($2,''), title), type = coalesce(NULLIF($3,''), type),
		release_date = coalesce(NULLIF($4,'')::date, release_date), genre = coalesce(NULLIF($5,''), genre), updated_at = now() WHERE id = $1`,
		rl.ID, strings.TrimSpace(in.Title), in.Type, in.ReleaseDate, in.Genre); err != nil {
		return err
	}
	if in.Tracks != nil {
		if err := a.replaceTracks(r.Context(), tx, rl.ID, in.Tracks); err != nil {
			return err
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		return err
	}
	rl, err = a.load(r.Context(), rl.ID, who)
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, rl)
	return nil
}

func (a *app) deleteDraft(w http.ResponseWriter, r *http.Request) error {
	rl, err := a.load(r.Context(), chi.URLParam(r, "id"), httpx.Who(r))
	if err != nil {
		return err
	}
	if rl.Status != "draft" {
		return httpx.E(409, "NOT_EDITABLE", "Удалить можно только черновик")
	}
	_, err = a.db.Exec(r.Context(), `DELETE FROM releases WHERE id = $1`, rl.ID)
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func (a *app) get(w http.ResponseWriter, r *http.Request) error {
	rl, err := a.load(r.Context(), chi.URLParam(r, "id"), httpx.Who(r))
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, rl)
	return nil
}

func (a *app) list(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	limit := httpx.Limit(r, 50, 100)
	cursor := r.URL.Query().Get("cursor")
	rows, err := a.db.Query(r.Context(), `SELECT id FROM releases WHERE (owner_user_id = $1 OR ($2 <> '' AND label_id = $2))
		AND ($3 = '' OR id < $3) ORDER BY id DESC LIMIT $4`, who.UserID, who.LabelID, cursor, limit+1)
	if err != nil {
		return err
	}
	var idsList []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			idsList = append(idsList, id)
		}
	}
	rows.Close()
	next := ""
	if len(idsList) > limit {
		idsList = idsList[:limit]
		next = idsList[limit-1]
	}
	items := []*release{}
	for _, id := range idsList {
		rl, err := a.load(r.Context(), id, who)
		if err != nil {
			return err
		}
		items = append(items, rl)
	}
	httpx.JSON(w, 200, map[string]any{"items": items, "next_cursor": next})
	return nil
}

// ───────────── Файлы ─────────────

var audioExt = map[string]bool{".flac": true, ".wav": true, ".mp3": true, ".m4a": true, ".ogg": true, ".aac": true}
var imageExt = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}

// POST /v1/releases/{id}/files — подписанная ссылка, чтобы загрузить файл прямо в S3.
func (a *app) fileURL(w http.ResponseWriter, r *http.Request) error {
	rl, err := a.load(r.Context(), chi.URLParam(r, "id"), httpx.Who(r))
	if err != nil {
		return err
	}
	if rl.Status != "draft" && rl.Status != "rejected" {
		return httpx.E(409, "NOT_EDITABLE", "Релиз уже отправлен на модерацию")
	}
	var in struct {
		Kind     string `json:"kind"` // audio | cover
		TrackID  string `json:"track_id"`
		Filename string `json:"filename"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	ext := strings.ToLower(path.Ext(in.Filename))
	var bucket, key string
	switch in.Kind {
	case "audio":
		if !audioExt[ext] {
			return httpx.BadRequest("Аудио: FLAC, WAV, MP3, M4A, OGG")
		}
		found := false
		for _, t := range rl.Tracks {
			found = found || t.TrackID == in.TrackID
		}
		if !found {
			return httpx.BadRequest("Трек не найден в релизе")
		}
		bucket, key = "originals", rl.ID+"/"+in.TrackID+ext
	case "cover":
		if !imageExt[ext] {
			return httpx.BadRequest("Обложка: JPG, PNG, WEBP")
		}
		bucket, key = "covers", rl.ID+"/cover"+ext
	default:
		return httpx.BadRequest("kind: audio или cover")
	}
	u, err := a.s3pub.PresignedPutObject(r.Context(), bucket, key, 30*time.Minute)
	if err != nil {
		return err
	}
	if in.Kind == "cover" {
		if _, err := a.db.Exec(r.Context(), `UPDATE releases SET cover_key = $2, updated_at = now() WHERE id = $1`, rl.ID, key); err != nil {
			return err
		}
	} else {
		if _, err := a.db.Exec(r.Context(), `UPDATE release_tracks SET file_key = $2 WHERE track_id = $1`, in.TrackID, key); err != nil {
			return err
		}
	}
	httpx.JSON(w, 200, map[string]any{"method": "PUT", "upload_url": u.String(), "bucket": bucket, "key": key, "expires_in": 1800})
	return nil
}

// POST /v1/releases/{id}/files/complete — запасной путь, если уведомление S3 задержалось:
// клиент сообщает о завершении загрузки, сервис сам проверяет объект в S3.
func (a *app) fileComplete(w http.ResponseWriter, r *http.Request) error {
	rl, err := a.load(r.Context(), chi.URLParam(r, "id"), httpx.Who(r))
	if err != nil {
		return err
	}
	var in struct {
		TrackID string `json:"track_id"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	for _, t := range rl.Tracks {
		if t.TrackID == in.TrackID && t.FileKey != nil {
			info, err := a.s3.StatObject(r.Context(), "originals", *t.FileKey, minio.StatObjectOptions{})
			if err != nil {
				return httpx.E(409, "NOT_UPLOADED", "Файл ещё не загружен в хранилище")
			}
			if err := a.received(r.Context(), "originals", *t.FileKey, info.Size); err != nil {
				return err
			}
			w.WriteHeader(202)
			return nil
		}
	}
	return httpx.BadRequest("Трек не найден или для него не запрашивалась загрузка")
}

// received отмечает загрузку исходника и публикует upload.received (один раз на файл).
func (a *app) received(ctx context.Context, bucket, key string, size int64) error {
	parts := strings.SplitN(key, "/", 2)
	if len(parts) != 2 {
		return nil
	}
	releaseID := parts[0]
	trackID := strings.TrimSuffix(parts[1], path.Ext(parts[1]))
	tag, err := a.db.Exec(ctx, `UPDATE release_tracks SET media_status = 'uploaded', file_size = $3, file_key = $4, media_error = NULL
		WHERE track_id = $1 AND release_id = $2 AND (media_status IN ('none','failed') OR file_key IS DISTINCT FROM $4 OR file_size IS DISTINCT FROM $3)`,
		trackID, releaseID, size, key)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil // уже обработано
	}
	slog.Info("upload received", "release", releaseID, "track", trackID, "size", size)
	return a.prod.Publish(ctx, bus.TopicUploadReceived, trackID, events.UploadReceived{
		ReleaseID: releaseID, TrackID: trackID, Bucket: bucket, Key: key, Size: size,
	})
}

// ───────────── Отправка на модерацию ─────────────

func (a *app) submit(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	rl, err := a.load(r.Context(), chi.URLParam(r, "id"), who)
	if err != nil {
		return err
	}
	if rl.Status != "draft" && rl.Status != "rejected" {
		return httpx.E(409, "ALREADY_SUBMITTED", "Релиз уже отправлен")
	}
	var problems []string
	if len(rl.Tracks) == 0 {
		problems = append(problems, "в релизе нет треков")
	}
	if rl.CoverKey == nil {
		problems = append(problems, "нет обложки")
	} else if _, err := a.s3.StatObject(r.Context(), "covers", *rl.CoverKey, minio.StatObjectOptions{}); err != nil {
		problems = append(problems, "обложка не загружена")
	}
	for _, t := range rl.Tracks {
		switch t.MediaStatus {
		case "none":
			problems = append(problems, fmt.Sprintf("трек %d «%s»: нет аудиофайла", t.Position, t.Title))
		case "failed":
			problems = append(problems, fmt.Sprintf("трек %d «%s»: файл не удалось перекодировать", t.Position, t.Title))
		}
	}
	if len(problems) > 0 {
		return httpx.E(422, "RELEASE_INCOMPLETE", "Релиз не готов: "+strings.Join(problems, "; "))
	}
	ev := events.ReleaseSubmitted{
		ReleaseID: rl.ID, OwnerUserID: who.UserID, LabelID: rl.LabelID, LabelName: rl.LabelName,
		ArtistID: rl.ArtistID, ArtistName: rl.ArtistName, Title: rl.Title, Type: rl.Type,
		ReleaseDate: rl.ReleaseDate, CoverKey: deref(rl.CoverKey), Genre: rl.Genre,
	}
	for _, t := range rl.Tracks {
		ev.Tracks = append(ev.Tracks, events.SubmittedTrack{TrackID: t.TrackID, Title: t.Title, Position: t.Position,
			ISRC: t.ISRC, Explicit: t.Explicit, Countries: t.Countries, Feat: t.Feat})
	}
	if _, err := a.db.Exec(r.Context(), `UPDATE releases SET status = 'moderation', reject_reason = NULL, submitted_at = now(), updated_at = now() WHERE id = $1`, rl.ID); err != nil {
		return err
	}
	if err := a.prod.Publish(r.Context(), bus.TopicReleaseSubmitted, rl.ID, ev); err != nil {
		return err
	}
	rl.Status = "moderation"
	httpx.JSON(w, 202, rl)
	return nil
}

// ───────────── События ─────────────

type minioEvent struct {
	EventName string `json:"EventName"`
	Key       string `json:"Key"`
	Records   []struct {
		S3 struct {
			Bucket struct {
				Name string `json:"name"`
			} `json:"bucket"`
			Object struct {
				Key  string `json:"key"`
				Size int64  `json:"size"`
			} `json:"object"`
		} `json:"s3"`
	} `json:"Records"`
}

func (a *app) onEvent(ctx context.Context, rec *kgo.Record) error {
	switch rec.Topic {
	case bus.TopicMinioEvents:
		var e minioEvent
		if json.Unmarshal(rec.Value, &e) != nil || !strings.HasPrefix(e.EventName, "s3:ObjectCreated") {
			return nil
		}
		for _, r := range e.Records {
			key, _ := url.QueryUnescape(r.S3.Object.Key)
			if r.S3.Bucket.Name == "originals" {
				if err := a.received(ctx, "originals", key, r.S3.Object.Size); err != nil {
					return err
				}
			}
		}
	case bus.TopicTranscodeDone:
		var e events.TranscodeCompleted
		if bus.Unmarshal(rec, &e) != nil {
			return nil
		}
		status := "ready"
		if !e.OK {
			status = "failed"
		}
		_, err := a.db.Exec(ctx, `UPDATE release_tracks SET media_status = $2, media_error = NULLIF($3,''), duration_ms = $4 WHERE track_id = $1`,
			e.TrackID, status, e.Error, e.DurationMS)
		return err
	case bus.TopicReleaseModerated:
		var e events.ReleaseModerated
		if bus.Unmarshal(rec, &e) != nil {
			return nil
		}
		_, err := a.db.Exec(ctx, `UPDATE releases SET status = $2, reject_reason = NULLIF($3,''), updated_at = now() WHERE id = $1 AND status <> 'published'`,
			e.ReleaseID, e.Decision, e.Reason)
		return err
	case bus.TopicReleasePublished:
		var e events.ReleasePublished
		if bus.Unmarshal(rec, &e) != nil {
			return nil
		}
		_, err := a.db.Exec(ctx, `UPDATE releases SET status = 'published', updated_at = now() WHERE id = $1`, e.AlbumID)
		return err
	}
	return nil
}

// ───────────── Помощники ─────────────

func normType(t string) string {
	if t == "single" || t == "ep" {
		return t
	}
	return "album"
}

// genISRC — код вида KZLYR26NNNNN (страна, регистрант, год, номер).
func genISRC() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(100000))
	return fmt.Sprintf("KZLYR%02d%05d", time.Now().Year()%100, n.Int64())
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
