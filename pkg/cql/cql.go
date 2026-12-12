// Package cql — подключение к ScyllaDB (совместима с Cassandra).
package cql

import (
	"log/slog"
	"strings"
	"time"

	"github.com/gocql/gocql"
)

func Connect(hosts, keyspace string) *gocql.Session {
	cluster := gocql.NewCluster(strings.Split(hosts, ",")...)
	cluster.Keyspace = keyspace
	cluster.Consistency = gocql.Quorum // при RF=1 локально кворум = 1 узел; в проде RF=3
	cluster.Timeout = 5 * time.Second
	cluster.ConnectTimeout = 5 * time.Second
	for i := 0; ; i++ {
		s, err := cluster.CreateSession()
		if err == nil {
			return s
		}
		if i > 90 {
			panic(err)
		}
		slog.Warn("scylla not ready", "err", err)
		time.Sleep(2 * time.Second)
	}
}
