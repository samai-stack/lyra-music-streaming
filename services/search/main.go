// Сервис Search: поиск треков, альбомов и исполнителей с опечатками, транслитерацией
// и неверной раскладкой (С2). Индекс в Meilisearch обновляется по событиям каталога.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/twmb/franz-go/pkg/kgo"

	"lyra/pkg/bus"
	"lyra/pkg/breaker"
	"lyra/pkg/cfg"
	"lyra/pkg/events"
	"lyra/pkg/httpx"
)

type app struct {
	url, key string
	http     *http.Client
}

var indexes = map[string]map[string]any{
	"tracks": {
		"searchableAttributes": []string{"title", "artists", "album_title"},
		"filterableAttributes": []string{"artist_ids", "album_id", "genre"},
		"rankingRules":         []string{"words", "typo", "proximity", "attribute", "exactness"},
	},
	"albums": {
		"searchableAttributes": []string{"title", "artist_name"},
		"filterableAttributes": []string{"artist_id", "genre"},
	},
	"artists": {
		"searchableAttributes": []string{"name"},
	},
}

func main() {
	c := cfg.Load()
	ctx := context.Background()
	a := &app{url: cfg.Str("MEILI_URL", "http://meilisearch:7700"), key: cfg.Str("MEILI_MASTER_KEY", ""), http: breaker.Client("meilisearch", 5*time.Second)}
	a.setup()
	go bus.Consume(ctx, c.Brokers, "search", []string{bus.TopicReleasePublished, bus.TopicTrackRemoved}, a.onEvent)

	r := httpx.Base("search")
	r.Route("/v1/search", func(r chi.Router) {
		r.Method("GET", "/", httpx.H(a.search))
		r.Method("GET", "/suggest", httpx.H(a.suggest))
	})
	httpx.Serve(c.Addr, r)
}

