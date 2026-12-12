# Lyra — сервис потоковой музыки

Вторая часть СРС: реализация системы, спроектированной в первой части
(«Архитектура музыкального сервиса»). Слушатели ищут и слушают музыку, собирают
плейлисты и получают рекомендации; лейблы загружают релизы и получают отчёты по роялти;
администраторы модерируют каталог и блокируют накрутки.

Репозиторий: https://github.com/samai-stack/lyra-music-streaming

Весь стек (23 рабочих контейнера и 3 одноразовых init-контейнера) поднимается одной командой `docker compose up -d --build`.

---

## 1. Архитектура

Микросервисы по бизнес-функциям, у каждого своё хранилище (*database per service*),
синхронно — REST через API Gateway и gRPC между сервисами, асинхронно — события через Kafka.

```
 клиент ──► API Gateway (Traefik, :8000) ── forward-auth: JWT, лимиты ──► auth
              │
              ├─► auth ─────────── PostgreSQL users
              ├─► subscription ─── PostgreSQL billing ──HTTP──► payment-mock (внешний шлюз)
              ├─► catalog ──────── PostgreSQL catalog (+ Redis-кэш, gRPC :9090)
              ├─► search ───────── Meilisearch
              ├─► playback ─────── Redis (сессии, «что играет») ──gRPC──► catalog
              ├─► library ──────── ScyllaDB (Cassandra)
              ├─► recommendations ─ ScyllaDB
              ├─► upload ───────── PostgreSQL uploads + MinIO (S3)
              ├─► stats ────────── ClickHouse + PostgreSQL royalties
              └─► notification
 клиент ◄── CDN (nginx, :8088) ◄── MinIO        аудио идёт мимо API, по подписанным ссылкам

 Kafka (Redpanda): play.events, upload.received, transcode.completed, release.submitted,
                   release.moderated, release.published, track.removed
 Воркеры: transcoder (ffmpeg → HLS 96/160/320), stream-processor (дедупликация,
          антифрод, окна 5 с → Redis INCRBY, сырые события → ClickHouse)
```

Компоненты из документа заменены локальными аналогами с тем же протоколом:

| В архитектуре (1-я часть) | Здесь | Почему так |
|---|---|---|
| S3 | MinIO | S3-совместимый API, presigned-ссылки |
| CDN | nginx + `secure_link` | подписанные ссылки ≤ 1 ч, кэш сегментов |
| Kafka | Redpanda | Kafka-протокол, один бинарник |
| Flink | сервис `stream-processor` (Go) | те же окна, дедупликация и антифрод, но без кластера |
| Cassandra | ScyllaDB | CQL-совместима |
| OpenSearch | Meilisearch | поиск с опечатками, легче для ноутбука |
| Внешний платёжный шлюз | `payment-mock` | имитация провайдера с Idempotency-Key |
| Kubernetes | Docker Compose | — |

## 2. Быстрый старт

Нужен только Docker Desktop (Compose v2) и, для seed и тестов, Python 3.10+ (без пакетов).

```powershell
copy .env.example .env          # тестовые значения для локального запуска
docker compose up -d --build    # первая сборка ≈ 5–10 мин
docker compose ps               # все сервисы должны стать healthy
python seed/seed.py             # демо-данные (≈ 1 мин)
python -m unittest discover -s tests -v   # интеграционные тесты
```

| Адрес | Что там |
|---|---|
| http://localhost:8000 | API Gateway — все запросы `/v1/...` |
| http://localhost:8082 | Swagger UI (OpenAPI 3, `docs/openapi.yaml`) |
| http://localhost:8088 | CDN (HLS-сегменты и обложки) |
| http://localhost:8089 | payment-mock (`GET /v1/charges` — все списания) |
| http://localhost:8081 | панель Traefik |
| http://localhost:9001 | консоль MinIO |
| http://localhost:5173 | веб-клиент (`npm --prefix client install && npm --prefix client run dev`) |

Мониторинг (Prometheus + Grafana, дашборд метрик из NFR) — по желанию:
`docker compose --profile monitoring up -d`, затем http://localhost:3000.

Остановить: `docker compose down` (данные сохранятся в томах); с нуля: `docker compose down -v`.

## 3. Конфигурация

Все настройки — переменные окружения (`.env`, шаблон `.env.example`): пароли БД,
`JWT_SECRET`, `CDN_SECRET`, ключи MinIO и Meilisearch, публичные адреса, учётка администратора
(`ADMIN_EMAIL` / `ADMIN_PASSWORD`, создаётся сервисом auth при старте), интервал пересчёта
рекомендаций `RECS_INTERVAL`. Адреса зависимостей сервисов задаются в `docker-compose.yml`
(`PG_DSN`, `REDIS_ADDR`, `KAFKA_BROKERS`, `PAYMENT_GATEWAY_URL` и т. д.).

