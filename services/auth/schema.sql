-- PostgreSQL users: User & Auth (этап 6.3).
CREATE TABLE IF NOT EXISTS users (
    id            text PRIMARY KEY,
    email         text UNIQUE,
    phone         text UNIQUE,
    password_hash text NOT NULL,
    display_name  text NOT NULL,
    role          text NOT NULL CHECK (role IN ('listener','artist','label','admin')),
    country       char(2) NOT NULL DEFAULT 'KZ',
    artist_id     text,
    artist_name   text,
    label_id      text,
    label_name    text,
    blocked       boolean NOT NULL DEFAULT false,
    blocked_reason text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK (email IS NOT NULL OR phone IS NOT NULL)
);

CREATE TABLE IF NOT EXISTS refresh_tokens (
    token_hash text PRIMARY KEY,
    user_id    text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    revoked    boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS refresh_tokens_user ON refresh_tokens(user_id);
