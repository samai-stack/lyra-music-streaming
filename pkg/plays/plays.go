// Package plays — ключи счётчиков прослушиваний в Redis (быстрая дорога, этап 5.2).
// Обычный трек: один ключ plays:{id}. Горячий трек (премьера) пишется в несколько
// шардов plays:{id}:s{N}, которые суммируются при чтении.
package plays

import (
	"context"
	"fmt"
	"strconv"

	"github.com/redis/go-redis/v9"
)

const Shards = 8

func Key(trackID string) string { return "plays:" + trackID }

func ShardKey(trackID string, n int) string { return fmt.Sprintf("plays:%s:s%d", trackID, n) }

func keys(trackID string) []string {
	k := make([]string, 0, Shards+1)
	k = append(k, Key(trackID))
	for i := 0; i < Shards; i++ {
		k = append(k, ShardKey(trackID, i))
	}
	return k
}

// Get читает счётчики пачки треков одним запросом.
func Get(ctx context.Context, c *redis.Client, trackIDs []string) map[string]int64 {
	out := make(map[string]int64, len(trackIDs))
	if len(trackIDs) == 0 {
		return out
	}
	pipe := c.Pipeline()
	cmds := make([]*redis.SliceCmd, len(trackIDs))
	for i, id := range trackIDs {
		cmds[i] = pipe.MGet(ctx, keys(id)...)
	}
	_, _ = pipe.Exec(ctx)
	for i, id := range trackIDs {
		var sum int64
		vals, _ := cmds[i].Result()
		for _, v := range vals {
			if s, ok := v.(string); ok {
				n, _ := strconv.ParseInt(s, 10, 64)
				sum += n
			}
		}
		out[id] = sum
	}
	return out
}
