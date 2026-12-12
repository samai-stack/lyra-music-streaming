// Package pg подключает сервис к его собственной базе PostgreSQL (database per service)
// и применяет схему при старте.
package pg

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Connect ждёт, пока база поднимется, и применяет schema (идемпотентный DDL).
func Connect(ctx context.Context, dsn, schema string) *pgxpool.Pool {
	var pool *pgxpool.Pool
	var err error
	for i := 0; i < 60; i++ {
		pool, err = pgxpool.New(ctx, dsn)
		if err == nil {
			if err = pool.Ping(ctx); err == nil {
				break
			}
			pool.Close()
		}
		slog.Warn("postgres not ready", "err", err)
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		panic(err)
	}
	if schema != "" {
		if _, err := pool.Exec(ctx, schema); err != nil {
			panic("apply schema: " + err.Error())
		}
	}
	return pool
}
