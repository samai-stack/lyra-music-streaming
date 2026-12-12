#!/bin/sh
# Бакеты S3 (MinIO) и уведомление о загрузке исходников в Kafka (этап 8.2:
# «после загрузки S3 сообщает об этом, и Upload публикует событие upload.received»).
set -e
until mc alias set lyra http://minio:9000 "$MINIO_ROOT_USER" "$MINIO_ROOT_PASSWORD" >/dev/null 2>&1; do
  echo "waiting for minio"; sleep 2
done
mc mb --ignore-existing lyra/originals   # исходники от лейблов (FLAC/WAV/MP3)
mc mb --ignore-existing lyra/hls         # перекодированные сегменты
mc mb --ignore-existing lyra/covers      # обложки
mc anonymous set download lyra/covers
# HLS читает только CDN (по IP контейнера): прямой доступ к сегментам в обход
# подписанных ссылок закрыт, в том числе с хоста через проброшенный порт 9000.
mc anonymous set-json /policy-hls.json lyra/hls
mc event add lyra/originals arn:minio:sqs::PRIMARY:kafka --event put --ignore-existing || true
mc event ls lyra/originals
echo "minio ready"
