// Package rdb — подключение к Redis и общие помощники (идемпотентность, лимиты).
package rdb

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

func Connect(addr string) *redis.Client {
	c := redis.NewClient(&redis.Options{Addr: addr})
	for i := 0; i < 60; i++ {
		err := c.Ping(context.Background()).Err()
		if err == nil {
			return c
		}
		slog.Warn("redis not ready", "err", err)
		time.Sleep(time.Second)
	}
	panic("redis unavailable")
}

// Allow — окно фиксированной длины: не более n запросов за window по ключу.
// Возвращает false и время до сброса окна при превышении.
func Allow(ctx context.Context, c *redis.Client, key string, n int64, window time.Duration) (bool, time.Duration) {
	pipe := c.TxPipeline()
	incr := pipe.Incr(ctx, key)
	pipe.ExpireNX(ctx, key, window)
	ttl := pipe.TTL(ctx, key)
	if _, err := pipe.Exec(ctx); err != nil {
		return true, 0 // лимитер не должен ронять сервис
	}
	if incr.Val() > n {
		return false, ttl.Val()
	}
	return true, 0
}

// Idempotent выполняет fn один раз для ключа: повтор с тем же ключом возвращает
// сохранённый результат первой попытки (Idempotency-Key, этап 8.1).
func Idempotent[T any](ctx context.Context, c *redis.Client, key string, ttl time.Duration, fn func() (T, error)) (T, bool, error) {
	var zero T
	k := "idem:" + key
	get := func() (T, bool) {
		var v T
		b, err := c.Get(ctx, k).Bytes()
		if err == nil && json.Unmarshal(b, &v) == nil {
			return v, true
		}
		return v, false
	}
	if v, ok := get(); ok {
		return v, true, nil
	}
	lock := k + ":lock"
	ok, err := c.SetNX(ctx, lock, 1, 30*time.Second).Result()
	if err != nil {
		return zero, false, err
	}
	if !ok {
		// параллельный запрос с тем же ключом ещё выполняется — ждём его результат
		for i := 0; i < 100; i++ {
			time.Sleep(100 * time.Millisecond)
			if v, ok := get(); ok {
				return v, true, nil
			}
		}
		return zero, false, context.DeadlineExceeded
	}
	defer c.Del(ctx, lock)
	v, err := fn()
	if err != nil {
		return zero, false, err
	}
	b, _ := json.Marshal(v)
	c.Set(ctx, k, b, ttl)
	return v, false, nil
}
