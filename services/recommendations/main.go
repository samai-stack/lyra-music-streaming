// Сервис Recommendations: главная, «Мой микс», похожие треки, новинки (С7).
// Подборки считаются пакетно и лежат в ScyllaDB готовыми: главная открывается мгновенно,
// а обновляется раз в интервал (в документе — раз в сутки, ночью).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gocql/gocql"
	"github.com/twmb/franz-go/pkg/kgo"

	"lyra/pkg/bus"
	"lyra/pkg/cfg"
	"lyra/pkg/cql"
	"lyra/pkg/events"
	"lyra/pkg/httpx"
)

type app struct {
	s        *gocql.Session
	interval time.Duration
	mu       sync.RWMutex
	engine   *Engine // последний расчёт — для новых пользователей и похожих треков
	building atomic.Bool
	trigger  chan struct{}
}

type section struct {
	ID     string             `json:"id"`
	Title  string             `json:"title"`
	Tracks []events.TrackCard `json:"tracks"`
}

type home struct {
	Sections    []section `json:"sections"`
	GeneratedAt time.Time `json:"generated_at"`
}

func main() {
	c := cfg.Load()
	ctx := context.Background()
	a := &app{
		s:        cql.Connect(cfg.Str("SCYLLA_HOSTS", "scylla"), "lyra_recs"),
		interval: cfg.Dur("RECS_INTERVAL", 24*time.Hour),
		trigger:  make(chan struct{}, 1),
	}
	go bus.Consume(ctx, c.Brokers, "recommendations", []string{bus.TopicReleasePublished, bus.TopicTrackRemoved, bus.TopicPlayEvents}, a.onEvent)
	go a.batchLoop(ctx)

	r := httpx.Base("recommendations")
	r.Route("/v1", func(r chi.Router) {
		r.With(httpx.Auth()).Method("GET", "/me/home", httpx.H(a.home))
		r.Method("GET", "/tracks/{id}/similar", httpx.H(a.similar))
		r.With(httpx.Auth("admin")).Method("POST", "/admin/recommendations/rebuild", httpx.H(a.rebuild))
	})
	httpx.Serve(c.Addr, r)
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
			if err := a.s.Query(`INSERT INTO track_catalog (track_id, card, artist_id, genre, published_at, removed) VALUES (?,?,?,?,?,false)`,
				t.ID, string(b), e.ArtistID, e.Genre, e.PublishedAt).WithContext(ctx).Exec(); err != nil {
				return err
			}
		}
		a.kick() // новинки должны появиться на главной без ожидания ночного пересчёта
	case bus.TopicTrackRemoved:
		var e events.TrackRemoved
		if bus.Unmarshal(rec, &e) != nil {
			return nil
		}
		return a.s.Query(`UPDATE track_catalog SET removed = true WHERE track_id = ?`, e.TrackID).WithContext(ctx).Exec()
	case bus.TopicPlayEvents:
		var e events.PlayEvent
		if bus.Unmarshal(rec, &e) != nil || e.Type != "counted" || e.PlayedMS < 30_000 {
			return nil
		}
		// Счётчик может посчитать повтор события — для рекомендаций это не важно (в отличие от роялти).
		if err := a.s.Query(`UPDATE user_plays SET plays = plays + 1 WHERE user_id = ? AND track_id = ?`, e.UserID, e.TrackID).WithContext(ctx).Exec(); err != nil {
			return err
		}
		return a.s.Query(`INSERT INTO active_users (bucket, user_id) VALUES (0, ?)`, e.UserID).WithContext(ctx).Exec()
	}
	return nil
}

func (a *app) kick() {
	select {
	case a.trigger <- struct{}{}:
	default:
	}
}

// ───────────── Пакетный расчёт ─────────────

