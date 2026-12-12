// Типы ответов API Lyra (/v1, этап 8).

export type Role = "listener" | "artist" | "label" | "admin";

export interface User {
  id: string;
  email?: string;
  phone?: string;
  display_name: string;
  role: Role;
  country: string;
  artist_id?: string;
  artist_name?: string;
  label_id?: string;
  label_name?: string;
  plan?: "free" | "premium";
  blocked?: boolean;
  blocked_reason?: string;
  created_at?: string;
}

export interface ArtistRef { id: string; name: string; role?: string }

export interface AlbumRef { id: string; title: string; cover_url: string; release_date: string; type?: string }

/** Карточка трека из Catalog. */
export interface Track {
  id: string;
  title: string;
  position: number;
  explicit: boolean;
  duration_ms: number;
  album: AlbumRef;
  artists: ArtistRef[];
  plays?: number;
  available?: boolean;
  countries?: string[];
  published?: boolean;
  media_ready?: boolean;
  isrc?: string;
}

/** Денормализованная карточка из событий (Library, Recommendations, Search). */
export interface TrackCard {
  id: string;
  title: string;
  album_id: string;
  album_title: string;
  artist_ids: string[];
  artists: string[];
  cover_url: string;
  duration_ms: number;
  position?: number;
  explicit?: boolean;
}

/** Общий вид трека для плеера и списков. */
export interface PlayableTrack {
  id: string;
  title: string;
  artists: ArtistRef[];
  albumId: string;
  albumTitle: string;
  cover: string;
  durationMs: number;
  explicit?: boolean;
  available?: boolean;
  plays?: number;
}

export function fromTrack(t: Track): PlayableTrack {
  return {
    id: t.id, title: t.title, artists: t.artists, albumId: t.album.id, albumTitle: t.album.title,
    cover: t.album.cover_url, durationMs: t.duration_ms, explicit: t.explicit, available: t.available, plays: t.plays,
  };
}

export function fromCard(c: TrackCard): PlayableTrack {
  return {
    id: c.id, title: c.title,
    artists: (c.artists ?? []).map((name, i) => ({ id: c.artist_ids?.[i] ?? "", name })),
    albumId: c.album_id, albumTitle: c.album_title, cover: c.cover_url, durationMs: c.duration_ms, explicit: c.explicit,
  };
}

export interface Album {
  id: string;
  title: string;
  type: string;
  release_date: string;
  cover_url: string;
  genre: string;
  status?: string;
  artist: ArtistRef;
  label_id: string;
  label_name: string;
  tracks: Track[];
  duration_ms: number;
}

export interface ArtistPage {
  id: string;
  name: string;
  bio: string;
  image_url: string;
  label_id: string;
  albums: AlbumRef[];
  top_tracks: Track[];
  plays: number;
}

export interface Playlist {
  id: string;
  owner_id: string;
  owner_name: string;
  title: string;
  description: string;
  is_public: boolean;
  share_token?: string;
  cover_url: string;
  created_at: string;
  updated_at: string;
}

export interface PlaylistEntry { entry_id: string; position: number; added_at: string; track: TrackCard }

export interface PlaylistPage { playlist: Playlist; tracks: PlaylistEntry[]; total: number; next_cursor: string }

export interface HomeSection { id: string; title: string; tracks: TrackCard[] }

export interface Plan {
  id: string;
  name: string;
  tier: "free" | "premium";
  price: number;
  currency: string;
  period_days: number;
  features: string[];
  active: boolean;
}

export interface Subscription {
  id: string;
  plan_id: string;
  plan_name: string;
  tier: string;
  status: string;
  started_at: string;
  current_period_end: string;
  cancel_at_period_end: boolean;
  grace_until?: string;
}

export interface Notification {
  id: string;
  type: string;
  title: string;
  body: string;
  album_id?: string;
  artist_id?: string;
  cover_url?: string;
  created_at: string;
  read?: boolean;
}

export interface ReleaseTrack {
  track_id: string;
  title: string;
  position: number;
  isrc: string;
  explicit: boolean;
  countries: string[];
  feat: string[];
  media_status: "none" | "uploaded" | "ready" | "failed";
  media_error?: string;
  duration_ms?: number;
}

export interface Release {
  id: string;
  title: string;
  type: string;
  release_date: string;
  genre: string;
  artist_id: string;
  artist_name: string;
  label_id: string;
  label_name: string;
  cover_url?: string;
  status: "draft" | "moderation" | "approved" | "rejected" | "published";
  reject_reason?: string;
  created_at: string;
  submitted_at?: string;
  tracks: ReleaseTrack[];
}