## 4. База данных и миграции

ER-модель первой части (13 сущностей, центральная — Track) разложена по хранилищам, как в таблице 11:

| Хранилище | Таблицы | Файл схемы |
|---|---|---|
| PostgreSQL `catalog` | labels, artists, albums, tracks, track_artists (+ track_media, track_lyrics) | `services/catalog/schema.sql` |
| PostgreSQL `users` | users, refresh_tokens | `services/auth/schema.sql` |
| PostgreSQL `billing` | plans, subscriptions, payments | `services/subscription/schema.sql` |
| PostgreSQL `royalties` | royalty_statements | `services/stats/schema.sql` |
| PostgreSQL `uploads` | releases, release_tracks | `services/upload/schema.sql` |
| ScyllaDB | playlists, playlist_tracks, likes, follows_by_user / followers_by_artist … | `infra/scylla/schema.cql` |
| ClickHouse | play_events (сырые, TTL 2 года), play_agg, play_agg_artist | `infra/clickhouse/schema.sql` |

Ключевые ограничения из п. 6.2: `tracks.isrc UNIQUE`; одна активная подписка —
`UNIQUE (user_id) WHERE status = 'ACTIVE'`; `payments.idempotency_key UNIQUE`; лайк —
первичный ключ `(user_id, track_id)`; позиция в плейлисте — `double`; индексы
`albums(artist_id, release_date)`, `tracks(album_id)`; ClickHouse отсортирован по `(track_id, day)`.

**Миграции.** Базы создаёт `infra/postgres/init/01-databases.sql`; таблицы — сам сервис при
старте: `schema.sql` встроен в бинарник (`go:embed`) и написан идемпотентно
(`CREATE … IF NOT EXISTS`), поэтому повторный запуск безопасен. Схемы ScyllaDB и ClickHouse
применяют init-контейнеры `scylla-init` и `docker-entrypoint-initdb.d`.

**Seed.** `python seed/seed.py` проходит весь путь через публичный API: лейбл создаёт релиз,
загружает сгенерированное аудио и обложку в S3 по presigned-ссылкам, transcoder режет HLS,
администратор одобряет релиз, catalog публикует его; затем создаются слушатели, плейлист,
лайк, подписка на исполнителя и премиум-подписка (через payment-mock). Скрипт идемпотентен.
Демо-учётки — в `seed/demo_accounts.json`, id созданных объектов — в `seed/demo_ids.json`.

## 5. Тесты

* **Интеграционные** — `tests/test_api.py`, 36 тестов, только стандартная библиотека Python.
  Ходят в поднятый стек через Gateway, как настоящий клиент:
  регистрация/вход/ротация refresh-токена, единый формат ошибок, ролевой доступ,
  идемпотентная оплата и отказ банка через payment-mock, плейлисты с дробными позициями и
  курсором, лайки и подписки, поиск в неверной раскладке и транслитом, подписанная ссылка
  на CDN и отказ по поддельной подписи, подписанные пачки событий (202, повтор, неверная
  подпись), офлайн только по подписке, права по странам (403 NOT_AVAILABLE_IN_REGION),
  продолжение на другом устройстве, идемпотентное создание релиза и прямая загрузка в S3,
  модерация, блокировка аккаунта, роялти.
  ```powershell
  python -m unittest discover -s tests -v
  ```
* **Модульные (Go)** — `*_test.go` в `pkg/` и `services/`: дедупликация и окна
  stream-processor, дробные позиции, варианты поискового запроса, circuit breaker и др.
  ```powershell
  docker run --rm -v "${PWD}:/src" -w /src golang:1.26-alpine go test ./pkg/... ./services/...
  ```

## 6. Примеры запросов

PowerShell (`curl.exe`) или bash (`curl`); `$T` — access-токен.