func (a *app) batchLoop(ctx context.Context) {
	time.Sleep(10 * time.Second)
	for {
		if err := a.build(ctx); err != nil {
			slog.Error("recs batch", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(a.interval):
		case <-a.trigger:
			time.Sleep(3 * time.Second) // собрать пачку событий релиза
		}
	}
}

func (a *app) build(ctx context.Context) error {
	if !a.building.CompareAndSwap(false, true) {
		return nil
	}
	defer a.building.Store(false)
	start := time.Now()

	tracks := map[string]*CatalogTrack{}
	iter := a.s.Query(`SELECT track_id, card, artist_id, genre, published_at, removed FROM track_catalog`).WithContext(ctx).Iter()
	var id, raw, artist, genre string
	var at time.Time
	var removed bool
	for iter.Scan(&id, &raw, &artist, &genre, &at, &removed) {
		if removed {
			continue
		}
		ct := &CatalogTrack{ArtistID: artist, Genre: genre, PublishedAt: at.UnixMilli()}
		if json.Unmarshal([]byte(raw), &ct.Card) == nil {
			tracks[id] = ct
		}
	}
	if err := iter.Close(); err != nil {
		return err
	}

	var users []string
	uiter := a.s.Query(`SELECT user_id FROM active_users WHERE bucket = 0`).WithContext(ctx).Iter()
	var u string
	for uiter.Scan(&u) {
		users = append(users, u)
	}
	if err := uiter.Close(); err != nil {
		return err
	}
	plays := map[string]map[string]int64{}
	for _, u := range users {
		m := map[string]int64{}
		pi := a.s.Query(`SELECT track_id, plays FROM user_plays WHERE user_id = ?`, u).WithContext(ctx).Iter()
		var t string
		var n int64
		for pi.Scan(&t, &n) {
			m[t] = n
		}
		_ = pi.Close()
		plays[u] = m
	}

	eng := NewEngine(tracks, plays)
	a.mu.Lock()
	a.engine = eng
	a.mu.Unlock()

	now := time.Now().UTC()
	for _, u := range users {
		h := a.homeFor(eng, u, now)
		b, _ := json.Marshal(h)
		if err := a.s.Query(`INSERT INTO home_by_user (user_id, payload, generated_at) VALUES (?,?,?)`, u, string(b), now).WithContext(ctx).Exec(); err != nil {
			return err
		}
	}
	for id := range tracks {
		b, _ := json.Marshal(eng.Similar(id, 12))
		if err := a.s.Query(`INSERT INTO similar_by_track (track_id, payload, generated_at) VALUES (?,?,?)`, id, string(b), now).WithContext(ctx).Exec(); err != nil {
			return err
		}
	}
	slog.Info("recs batch done", "tracks", len(tracks), "users", len(users), "took", time.Since(start).String())
	return nil
}

func (a *app) homeFor(eng *Engine, userID string, now time.Time) home {
	h := home{GeneratedAt: now}
	if userID != "" && len(eng.Plays[userID]) > 0 {
		h.Sections = append(h.Sections, section{ID: "my_mix", Title: "Мой микс", Tracks: eng.MyMix(userID, 30)})
		if top := eng.TopHeard(userID); top != "" {
			h.Sections = append(h.Sections, section{ID: "because", Title: "Похоже на «" + eng.Tracks[top].Card.Title + "»", Tracks: eng.Similar(top, 12)})
		}
	} else {
		h.Sections = append(h.Sections, section{ID: "my_mix", Title: "Мой микс", Tracks: eng.Popular(30)})
	}
	h.Sections = append(h.Sections,
		section{ID: "new", Title: "Новинки", Tracks: eng.NewReleases(20)},
		section{ID: "popular", Title: "Популярное", Tracks: eng.Popular(20)},
	)
	return h
}

// ───────────── API ─────────────

// GET /v1/me/home — готовые подборки одним ответом.
func (a *app) home(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	var payload string
	var at time.Time
	err := a.s.Query(`SELECT payload, generated_at FROM home_by_user WHERE user_id = ?`, who.UserID).WithContext(r.Context()).Scan(&payload, &at)
	a.mu.RLock()
	eng := a.engine
	a.mu.RUnlock()
	if err == nil {
		var h home
		if json.Unmarshal([]byte(payload), &h) == nil {
			// Новинки берём из свежего расчёта, если он новее персональной подборки.
			if eng != nil {
				for i := range h.Sections {
					if h.Sections[i].ID == "new" {
						h.Sections[i].Tracks = eng.NewReleases(20)
					}
				}
			}
			httpx.JSON(w, 200, h)
			return nil
		}
	} else if !errors.Is(err, gocql.ErrNotFound) {
		return err
	}
	// Новый пользователь: общая подборка из последнего расчёта.
	if eng == nil {
		httpx.JSON(w, 200, home{Sections: []section{}, GeneratedAt: time.Now().UTC()})
		return nil
	}
	httpx.JSON(w, 200, a.homeFor(eng, "", time.Now().UTC()))
	return nil
}

func (a *app) similar(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	var payload string
	if err := a.s.Query(`SELECT payload FROM similar_by_track WHERE track_id = ?`, id).WithContext(r.Context()).Scan(&payload); err == nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":` + payload + `}`))
		return nil
	}
	a.mu.RLock()
	eng := a.engine
	a.mu.RUnlock()
	items := []events.TrackCard{}
	if eng != nil {
		items = eng.Similar(id, 12)
	}
	httpx.JSON(w, 200, map[string]any{"items": items})
	return nil
}

func (a *app) rebuild(w http.ResponseWriter, r *http.Request) error {
	go func() {
		if err := a.build(context.Background()); err != nil {
			slog.Error("rebuild", "err", err)
		}
	}()
	httpx.JSON(w, 202, map[string]string{"status": "started"})
	return nil
}
