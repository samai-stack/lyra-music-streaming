// Package bus — работа с Kafka (локально Redpanda) через franz-go.
package bus

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Темы событий (этап 8.5).
const (
	TopicPlayEvents       = "play.events"
	TopicUploadReceived   = "upload.received"
	TopicReleasePublished = "release.published"
	TopicTrackRemoved     = "track.removed"
	TopicReleaseSubmitted = "release.submitted"
	TopicReleaseModerated = "release.moderated"
	TopicTranscodeDone    = "transcode.completed"
	TopicMinioEvents      = "minio.events"
)

type Producer struct{ c *kgo.Client }

func NewProducer(brokers string) *Producer {
	c, err := kgo.NewClient(
		kgo.SeedBrokers(strings.Split(brokers, ",")...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.ProducerLinger(5*time.Millisecond),
		kgo.AllowAutoTopicCreation(),
	)
	if err != nil {
		panic(err)
	}
	return &Producer{c: c}
}

// Publish синхронно пишет событие (ключ определяет партицию).
func (p *Producer) Publish(ctx context.Context, topic, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return p.c.ProduceSync(ctx, &kgo.Record{Topic: topic, Key: []byte(key), Value: b}).FirstErr()
}

// PublishBatch пишет пачку событий одним вызовом.
func (p *Producer) PublishBatch(ctx context.Context, topic string, keys []string, vals []any) error {
	recs := make([]*kgo.Record, 0, len(vals))
	for i, v := range vals {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		recs = append(recs, &kgo.Record{Topic: topic, Key: []byte(keys[i]), Value: b})
	}
	return p.c.ProduceSync(ctx, recs...).FirstErr()
}

// Handler обрабатывает одно сообщение; ошибка — повтор через паузу.
type Handler func(ctx context.Context, rec *kgo.Record) error

// Consume — консьюмер группы: обрабатывает каждое сообщение и коммитит после успеха
// (at-least-once; обработчики идемпотентны).
func Consume(ctx context.Context, brokers, group string, topics []string, h Handler) {
	c := Client(brokers, group, topics)
	defer c.Close()
	for ctx.Err() == nil {
		fetches := c.PollFetches(ctx)
		fetches.EachError(func(t string, p int32, err error) {
			slog.Warn("fetch error", "topic", t, "err", err)
			time.Sleep(time.Second)
		})
		fetches.EachRecord(func(rec *kgo.Record) {
			for attempt := 0; ctx.Err() == nil; attempt++ {
				if err := h(ctx, rec); err != nil {
					slog.Error("handler failed, retry", "topic", rec.Topic, "err", err, "attempt", attempt)
					time.Sleep(time.Duration(min(attempt+1, 10)) * time.Second)
					continue
				}
				break
			}
		})
		if err := c.CommitUncommittedOffsets(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("commit failed", "err", err)
		}
	}
}

// Client отдаёт сырой клиент для сервисов со своим циклом (stream-processor).
func Client(brokers, group string, topics []string) *kgo.Client {
	c, err := kgo.NewClient(
		kgo.SeedBrokers(strings.Split(brokers, ",")...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topics...),
		kgo.DisableAutoCommit(),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.AllowAutoTopicCreation(),
	)
	if err != nil {
		panic(err)
	}
	return c
}

// Unmarshal — короткий помощник для обработчиков.
func Unmarshal(rec *kgo.Record, v any) error { return json.Unmarshal(rec.Value, v) }