```bash
# Регистрация и вход
curl -s -X POST localhost:8000/v1/auth/register -H "Content-Type: application/json" \
  -d '{"email":"me@example.com","password":"secret-pass-1","country":"KZ"}'
curl -s -X POST localhost:8000/v1/auth/token -H "Content-Type: application/json" \
  -d '{"grant_type":"password","login":"me@example.com","password":"secret-pass-1"}'

# Поиск: «Yjxyjq» — это «Ночной», набранное в английской раскладке
curl -s "localhost:8000/v1/search?q=Yjxyjq&type=track"

# Нажатие «play»: подписанная ссылка на HLS-манифест
curl -s -X POST localhost:8000/v1/playback/sessions -H "Authorization: Bearer $T" \
  -H "Content-Type: application/json" -d '{"track_id":"trk_...","device_id":"dev_1","network":"cellular"}'

# Оформить подписку (повтор с тем же ключом не спишет деньги второй раз)
curl -s -X POST localhost:8000/v1/subscriptions -H "Authorization: Bearer $T" \
  -H "Idempotency-Key: order-42" -H "Content-Type: application/json" \
  -d '{"plan_id":"premium","payment_method":"mock_ok"}'

# Плейлист: создать и изменить несколько позиций одним запросом
curl -s -X POST localhost:8000/v1/playlists -H "Authorization: Bearer $T" \
  -H "Content-Type: application/json" -d '{"title":"В дорогу"}'
curl -s -X PATCH localhost:8000/v1/playlists/pl_.../tracks -H "Authorization: Bearer $T" \
  -H "Content-Type: application/json" \
  -d '{"ops":[{"op":"add","track_id":"trk_..."},{"op":"move","entry_id":"e_...","position":3.5}]}'
```

Ошибки всегда в одном формате:
```json
{"error": {"code": "NOT_AVAILABLE_IN_REGION", "message": "Трек недоступен в вашей стране", "request_id": "9c1f2e7a40b1d3e5"}}
```
Полный список методов — в Swagger UI (http://localhost:8082).

## 7. Нефункциональные требования в коде

* **Безопасность.** JWT (access 15 мин, refresh 30 дней с ротацией) проверяет Gateway через
  forward-auth; клиентские заголовки личности стираются до проверки. Пароли — bcrypt.
  Роли listener / artist / label / admin. Ссылки на аудио подписаны и живут ≤ 1 ч; пачки
  событий подписаны HMAC ключом устройства. Блокировка аккаунта отзывает доступ сразу.
* **Лимиты.** 300 запросов/мин на пользователя, 10/с на подсказки, 5 попыток входа/мин →
  `429` + `Retry-After` (счётчики в Redis).
* **Идемпотентность.** `Idempotency-Key` для оплаты и создания релиза; PUT/DELETE для лайков и подписок.
* **Учёт прослушиваний (этап 5).** Приём не пишет в БД — события в Kafka, ответ 202;
  stream-processor отбрасывает повторы по `event_id`, отсеивает накрутки, суммирует окнами
  по 5 с (один `INCRBY` на трек) и пишет сырые события в ClickHouse для роялти.
* **Логирование.** Каждый запрос — JSON-строка в stdout (сервис, метод, путь, статус, время,
  `request_id`); тот же `request_id` возвращается в заголовке `X-Request-Id` и в теле ошибки.
  `docker compose logs -f playback`.
* **Метрики и надёжность.** `/metrics` у каждого сервиса (p95 API, ошибки выдачи ссылок,
  задержка событий), `/healthz` + healthcheck в Docker, `restart: unless-stopped`,
  circuit breaker и таймауты на межсервисных вызовах.

## 8. Структура репозитория

```
services/<имя>/      Go-микросервисы (auth, subscription, catalog, search, playback, library,
                     recommendations, upload, transcoder, stream-processor, stats,
                     notification, payment-mock)
pkg/                 общие пакеты: httpx (ошибки, логи), bus (Kafka), token (JWT), rdb, pg …
proto/               gRPC-контракт Catalog ↔ Playback
infra/               конфиги Gateway, CDN, схемы ScyllaDB/ClickHouse, мониторинг
seed/                seed.py, демо-учётки
tests/               интеграционные тесты
docs/                openapi.yaml, отчёт по СРСП
client/              веб- и десктоп-клиент (React + Vite + Electron) — опционально
Dockerfile           один многоэтапный Dockerfile для всех Go-сервисов (--build-arg SERVICE=…)
docker-compose.yml   вся система
```

## 9. Соответствие требованиям первой части

Подробно — в отчёте `docs/Отчёт_СРСП.docx`. Кратко: реализованы все 15 функциональных
требований и все методы таблицы 15. Отклонения — замена тяжёлых компонентов локальными
аналогами (таблица в разделе 1) и упрощения, которые на одной машине не проверить:
DRM офлайн-файлов — собственный ключ AES-256-GCM на устройство вместо коммерческого
DRM (Widevine/FairPlay); push — через ленту
уведомлений и SSE вместо APNs/FCM; репликация ×3 и две зоны доступности — только в описании
(локально replication_factor = 1).
