// Package cfg читает настройки сервисов из переменных окружения.
package cfg

import (
	"os"
	"strconv"
	"time"
)

func Str(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func Int(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func Dur(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}

// Common — настройки, общие для всех сервисов.
type Common struct {
	Addr      string
	JWTSecret string
	Redis     string
	Brokers   string
}

func Load() Common {
	return Common{
		Addr:      Str("HTTP_ADDR", ":8080"),
		JWTSecret: Str("JWT_SECRET", "dev-secret-change-me"),
		Redis:     Str("REDIS_ADDR", "redis:6379"),
		Brokers:   Str("KAFKA_BROKERS", "redpanda:9092"),
	}
}
