#!/bin/sh
# Темы событий (этап 8.5). play.events — 48 партиций, ключ user_id (этап 5).
set -e
B="-X brokers=redpanda:9092"
until rpk cluster info $B >/dev/null 2>&1; do echo "waiting for redpanda"; sleep 2; done
create() { rpk topic create "$1" -p "$2" $B 2>&1 | grep -v "TOPIC_ALREADY_EXISTS" || true; }
create play.events 48
create upload.received 6
create transcode.completed 6
create release.submitted 3
create release.moderated 3
create release.published 3
create track.removed 3
create minio.events 3
rpk topic list $B
