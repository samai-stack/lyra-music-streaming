-- ClickHouse: сырые события прослушиваний и агрегаты (этапы 5 и 6).
CREATE DATABASE IF NOT EXISTS lyra;

-- Сырые события. ReplacingMergeTree по event_id: повторная запись той же пачки
-- после сбоя схлопывается. Хранятся 2 года, чтобы любой отчёт можно было пересчитать.
CREATE TABLE IF NOT EXISTS lyra.play_events
(
    event_id     String,
    type         LowCardinality(String),
    track_id     String,
    session_id   String,
    user_id      String,
    device_id    String,
    country      LowCardinality(String),
    plan         LowCardinality(String),
    artist_ids   Array(String),
    label_id     String,
    played_ms    UInt32,
    ts           DateTime64(3, 'UTC'),
    received_at  DateTime64(3, 'UTC'),
    fraud        UInt8,
    fraud_reason LowCardinality(String),
    day          Date DEFAULT toDate(ts)
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(ts)
ORDER BY (track_id, day, event_id)
TTL toDateTime(ts) + INTERVAL 2 YEAR;

-- Агрегаты по (трек, день, страна, тариф, лейбл): основа статистики и роялти.
CREATE TABLE IF NOT EXISTS lyra.play_agg
(
    track_id  String,
    day       Date,
    country   LowCardinality(String),
    plan      LowCardinality(String),
    label_id  String,
    plays     UInt64,
    played_ms UInt64
)
ENGINE = SummingMergeTree
PARTITION BY toYYYYMM(day)
ORDER BY (track_id, day, country, plan, label_id);

CREATE MATERIALIZED VIEW IF NOT EXISTS lyra.play_agg_mv TO lyra.play_agg AS
SELECT track_id, day, country, plan, label_id, count() AS plays, sum(played_ms) AS played_ms
FROM lyra.play_events
WHERE type = 'counted' AND fraud = 0
GROUP BY track_id, day, country, plan, label_id;

-- Те же агрегаты в разрезе исполнителя (у трека бывает несколько исполнителей).
CREATE TABLE IF NOT EXISTS lyra.play_agg_artist
(
    artist_id String,
    track_id  String,
    day       Date,
    country   LowCardinality(String),
    plays     UInt64
)
ENGINE = SummingMergeTree
PARTITION BY toYYYYMM(day)
ORDER BY (artist_id, day, track_id, country);

CREATE MATERIALIZED VIEW IF NOT EXISTS lyra.play_agg_artist_mv TO lyra.play_agg_artist AS
SELECT arrayJoin(artist_ids) AS artist_id, track_id, day, country, count() AS plays
FROM lyra.play_events
WHERE type = 'counted' AND fraud = 0
GROUP BY artist_id, track_id, day, country;
