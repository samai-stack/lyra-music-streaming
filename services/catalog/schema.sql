-- PostgreSQL catalog: Label, Artist, Album, Track, TrackArtist (этап 6).
-- Связанные справочники: нужны JOIN и транзакции при публикации релиза.
CREATE TABLE IF NOT EXISTS labels (
    id         text PRIMARY KEY,
    name       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS artists (
    id         text PRIMARY KEY,
    name       text NOT NULL,
    bio        text NOT NULL DEFAULT '',
    image_url  text NOT NULL DEFAULT '',
    label_id   text REFERENCES labels(id),
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Album: id совпадает с id релиза в Upload.
CREATE TABLE IF NOT EXISTS albums (
    id            text PRIMARY KEY,
    title         text NOT NULL,
    type          text NOT NULL DEFAULT 'album' CHECK (type IN ('album','single','ep')),
    artist_id     text NOT NULL REFERENCES artists(id),
    label_id      text NOT NULL REFERENCES labels(id),
    release_date  date NOT NULL,
    cover_url     text NOT NULL DEFAULT '',
    genre         text NOT NULL DEFAULT '',
    status        text NOT NULL DEFAULT 'moderation'
                  CHECK (status IN ('moderation','approved','rejected','published','removed')),
    reject_reason text,
    submitted_by  text,
    submitted_at  timestamptz NOT NULL DEFAULT now(),
    moderated_at  timestamptz,
    moderated_by  text,
    published_at  timestamptz,
    warmed_at     timestamptz
);
-- Дискография исполнителя
CREATE INDEX IF NOT EXISTS albums_artist_date ON albums(artist_id, release_date DESC);
CREATE INDEX IF NOT EXISTS albums_status ON albums(status, release_date);

CREATE TABLE IF NOT EXISTS tracks (
    id         text PRIMARY KEY,
    album_id   text NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    title      text NOT NULL,
    position   int  NOT NULL,
    isrc       text NOT NULL UNIQUE,         -- международный код записи, по нему лейблы сверяют отчёты
    explicit   boolean NOT NULL DEFAULT false,
    countries  text[] NOT NULL DEFAULT '{}', -- где трек доступен по лицензии; проверяется при каждой выдаче ссылки
    published  boolean NOT NULL DEFAULT false,
    removed    boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS tracks_album ON tracks(album_id);

-- TrackArtist: у трека бывает несколько исполнителей (feat.), роль в поле role.
CREATE TABLE IF NOT EXISTS track_artists (
    track_id  text NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    artist_id text NOT NULL REFERENCES artists(id),
    role      text NOT NULL DEFAULT 'main' CHECK (role IN ('main','feat')),
    ord       int  NOT NULL DEFAULT 0,
    PRIMARY KEY (track_id, artist_id)
);
CREATE INDEX IF NOT EXISTS track_artists_artist ON track_artists(artist_id);

-- Результат перекодирования. Может прийти раньше, чем релиз отправлен на модерацию,
-- поэтому хранится отдельно и присоединяется по track_id.
CREATE TABLE IF NOT EXISTS track_media (
    track_id    text PRIMARY KEY,
    ok          boolean NOT NULL,
    error       text,
    duration_ms bigint NOT NULL DEFAULT 0,
    hls_prefix  text NOT NULL DEFAULT '',
    qualities   int[] NOT NULL DEFAULT '{}',
    updated_at  timestamptz NOT NULL DEFAULT now()
);

-- Тексты песен (LRC или обычный текст). Добавляет правообладатель или админ.
CREATE TABLE IF NOT EXISTS track_lyrics (
    track_id   text PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE,
    lrc        text NOT NULL,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now()
);
