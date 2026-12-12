-- ScyllaDB (совместима с Cassandra). Доступ всегда по ключу пользователя или плейлиста (этап 6.3).
-- Локально replication_factor = 1; в продакшене по документу — 3.

CREATE KEYSPACE IF NOT EXISTS lyra_library
  WITH replication = {'class': 'SimpleStrategy', 'replication_factor': 1};

-- Плейлист
CREATE TABLE IF NOT EXISTS lyra_library.playlists (
  playlist_id text PRIMARY KEY,
  owner_id    text,
  owner_name  text,
  title       text,
  description text,
  is_public   boolean,
  share_token text,
  cover_url   text,
  created_at  timestamp,
  updated_at  timestamp
);

CREATE TABLE IF NOT EXISTS lyra_library.playlists_by_user (
  user_id     text,
  playlist_id text,
  title       text,
  PRIMARY KEY (user_id, playlist_id)
);

CREATE TABLE IF NOT EXISTS lyra_library.playlist_by_share (
  share_token text PRIMARY KEY,
  playlist_id text
);

-- PlaylistTrack: позиция — дробное число, чтобы вставка между 3 и 4 не перенумеровывала строки.
-- Один трек может стоять дважды, поэтому строка адресуется entry_id.
CREATE TABLE IF NOT EXISTS lyra_library.playlist_tracks (
  playlist_id text,
  position    double,
  entry_id    text,
  track_id    text,
  added_at    timestamp,
  PRIMARY KEY (playlist_id, position, entry_id)
);

CREATE TABLE IF NOT EXISTS lyra_library.playlist_entries (
  playlist_id text,
  entry_id    text,
  position    double,
  PRIMARY KEY (playlist_id, entry_id)
);

-- Like: составной ключ (user_id, track_id) — дважды лайкнуть нельзя.
CREATE TABLE IF NOT EXISTS lyra_library.likes (
  user_id  text,
  track_id text,
  liked_at timestamp,
  PRIMARY KEY (user_id, track_id)
);

CREATE TABLE IF NOT EXISTS lyra_library.likes_by_time (
  user_id  text,
  liked_at timestamp,
  track_id text,
  PRIMARY KEY (user_id, liked_at, track_id)
) WITH CLUSTERING ORDER BY (liked_at DESC, track_id ASC);

-- Follow: две таблицы под два запроса — «на кого подписан я» и «кто подписан на артиста».
CREATE TABLE IF NOT EXISTS lyra_library.follows_by_user (
  user_id     text,
  artist_id   text,
  artist_name text,
  followed_at timestamp,
  PRIMARY KEY (user_id, artist_id)
);

CREATE TABLE IF NOT EXISTS lyra_library.followers_by_artist (
  artist_id text,
  user_id   text,
  PRIMARY KEY (artist_id, user_id)
);

-- Денормализованные карточки треков (строятся по событию release.published).
CREATE TABLE IF NOT EXISTS lyra_library.track_cards (
  track_id text PRIMARY KEY,
  card     text,
  removed  boolean
);


CREATE KEYSPACE IF NOT EXISTS lyra_recs
  WITH replication = {'class': 'SimpleStrategy', 'replication_factor': 1};

-- Готовые подборки главной: считаются пакетно, днём только отдаются.
CREATE TABLE IF NOT EXISTS lyra_recs.home_by_user (
  user_id      text PRIMARY KEY,
  payload      text,
  generated_at timestamp
);

CREATE TABLE IF NOT EXISTS lyra_recs.similar_by_track (
  track_id     text PRIMARY KEY,
  payload      text,
  generated_at timestamp
);

-- История прослушиваний для расчёта (наполняется из play.events).
CREATE TABLE IF NOT EXISTS lyra_recs.user_plays (
  user_id  text,
  track_id text,
  plays    counter,
  PRIMARY KEY (user_id, track_id)
);

CREATE TABLE IF NOT EXISTS lyra_recs.track_catalog (
  track_id     text PRIMARY KEY,
  card         text,
  artist_id    text,
  genre        text,
  published_at timestamp,
  removed      boolean
);

CREATE TABLE IF NOT EXISTS lyra_recs.active_users (
  bucket  int,
  user_id text,
  PRIMARY KEY (bucket, user_id)
);

-- Обратные индексы для события track.removed: где стоит снятый трек.
CREATE TABLE IF NOT EXISTS lyra_library.playlists_by_track (
  track_id    text,
  playlist_id text,
  entry_id    text,
  PRIMARY KEY (track_id, playlist_id, entry_id)
);

CREATE TABLE IF NOT EXISTS lyra_library.likes_by_track (
  track_id text,
  user_id  text,
  PRIMARY KEY (track_id, user_id)
);
