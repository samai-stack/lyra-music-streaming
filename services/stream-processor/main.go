// Stream-processor — замена Apache Flink из документа (этап 5.2), та же логика:
//  1. дедупликация по event_id за 24 часа;
//  2. антифрод до попадания в роялти;
//  3. быстрая дорога: окна по 5 с → один INCRBY в Redis на трек (горячие — по шардам);
//  4. точная дорога: сырые события → ClickHouse (агрегаты строятся материализованными представлениями).
//
// Гарантия «ровно один раз» для денег: офсеты Kafka коммитятся только после записи
// в ClickHouse и Redis; при повторной доставке ReplacingMergeTree схлопывает строки
// по event_id, а отчёты по роялти считают uniqExact(event_id).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/redis/go-redis/v9"
	"github.com/twmb/franz-go/pkg/kgo"

	"lyra/pkg/bus"
	"lyra/pkg/cfg"
	"lyra/pkg/events"
	"lyra/pkg/plays"
	"lyra/pkg/rdb"
)

const (
	windowSize = 5 * time.Second
	dedupTTL   = 24 * time.Hour
)

var (
	statEvents, statDups, statFraud, statFlushes atomic.Int64
	lastLagMS                                    atomic.Int64
)

type redisState struct {
	c   *redis.Client
	ctx context.Context
}

func (s redisState) IncrUserTrackDay(u, t string, d time.Time) int64 {
	k := fmt.Sprintf("af:ut:%s:%s:%s", u, t, d.UTC().Format("20060102"))
	n, _ := s.c.Incr(s.ctx, k).Result()
	if n == 1 {
		s.c.Expire(s.ctx, k, 48*time.Hour)
	}
	return n
}

func (s redisState) UsersOnDevice(dev, u string) int64 {
	k := "af:dev:" + dev
	s.c.SAdd(s.ctx, k, u)
	s.c.Expire(s.ctx, k, 30*24*time.Hour)
	n, _ := s.c.SCard(s.ctx, k).Result()
	return n
}

func (s redisState) IsBlocked(u string) bool {
	ok, _ := s.c.SIsMember(s.ctx, "blocked_users", u).Result()
	return ok
}

func connectCH() driver.Conn {
	for i := 0; ; i++ {
		conn, err := clickhouse.Open(&clickhouse.Options{
			Addr: []string{cfg.Str("CLICKHOUSE_ADDR", "clickhouse:9000")},
			Auth: clickhouse.Auth{Database: "lyra", Username: cfg.Str("CLICKHOUSE_USER", "default"), Password: cfg.Str("CLICKHOUSE_PASSWORD", "")},
		})
		if err == nil {
			if err = conn.Ping(context.Background()); err == nil {
				return conn
			}
		}
		if i > 60 {
			panic(err)
		}
		slog.Warn("clickhouse not ready", "err", err)
		time.Sleep(2 * time.Second)
	}
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	c := cfg.Load()
	ctx := context.Background()
	rds := rdb.Connect(c.Redis)
	ch := connectCH()
	st := redisState{c: rds, ctx: ctx}
	kc := bus.Client(c.Brokers, "stream-processor", []string{bus.TopicPlayEvents})
	defer kc.Close()

	go serveHealth(c.Addr)

	win := NewWindow()
	deadline := time.Now().Add(windowSize)
	for {
		pctx, cancel := context.WithDeadline(ctx, deadline)
		fetches := kc.PollFetches(pctx)
		cancel()
		fetches.EachError(func(t string, p int32, err error) {
			if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
				slog.Warn("fetch", "err", err)
			}
		})
		var batch []events.PlayEvent
		fetches.EachRecord(func(rec *kgo.Record) {
			var e events.PlayEvent
			if json.Unmarshal(rec.Value, &e) == nil && e.EventID != "" {
				batch = append(batch, e)
			}
		})
		if len(batch) > 0 {
			process(ctx, rds, st, win, batch)
		}
		if time.Now().After(deadline) {
			if win.Len() > 0 {
				for attempt := 0; ; attempt++ {
					if err := flush(ctx, ch, rds, win); err != nil {
						slog.Error("flush failed, retry", "err", err, "attempt", attempt)
						time.Sleep(time.Duration(min(attempt+1, 10)) * time.Second)
						continue
					}
					break
				}
				// Офсеты коммитятся только после успешной записи обеих дорог.
				if err := kc.CommitUncommittedOffsets(ctx); err != nil {
					slog.Warn("commit", "err", err)
				}
				win = NewWindow()
			}
			deadline = time.Now().Add(windowSize)
		}
	}
}

