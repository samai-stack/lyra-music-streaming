-- PostgreSQL uploads: черновики релизов до передачи в каталог.
CREATE TABLE IF NOT EXISTS releases (
    id             text PRIMARY KEY,
    owner_user_id  text NOT NULL,
    label_id       text NOT NULL,
    label_name     text NOT NULL,
    artist_id      text NOT NULL,
    artist_name    text NOT NULL,
    title          text NOT NULL,
    type           text NOT NULL DEFAULT 'album',
    release_date   date NOT NULL,
    genre          text NOT NULL DEFAULT '',
    cover_key      text,
    status         text NOT NULL DEFAULT 'draft'
                   CHECK (status IN ('draft','moderation','approved','rejected','published')),
    reject_reason  text,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    submitted_at   timestamptz
);
CREATE INDEX IF NOT EXISTS releases_owner ON releases(owner_user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS releases_label ON releases(label_id, created_at DESC);

CREATE TABLE IF NOT EXISTS release_tracks (
    track_id        text PRIMARY KEY,
    release_id      text NOT NULL REFERENCES releases(id) ON DELETE CASCADE,
    title           text NOT NULL,
    position        int  NOT NULL,
    isrc            text NOT NULL,
    explicit        boolean NOT NULL DEFAULT false,
    countries       text[] NOT NULL DEFAULT '{}',
    feat            text[] NOT NULL DEFAULT '{}',
    file_key        text,
    file_size       bigint,
    media_status    text NOT NULL DEFAULT 'none'
                    CHECK (media_status IN ('none','uploaded','ready','failed')),
    media_error     text,
    duration_ms     bigint
);
CREATE INDEX IF NOT EXISTS release_tracks_release ON release_tracks(release_id, position);
