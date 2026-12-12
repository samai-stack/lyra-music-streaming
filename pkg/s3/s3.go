// Package s3 — клиент MinIO (совместим с S3).
package s3

import (
	"log/slog"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// New создаёт клиент. Region задан явно, чтобы подпись ссылок не требовала
// сетевого запроса: так можно подписывать ссылки для публичного адреса MinIO.
func New(endpoint, access, secret string) *minio.Client {
	secure := strings.HasPrefix(endpoint, "https://")
	endpoint = strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
	for i := 0; ; i++ {
		c, err := minio.New(endpoint, &minio.Options{
			Creds:  credentials.NewStaticV4(access, secret, ""),
			Secure: secure,
			Region: "us-east-1",
		})
		if err == nil {
			return c
		}
		if i > 30 {
			panic(err)
		}
		slog.Warn("minio client", "err", err)
		time.Sleep(2 * time.Second)
	}
}
