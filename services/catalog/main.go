// Сервис Catalog: треки, альбомы, исполнители, права по странам, модерация
// и публикация релизов по дате выхода (этапы 4, 6, 8).
package main

import (
	"context"
	_ "embed"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"

	"lyra/pkg/bus"
	"lyra/pkg/breaker"
	"lyra/pkg/cfg"
	"lyra/pkg/httpx"
	"lyra/pkg/pg"
	"lyra/pkg/rdb"
	"lyra/pkg/rpc"
)

//go:embed schema.sql
var schema string

type app struct {
	db        *pgxpool.Pool
	rds       *redis.Client
	prod      *bus.Producer
	publicCDN string
	cdnInt    string
	tz        *time.Location
	http      *http.Client
}

func main() {
	c := cfg.Load()
	ctx := context.Background()
	tz, err := time.LoadLocation(cfg.Str("RELEASE_TZ", "Asia/Almaty"))
	if err != nil {
		tz = time.UTC
	}
	a := &app{
		db:        pg.Connect(ctx, cfg.Str("PG_DSN", ""), schema),
		rds:       rdb.Connect(c.Redis),
		prod:      bus.NewProducer(c.Brokers),
		publicCDN: cfg.Str("PUBLIC_CDN", "http://localhost:8088"),
		cdnInt:    cfg.Str("CDN_INTERNAL", "http://cdn"),
		tz:        tz,
		http:      breaker.Client("cdn", 10*time.Second),
	}

	// Внутренний gRPC: Playback спрашивает права на трек по странам.
	go func() {
		lis, err := net.Listen("tcp", cfg.Str("GRPC_ADDR", ":9090"))
		if err != nil {
			panic(err)
		}
		s := grpc.NewServer()
		rpc.RegisterRights(s, a)
		slog.Info("grpc listening", "addr", lis.Addr().String())
		if err := s.Serve(lis); err != nil {
			panic(err)
		}
	}()

	go bus.Consume(ctx, c.Brokers, "catalog", []string{bus.TopicReleaseSubmitted, bus.TopicTranscodeDone}, a.onEvent)
	go a.publisherLoop(ctx)

	r := httpx.Base("catalog")
	r.Route("/v1", func(r chi.Router) {
		r.Method("GET", "/tracks", httpx.H(a.getTracks))
		r.Method("GET", "/tracks/{id}", httpx.H(a.getTrack))
		r.Method("GET", "/tracks/{id}/lyrics", httpx.H(a.getLyrics))
		r.With(httpx.Auth("artist", "label", "admin")).Method("PUT", "/tracks/{id}/lyrics", httpx.H(a.putLyrics))
		r.Method("GET", "/albums/{id}", httpx.H(a.getAlbum))
		r.Method("GET", "/artists", httpx.H(a.listArtists))
		r.Method("GET", "/artists/{id}", httpx.H(a.getArtist))
		r.With(httpx.Auth("artist", "admin")).Method("PATCH", "/artists/{id}", httpx.H(a.patchArtist))
		r.Method("GET", "/genres", httpx.H(a.genres))

		r.Group(func(r chi.Router) {
			r.Use(httpx.Auth("admin"))
			r.Method("GET", "/admin/moderation/releases", httpx.H(a.moderationQueue))
			r.Method("POST", "/admin/releases/{id}/decision", httpx.H(a.decision))
			r.Method("PUT", "/admin/tracks/{id}/territories", httpx.H(a.territories))
			r.Method("DELETE", "/admin/tracks/{id}", httpx.H(a.removeTrack))
		})
	})
	r.Method("GET", "/internal/tracks", httpx.H(a.internalTracks))
	r.Method("GET", "/internal/labels/{id}/albums", httpx.H(a.internalLabelAlbums))
	httpx.Serve(c.Addr, r)
}