// process: дедупликация (окно + Redis за 24 ч) и антифрод.
func process(ctx context.Context, rds *redis.Client, st redisState, win *Window, batch []events.PlayEvent) {
	pipe := rds.Pipeline()
	cmds := make([]*redis.IntCmd, len(batch))
	for i, e := range batch {
		cmds[i] = pipe.Exists(ctx, "seen:"+e.EventID)
	}
	_, _ = pipe.Exec(ctx)
	for i, e := range batch {
		statEvents.Add(1)
		if n, _ := cmds[i].Result(); n > 0 {
			statDups.Add(1)
			continue // уже посчитано в одном из прошлых окон
		}
		reason := Verdict(&e, st)
		if !win.Add(e, reason) {
			statDups.Add(1)
			continue
		}
		if reason != "" {
			statFraud.Add(1)
		}
		lastLagMS.Store(time.Since(e.Received).Milliseconds())
	}
}

func flush(ctx context.Context, ch driver.Conn, rds *redis.Client, win *Window) error {
	// 1. Точная дорога: сырые события в ClickHouse одной пачкой.
	b, err := ch.PrepareBatch(ctx, `INSERT INTO lyra.play_events (event_id, type, track_id, session_id, user_id, device_id,
		country, plan, artist_ids, label_id, played_ms, ts, received_at, fraud, fraud_reason)`)
	if err != nil {
		return err
	}
	for _, r := range win.Rows {
		var fraud uint8
		if r.Fraud {
			fraud = 1
		}
		played := r.PlayedMS
		if played < 0 {
			played = 0
		}
		artists := r.ArtistIDs
		if artists == nil {
			artists = []string{}
		}
		if err := b.Append(r.EventID, r.Type, r.TrackID, r.SessionID, r.UserID, r.DeviceID,
			strings.ToUpper(r.Country), r.Plan, artists, r.LabelID, uint32(played), r.TS.UTC(), r.Received.UTC(), fraud, r.FraudReason); err != nil {
			return err
		}
	}
	if err := b.Send(); err != nil {
		return err
	}
	// 2. Быстрая дорога: один INCRBY на трек за окно + отметка event_id для дедупликации на 24 ч.
	pipe := rds.Pipeline()
	for _, op := range win.Plan(plays.Key, plays.ShardKey, plays.Shards) {
		pipe.IncrBy(ctx, op.Key, op.By)
	}
	for id := range win.Seen {
		pipe.Set(ctx, "seen:"+id, 1, dedupTTL)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return err
	}
	statFlushes.Add(1)
	slog.Info("window flushed", "events", win.Len(), "tracks", len(win.Counts))
	return nil
}

func serveHealth(addr string) {
	http.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	// Метрики для Prometheus (этап 7.3): задержка событий, дубли, фрод.
	http.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "lyra_stream_events_total %d\n", statEvents.Load())
		fmt.Fprintf(w, "lyra_stream_duplicates_total %d\n", statDups.Load())
		fmt.Fprintf(w, "lyra_stream_fraud_total %d\n", statFraud.Load())
		fmt.Fprintf(w, "lyra_stream_flushes_total %d\n", statFlushes.Load())
		fmt.Fprintf(w, "lyra_stream_event_lag_ms %d\n", lastLagMS.Load())
	})
	if err := http.ListenAndServe(addr, nil); err != nil {
		panic(err)
	}
}