func (a *app) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, method, a.url+path, rd)
	req.Header.Set("Authorization", "Bearer "+a.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("meili %s %s: %d %s", method, path, resp.StatusCode, b)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func (a *app) setup() {
	for i := 0; ; i++ {
		err := a.do(context.Background(), "GET", "/health", nil, nil)
		if err == nil {
			break
		}
		if i > 60 {
			panic(err)
		}
		slog.Warn("meilisearch not ready", "err", err)
		time.Sleep(2 * time.Second)
	}
	for name, settings := range indexes {
		_ = a.do(context.Background(), "POST", "/indexes", map[string]string{"uid": name, "primaryKey": "id"}, nil)
		if err := a.do(context.Background(), "PATCH", "/indexes/"+name+"/settings", settings, nil); err != nil {
			slog.Error("meili settings", "index", name, "err", err)
		}
	}
}

// ───────────── Индексация ─────────────

func (a *app) onEvent(ctx context.Context, rec *kgo.Record) error {
	switch rec.Topic {
	case bus.TopicReleasePublished:
		var e events.ReleasePublished
		if bus.Unmarshal(rec, &e) != nil {
			return nil
		}
		tracks := []map[string]any{}
		for _, t := range e.Tracks {
			tracks = append(tracks, map[string]any{
				"id": t.ID, "title": t.Title, "artists": strings.Join(t.Artists, ", "), "artist_ids": t.ArtistIDs,
				"album_id": t.AlbumID, "album_title": t.AlbumTitle, "cover_url": t.CoverURL, "duration_ms": t.DurationMS,
				"explicit": t.Explicit, "genre": e.Genre, "artist_names": t.Artists,
			})
		}
		if err := a.do(ctx, "POST", "/indexes/tracks/documents", tracks, nil); err != nil {
			return err
		}
		album := map[string]any{"id": e.AlbumID, "title": e.Title, "type": e.Type, "artist_id": e.ArtistID, "artist_name": e.ArtistName,
			"cover_url": e.CoverURL, "release_date": e.ReleaseDate, "genre": e.Genre}
		if err := a.do(ctx, "POST", "/indexes/albums/documents", []any{album}, nil); err != nil {
			return err
		}
		artists := map[string]map[string]any{e.ArtistID: {"id": e.ArtistID, "name": e.ArtistName, "image_url": e.CoverURL}}
		for _, t := range e.Tracks {
			for i, id := range t.ArtistIDs {
				if _, ok := artists[id]; !ok && i < len(t.Artists) {
					artists[id] = map[string]any{"id": id, "name": t.Artists[i], "image_url": ""}
				}
			}
		}
		docs := []any{}
		for _, d := range artists {
			docs = append(docs, d)
		}
		slog.Info("indexed release", "album", e.AlbumID, "tracks", len(tracks))
		return a.do(ctx, "POST", "/indexes/artists/documents", docs, nil)
	case bus.TopicTrackRemoved:
		var e events.TrackRemoved
		if bus.Unmarshal(rec, &e) != nil {
			return nil
		}
		return a.do(ctx, "DELETE", "/indexes/tracks/documents/"+e.TrackID, nil, nil)
	}
	return nil
}

// ───────────── Поиск ─────────────

type hits struct {
	Results []struct {
		IndexUID string           `json:"indexUid"`
		Hits     []map[string]any `json:"hits"`
	} `json:"results"`
}

// query выполняет multi-search по всем вариантам запроса и сливает результаты:
// сначала совпадения по исходному запросу, затем по исправленным вариантам.
func (a *app) query(ctx context.Context, q string, types []string, limit int) (map[string][]map[string]any, error) {
	variants := Variants(q)
	queries := []map[string]any{}
	for _, v := range variants {
		for _, t := range types {
			queries = append(queries, map[string]any{"indexUid": t, "q": v, "limit": limit})
		}
	}
	var res hits
	if err := a.do(ctx, "POST", "/multi-search", map[string]any{"queries": queries}, &res); err != nil {
		return nil, httpx.E(503, "SEARCH_UNAVAILABLE", "Поиск временно недоступен")
	}
	out := map[string][]map[string]any{}
	seen := map[string]bool{}
	for _, r := range res.Results {
		for _, h := range r.Hits {
			id, _ := h["id"].(string)
			if seen[r.IndexUID+id] || len(out[r.IndexUID]) >= limit {
				continue
			}
			seen[r.IndexUID+id] = true
			out[r.IndexUID] = append(out[r.IndexUID], h)
		}
	}
	return out, nil
}

// GET /v1/search?q=kino&type=track,artist
func (a *app) search(w http.ResponseWriter, r *http.Request) error {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		return httpx.BadRequest("Пустой запрос")
	}
	types := []string{}
	for _, t := range strings.Split(r.URL.Query().Get("type"), ",") {
		switch strings.TrimSpace(t) {
		case "track":
			types = append(types, "tracks")
		case "album":
			types = append(types, "albums")
		case "artist":
			types = append(types, "artists")
		}
	}
	if len(types) == 0 {
		types = []string{"tracks", "albums", "artists"}
	}
	res, err := a.query(r.Context(), q, types, httpx.Limit(r, 20, 50))
	if err != nil {
		return err
	}
	out := map[string]any{"query": q, "variants": Variants(q)}
	for _, t := range types {
		items := res[t]
		if items == nil {
			items = []map[string]any{}
		}
		out[t] = items
	}
	httpx.JSON(w, 200, out)
	return nil
}

// GET /v1/search/suggest?q=ки — подсказки по мере ввода (лимит 10 в секунду на Gateway).
func (a *app) suggest(w http.ResponseWriter, r *http.Request) error {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		httpx.JSON(w, 200, map[string]any{"items": []any{}})
		return nil
	}
	res, err := a.query(r.Context(), q, []string{"artists", "tracks", "albums"}, 4)
	if err != nil {
		return err
	}
	type item struct {
		Type     string `json:"type"`
		ID       string `json:"id"`
		Text     string `json:"text"`
		Subtitle string `json:"subtitle,omitempty"`
		CoverURL string `json:"cover_url,omitempty"`
	}
	items := []item{}
	str := func(m map[string]any, k string) string { s, _ := m[k].(string); return s }
	for _, h := range res["artists"] {
		items = append(items, item{"artist", str(h, "id"), str(h, "name"), "Исполнитель", str(h, "image_url")})
	}
	for _, h := range res["tracks"] {
		items = append(items, item{"track", str(h, "id"), str(h, "title"), str(h, "artists"), str(h, "cover_url")})
	}
	for _, h := range res["albums"] {
		items = append(items, item{"album", str(h, "id"), str(h, "title"), str(h, "artist_name"), str(h, "cover_url")})
	}
	if len(items) > 10 {
		items = items[:10]
	}
	httpx.JSON(w, 200, map[string]any{"items": items})
	return nil
}
