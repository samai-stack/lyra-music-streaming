package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"lyra/pkg/bus"
	"lyra/pkg/events"
)

// publisherLoop — выход релизов по дате (этап 4.2). Файлы перекодированы заранее,
// поэтому в полночь каталог «просто меняет флаг» и публикует release.published.
// За час до выхода прогревает CDN (этап 7.2).
func (a *app) publisherLoop(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		a.warmUpcoming(ctx)
		if err := a.publishDue(ctx); err != nil {
			slog.Error("publish due", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Релиз готов к выходу: одобрен, наступила дата (полночь в часовом поясе сервиса),
// и у всех треков готово аудио.
const dueSQL = `
SELECT al.id FROM albums al
WHERE al.status = 'approved'
  AND (al.release_date::timestamp AT TIME ZONE $1) <= now() + $2::interval
  AND NOT EXISTS (
      SELECT 1 FROM tracks t LEFT JOIN track_media m ON m.track_id = t.id
      WHERE t.album_id = al.id AND (m.ok IS NOT TRUE))
  AND EXISTS (SELECT 1 FROM tracks t WHERE t.album_id = al.id)`

func (a *app) publishDue(ctx context.Context) error {
	rows, err := a.db.Query(ctx, dueSQL, a.tz.String(), "0 seconds")
	if err != nil {
		return err
	}
	var due []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			due = append(due, id)
		}
	}
	rows.Close()
	for _, id := range due {
		if err := a.publish(ctx, id); err != nil {
			slog.Error("publish release", "album", id, "err", err)
		}
	}
	return nil
}

func (a *app) publish(ctx context.Context, albumID string) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE albums SET status = 'published', published_at = now() WHERE id = $1 AND status = 'approved'`, albumID)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE tracks SET published = true WHERE album_id = $1 AND NOT removed`, albumID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	al, err := a.loadAlbum(ctx, albumID)
	if err != nil {
		return err
	}
	ev := events.ReleasePublished{
		AlbumID: al.ID, Title: al.Title, Type: al.Type, ArtistID: al.Artist.ID, ArtistName: al.Artist.Name,
		LabelID: al.LabelID, CoverURL: al.CoverURL, ReleaseDate: al.ReleaseDate, Genre: al.Genre, PublishedAt: time.Now(),
	}
	for _, t := range al.Tracks {
		if t.removed {
			continue
		}
		card := events.TrackCard{
			ID: t.ID, Title: t.Title, AlbumID: al.ID, AlbumTitle: al.Title, CoverURL: al.CoverURL,
			DurationMS: t.DurationMS, Position: t.Position, Explicit: t.Explicit, Genre: al.Genre,
		}
		for _, ar := range t.Artists {
			card.ArtistIDs = append(card.ArtistIDs, ar.ID)
			card.Artists = append(card.Artists, ar.Name)
		}
		ev.Tracks = append(ev.Tracks, card)
		a.invalidateRights(ctx, t.ID)
	}
	slog.Info("release published", "album", al.ID, "title", al.Title, "tracks", len(ev.Tracks))
	// Search добавит альбом в поиск, Notification разошлёт уведомления подписчикам,
	// Recommendations добавит в «Новинки», Library — карточки треков.
	return a.prod.Publish(ctx, bus.TopicReleasePublished, al.ID, ev)
}

// warmUpcoming прогревает кэш CDN для релизов, которые выходят в ближайший час:
// в момент премьеры первые сегменты уже лежат в кэше и origin не получает всплеска.
func (a *app) warmUpcoming(ctx context.Context) {
	rows, err := a.db.Query(ctx, dueSQL+` AND al.warmed_at IS NULL`, a.tz.String(), "1 hour")
	if err != nil {
		slog.Error("warm query", "err", err)
		return
	}
	var albums []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			albums = append(albums, id)
		}
	}
	rows.Close()
	for _, albumID := range albums {
		trows, err := a.db.Query(ctx, `SELECT m.track_id, m.qualities FROM tracks t JOIN track_media m ON m.track_id = t.id WHERE t.album_id = $1`, albumID)
		if err != nil {
			continue
		}
		type tm struct {
			id string
			q  []int32
		}
		var list []tm
		for trows.Next() {
			var x tm
			if trows.Scan(&x.id, &x.q) == nil {
				list = append(list, x)
			}
		}
		trows.Close()
		files := 0
		for _, t := range list {
			paths := []string{"master.m3u8", "master_free.m3u8"}
			for _, q := range t.q {
				paths = append(paths, fmt.Sprintf("%d/index.m3u8", q))
				for s := 0; s < 3; s++ {
					paths = append(paths, fmt.Sprintf("%d/seg_%03d.ts", q, s))
				}
			}
			for _, p := range paths {
				resp, err := a.http.Get(fmt.Sprintf("%s/warm/hls/%s/%s", a.cdnInt, t.id, p))
				if err == nil {
					_, _ = io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
					files++
				}
			}
		}
		_, _ = a.db.Exec(ctx, `UPDATE albums SET warmed_at = now() WHERE id = $1`, albumID)
		slog.Info("cdn warmed", "album", albumID, "files", files)
	}
}
