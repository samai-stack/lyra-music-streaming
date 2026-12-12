// Сервис Notification: узнаёт о новом релизе из Kafka (release.published) и сообщает
// подписчикам исполнителя (С8). Доставка — SSE-поток внутри приложения.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/redis/go-redis/v9"
	"github.com/twmb/franz-go/pkg/kgo"

	"lyra/pkg/bus"
	"lyra/pkg/breaker"
	"lyra/pkg/cfg"
	"lyra/pkg/events"
	"lyra/pkg/httpx"
	"lyra/pkg/ids"
	"lyra/pkg/rdb"
)

const keep = 100 // уведомлений на пользователя

type app struct {
	rds     *redis.Client
	library string
	http    *http.Client
}

type notification struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	AlbumID   string    `json:"album_id,omitempty"`
	ArtistID  string    `json:"artist_id,omitempty"`
	CoverURL  string    `json:"cover_url,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

func main() {
	c := cfg.Load()
	ctx := context.Background()
	a := &app{rds: rdb.Connect(c.Redis), library: cfg.Str("LIBRARY_URL", "http://library:8080"), http: breaker.Client("library", 10*time.Second)}
	go bus.Consume(ctx, c.Brokers, "notification", []string{bus.TopicReleasePublished}, a.onRelease)

	r := httpx.Base("notification")
	r.Route("/v1/me", func(r chi.Router) {
		r.Use(httpx.Auth())
		r.Method("POST", "/devices", httpx.H(a.registerDevice))
		r.Method("GET", "/devices", httpx.H(a.listDevices))
		r.Method("GET", "/notifications", httpx.H(a.list))
		r.Method("POST", "/notifications/read", httpx.H(a.markRead))
		r.Get("/notifications/stream", a.stream)
	})
	httpx.Serve(c.Addr, r)
}

func (a *app) onRelease(ctx context.Context, rec *kgo.Record) error {
	var e events.ReleasePublished
	if bus.Unmarshal(rec, &e) != nil {
		return nil
	}
	// Повторная доставка события не должна рассылать уведомления дважды.
	if ok, _ := a.rds.SetNX(ctx, "notified:"+e.AlbumID, 1, 30*24*time.Hour).Result(); !ok {
		return nil
	}
	kind := map[string]string{"single": "Новый сингл", "ep": "Новый EP"}[e.Type]
	if kind == "" {
		kind = "Новый альбом"
	}
	n := notification{Type: "new_release", Title: e.ArtistName, Body: fmt.Sprintf("%s «%s»", kind, e.Title),
		AlbumID: e.AlbumID, ArtistID: e.ArtistID, CoverURL: e.CoverURL, CreatedAt: time.Now().UTC()}
	sent := 0
	cursor := ""
	for {
		req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/internal/artists/%s/followers?cursor=%s&limit=1000", a.library, e.ArtistID, cursor), nil)
		resp, err := a.http.Do(req)
		if err != nil {
			a.rds.Del(ctx, "notified:"+e.AlbumID)
			return err
		}
		var page struct {
			UserIDs    []string `json:"user_ids"`
			NextCursor string   `json:"next_cursor"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&page)
		resp.Body.Close()
		for _, u := range page.UserIDs {
			n.ID = ids.New("ntf")
			b, _ := json.Marshal(n)
			pipe := a.rds.Pipeline()
			pipe.LPush(ctx, "notif:"+u, b)
			pipe.LTrim(ctx, "notif:"+u, 0, keep-1)
			pipe.Publish(ctx, "notif:"+u, b)
			if _, err := pipe.Exec(ctx); err != nil {
				return err
			}
			sent++
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	slog.Info("release notifications sent", "album", e.AlbumID, "recipients", sent)
	return nil
}

func (a *app) list(w http.ResponseWriter, r *http.Request) error {
	uid := httpx.Who(r).UserID
	raw, err := a.rds.LRange(r.Context(), "notif:"+uid, 0, int64(httpx.Limit(r, 50, keep))-1).Result()
	if err != nil {
		return err
	}
	readAt, _ := a.rds.Get(r.Context(), "notif_read:"+uid).Int64()
	type item struct {
		notification
		Read bool `json:"read"`
	}
	items := []item{}
	unread := 0
	for _, s := range raw {
		var n notification
		if json.Unmarshal([]byte(s), &n) == nil {
			read := n.CreatedAt.UnixMilli() <= readAt
			if !read {
				unread++
			}
			items = append(items, item{n, read})
		}
	}
	httpx.JSON(w, 200, map[string]any{"items": items, "unread": unread})
	return nil
}

func (a *app) markRead(w http.ResponseWriter, r *http.Request) error {
	a.rds.Set(r.Context(), "notif_read:"+httpx.Who(r).UserID, strconv.FormatInt(time.Now().UnixMilli(), 10), 0)
	w.WriteHeader(204)
	return nil
}

// GET /v1/me/notifications/stream — Server-Sent Events.
func (a *app) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		httpx.Fail(w, r, httpx.E(500, "NO_STREAMING", "Потоковая передача не поддерживается"))
		return
	}
	uid := httpx.Who(r).UserID
	sub := a.rds.Subscribe(r.Context(), "notif:"+uid)
	defer sub.Close()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	fmt.Fprint(w, "event: ready\ndata: {}\n\n")
	fl.Flush()
	ch := sub.Channel()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case m, ok := <-ch:
			if !ok {
				return
			}
			fmt.Fprintf(w, "event: notification\ndata: %s\n\n", m.Payload)
			fl.Flush()
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

// POST /v1/me/devices — устройство для уведомлений.
func (a *app) registerDevice(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		DeviceID  string `json:"device_id"`
		Platform  string `json:"platform"`
		Name      string `json:"name"`
		PushToken string `json:"push_token"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.DeviceID == "" {
		return httpx.BadRequest("Нужен device_id")
	}
	b, _ := json.Marshal(map[string]any{"device_id": in.DeviceID, "platform": in.Platform, "name": in.Name,
		"push_token": in.PushToken, "registered_at": time.Now().UTC()})
	if err := a.rds.HSet(r.Context(), "devices:"+httpx.Who(r).UserID, in.DeviceID, b).Err(); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func (a *app) listDevices(w http.ResponseWriter, r *http.Request) error {
	m, err := a.rds.HGetAll(r.Context(), "devices:"+httpx.Who(r).UserID).Result()
	if err != nil {
		return err
	}
	items := []json.RawMessage{}
	for _, v := range m {
		items = append(items, json.RawMessage(v))
	}
	httpx.JSON(w, 200, map[string]any{"items": items})
	return nil
}
