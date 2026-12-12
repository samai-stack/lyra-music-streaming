// Package events — схемы событий между сервисами. Новые поля добавляются
// как необязательные, чтобы не ломать сервисы, которые их ещё не знают (этап 8.5).
package events

import "time"

// PlayEvent — событие прослушивания. Клиент присылает event_id/type/track/session/ts/played_ms,
// Playback обогащает его пользователем, страной, тарифом и правообладателями из сессии.
type PlayEvent struct {
	EventID   string    `json:"event_id"`
	Type      string    `json:"type"` // start | counted
	TrackID   string    `json:"track_id"`
	SessionID string    `json:"session_id"`
	TS        time.Time `json:"ts"`
	PlayedMS  int64     `json:"played_ms"`
	UserID    string    `json:"user_id"`
	DeviceID  string    `json:"device_id"`
	Country   string    `json:"country"`
	Plan      string    `json:"plan"`
	ArtistIDs []string  `json:"artist_ids"`
	LabelID   string    `json:"label_id"`
	Received  time.Time `json:"received_at"`
}

// TrackCard — денормализованная карточка трека для поиска, рекомендаций и библиотеки.
type TrackCard struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	AlbumID    string   `json:"album_id"`
	AlbumTitle string   `json:"album_title"`
	ArtistIDs  []string `json:"artist_ids"`
	Artists    []string `json:"artists"`
	CoverURL   string   `json:"cover_url"`
	DurationMS int64    `json:"duration_ms"`
	Position   int      `json:"position"`
	Explicit   bool     `json:"explicit"`
	Genre      string   `json:"genre,omitempty"`
}

// ReleasePublished — релиз вышел (флаг в каталоге переключён).
type ReleasePublished struct {
	AlbumID     string      `json:"album_id"`
	Title       string      `json:"title"`
	Type        string      `json:"type"`
	ArtistID    string      `json:"artist_id"`
	ArtistName  string      `json:"artist_name"`
	LabelID     string      `json:"label_id"`
	CoverURL    string      `json:"cover_url"`
	ReleaseDate string      `json:"release_date"`
	Genre       string      `json:"genre"`
	Tracks      []TrackCard `json:"tracks"`
	PublishedAt time.Time   `json:"published_at"`
}

type TrackRemoved struct {
	TrackID string `json:"track_id"`
	Reason  string `json:"reason"`
}

// ReleaseSubmitted — Upload передаёт релиз в Catalog на модерацию.
type ReleaseSubmitted struct {
	ReleaseID   string           `json:"release_id"`
	OwnerUserID string           `json:"owner_user_id"`
	LabelID     string           `json:"label_id"`
	LabelName   string           `json:"label_name"`
	ArtistID    string           `json:"artist_id"`
	ArtistName  string           `json:"artist_name"`
	Title       string           `json:"title"`
	Type        string           `json:"type"`
	ReleaseDate string           `json:"release_date"`
	CoverKey    string           `json:"cover_key"`
	Genre       string           `json:"genre"`
	Tracks      []SubmittedTrack `json:"tracks"`
}

type SubmittedTrack struct {
	TrackID   string   `json:"track_id"`
	Title     string   `json:"title"`
	Position  int      `json:"position"`
	ISRC      string   `json:"isrc"`
	Explicit  bool     `json:"explicit"`
	Countries []string `json:"countries"`
	Feat      []string `json:"feat"`
}

type ReleaseModerated struct {
	ReleaseID string `json:"release_id"`
	Decision  string `json:"decision"` // approved | rejected
	Reason    string `json:"reason"`
}

// UploadReceived — исходник трека лёг в S3.
type UploadReceived struct {
	ReleaseID string `json:"release_id"`
	TrackID   string `json:"track_id"`
	Bucket    string `json:"bucket"`
	Key       string `json:"key"`
	Size      int64  `json:"size"`
}

// TranscodeCompleted — воркер подготовил HLS во всех качествах.
type TranscodeCompleted struct {
	ReleaseID  string `json:"release_id"`
	TrackID    string `json:"track_id"`
	OK         bool   `json:"ok"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	HLSPrefix  string `json:"hls_prefix"`
	Qualities  []int  `json:"qualities"`
}
