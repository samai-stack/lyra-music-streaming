package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"lyra/pkg/httpx"
	"lyra/pkg/plays"
)

type artistRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type albumRef struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	CoverURL    string `json:"cover_url"`
	ReleaseDate string `json:"release_date"`
	Type        string `json:"type,omitempty"`
}

type trackCard struct {
	ID         string      `json:"id"`
	Title      string      `json:"title"`
	Position   int         `json:"position"`
	Explicit   bool        `json:"explicit"`
	DurationMS int64       `json:"duration_ms"`
	Album      albumRef    `json:"album"`
	Artists    []artistRef `json:"artists"`
	Plays      int64       `json:"plays"`
	Available  bool        `json:"available"`
	Countries  []string    `json:"countries,omitempty"`
	Published  bool        `json:"published"`
	MediaReady bool        `json:"media_ready"`
	LabelID    string      `json:"label_id,omitempty"`
	ISRC       string      `json:"isrc,omitempty"`

	removed bool
	status  string
}

const cardSQL = `
SELECT t.id, t.title, t.position, t.explicit, t.countries, t.published, t.removed, t.isrc,
       a.id, a.title, a.cover_url, a.release_date::text, a.type, a.status, a.label_id,
       coalesce(m.duration_ms, 0), coalesce(m.ok, false),
       coalesce(json_agg(json_build_object('id', ar.id, 'name', ar.name, 'role', ta.role) ORDER BY ta.ord)
                FILTER (WHERE ar.id IS NOT NULL), '[]')
FROM tracks t
JOIN albums a ON a.id = t.album_id
LEFT JOIN track_media m ON m.track_id = t.id
LEFT JOIN track_artists ta ON ta.track_id = t.id
LEFT JOIN artists ar ON ar.id = ta.artist_id
`

const cardGroup = ` GROUP BY t.id, a.id, m.track_id `

func scanCards(rows pgx.Rows) ([]*trackCard, error) {
	defer rows.Close()
	var out []*trackCard
	for rows.Next() {
		c := &trackCard{}
		var artists []byte
		if err := rows.Scan(&c.ID, &c.Title, &c.Position, &c.Explicit, &c.Countries, &c.Published, &c.removed, &c.ISRC,
			&c.Album.ID, &c.Album.Title, &c.Album.CoverURL, &c.Album.ReleaseDate, &c.Album.Type, &c.status, &c.LabelID,
			&c.DurationMS, &c.MediaReady, &artists); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(artists, &c.Artists)
		out = append(out, c)
	}
	return out, rows.Err()
}

// visible: слушатель видит только опубликованные треки; админ и владелец релиза — всё.
func visible(c *trackCard, who httpx.Identity) bool {
	if who.Role == "admin" || (who.LabelID != "" && who.LabelID == c.LabelID) {
		return true
	}
	return c.Published && !c.removed
}

// finish проставляет счётчики, доступность в стране слушателя и скрывает служебные поля.
func (a *app) finish(ctx context.Context, cards []*trackCard, who httpx.Identity) []*trackCard {
	out := cards[:0]
	for _, c := range cards {
		if visible(c, who) {
			out = append(out, c)
		}
	}
	idsList := make([]string, len(out))
	for i, c := range out {
		idsList[i] = c.ID
	}
	counts := plays.Get(ctx, a.rds, idsList)
	for _, c := range out {
		c.Plays = counts[c.ID]
		c.Available = available(c.Countries, who.Country) && c.Published && !c.removed
		if who.Role != "admin" && who.LabelID != c.LabelID {
			c.Countries = nil
			c.ISRC = ""
			c.LabelID = ""
		}
	}
	return out
}

func available(countries []string, country string) bool {
	if len(countries) == 0 {
		return true // пустой список = весь мир
	}
	return country == "" || slices.Contains(countries, country)
}

func (a *app) cardsByIDs(ctx context.Context, idsList []string) ([]*trackCard, error) {
	rows, err := a.db.Query(ctx, cardSQL+` WHERE t.id = ANY($1) `+cardGroup, idsList)
	if err != nil {
		return nil, err
	}
	cards, err := scanCards(rows)
	if err != nil {
		return nil, err
	}
	// сохраняем порядок запроса
	pos := map[string]int{}
	for i, id := range idsList {
		pos[id] = i
	}
	sort.SliceStable(cards, func(i, j int) bool { return pos[cards[i].ID] < pos[cards[j].ID] })
	return cards, nil
}

// GET /v1/tracks/{id} — карточка трека со счётчиком прослушиваний.
func (a *app) getTrack(w http.ResponseWriter, r *http.Request) error {
	cards, err := a.cardsByIDs(r.Context(), []string{chi.URLParam(r, "id")})
	if err != nil {
		return err
	}
	cards = a.finish(r.Context(), cards, httpx.Who(r))
	if len(cards) == 0 {
		return httpx.ErrNotFound
	}
	httpx.JSON(w, 200, cards[0])
	return nil
}

// GET /v1/tracks?ids=a,b,c — карточки пачкой (плейлисты, коллекция, история).
func (a *app) getTracks(w http.ResponseWriter, r *http.Request) error {
	raw := strings.Split(r.URL.Query().Get("ids"), ",")
	idsList := make([]string, 0, len(raw))
	for _, s := range raw {
		if s = strings.TrimSpace(s); s != "" {
			idsList = append(idsList, s)
		}
	}
	if len(idsList) > 200 {
		return httpx.BadRequest("Не больше 200 треков за запрос")
	}
	cards, err := a.cardsByIDs(r.Context(), idsList)
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"items": a.finish(r.Context(), cards, httpx.Who(r))})
	return nil
}

type album struct {
	ID          string       `json:"id"`
	Title       string       `json:"title"`
	Type        string       `json:"type"`
	ReleaseDate string       `json:"release_date"`
	CoverURL    string       `json:"cover_url"`
	Genre       string       `json:"genre"`
	Status      string       `json:"status,omitempty"`
	Artist      artistRef    `json:"artist"`
	LabelID     string       `json:"label_id"`
	LabelName   string       `json:"label_name"`
	Tracks      []*trackCard `json:"tracks"`
	DurationMS  int64        `json:"duration_ms"`
}

func (a *app) loadAlbum(ctx context.Context, id string) (*album, error) {
	al := &album{}
	err := a.db.QueryRow(ctx, `SELECT al.id, al.title, al.type, al.release_date::text, al.cover_url, al.genre, al.status,
		ar.id, ar.name, l.id, l.name
		FROM albums al JOIN artists ar ON ar.id = al.artist_id JOIN labels l ON l.id = al.label_id WHERE al.id = $1`, id).
		Scan(&al.ID, &al.Title, &al.Type, &al.ReleaseDate, &al.CoverURL, &al.Genre, &al.Status, &al.Artist.ID, &al.Artist.Name, &al.LabelID, &al.LabelName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	al.Artist.Role = "main"
	rows, err := a.db.Query(ctx, cardSQL+` WHERE t.album_id = $1 `+cardGroup+` ORDER BY t.position`, id)
	if err != nil {
		return nil, err
	}
	al.Tracks, err = scanCards(rows)
	return al, err
}

func (a *app) getAlbum(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	al, err := a.loadAlbum(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	if al.Status != "published" && who.Role != "admin" && who.LabelID != al.LabelID {
		return httpx.ErrNotFound
	}
	al.Tracks = a.finish(r.Context(), al.Tracks, who)
	for _, t := range al.Tracks {
		al.DurationMS += t.DurationMS
	}
	if who.Role != "admin" && who.LabelID != al.LabelID {
		al.Status = ""
	}
	httpx.JSON(w, 200, al)
	return nil
}

type artistPage struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Bio       string       `json:"bio"`
	ImageURL  string       `json:"image_url"`
	LabelID   string       `json:"label_id"`
	Albums    []albumRef   `json:"albums"`
	TopTracks []*trackCard `json:"top_tracks"`
	Plays     int64        `json:"plays"`
}

// GET /v1/artists/{id} — исполнитель, дискография и популярные треки.
func (a *app) getArtist(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	p := &artistPage{Albums: []albumRef{}, TopTracks: []*trackCard{}}
	var label *string
	err := a.db.QueryRow(ctx, `SELECT id, name, bio, image_url, label_id FROM artists WHERE id = $1`, id).
		Scan(&p.ID, &p.Name, &p.Bio, &p.ImageURL, &label)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	if label != nil {
		p.LabelID = *label
	}
	// Дискография — индекс albums(artist_id, release_date)
	rows, err := a.db.Query(ctx, `SELECT id, title, cover_url, release_date::text, type FROM albums
		WHERE artist_id = $1 AND status = 'published' ORDER BY release_date DESC`, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var al albumRef
		if err := rows.Scan(&al.ID, &al.Title, &al.CoverURL, &al.ReleaseDate, &al.Type); err != nil {
			rows.Close()
			return err
		}
		p.Albums = append(p.Albums, al)
	}
	rows.Close()

	trows, err := a.db.Query(ctx, cardSQL+` WHERE t.id IN (SELECT track_id FROM track_artists WHERE artist_id = $1) AND t.published AND NOT t.removed `+cardGroup, id)
	if err != nil {
		return err
	}
	cards, err := scanCards(trows)
	if err != nil {
		return err
	}
	cards = a.finish(ctx, cards, httpx.Who(r))
	sort.SliceStable(cards, func(i, j int) bool { return cards[i].Plays > cards[j].Plays })
	for _, c := range cards {
		p.Plays += c.Plays
	}
	if len(cards) > 10 {
		cards = cards[:10]
	}
	p.TopTracks = cards
	httpx.JSON(w, 200, p)
	return nil
}

func (a *app) listArtists(w http.ResponseWriter, r *http.Request) error {
	limit := httpx.Limit(r, 50, 200)
	cursor := r.URL.Query().Get("cursor")
	rows, err := a.db.Query(r.Context(), `SELECT ar.id, ar.name, ar.image_url FROM artists ar
		WHERE EXISTS (SELECT 1 FROM albums al WHERE al.artist_id = ar.id AND al.status = 'published')
		  AND ar.id > $1 ORDER BY ar.id LIMIT $2`, cursor, limit+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	type item struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		ImageURL string `json:"image_url"`
	}
	items := []item{}
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.ID, &it.Name, &it.ImageURL); err != nil {
			return err
		}
		items = append(items, it)
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = items[limit-1].ID
	}
	httpx.JSON(w, 200, map[string]any{"items": items, "next_cursor": next})
	return nil
}

func (a *app) patchArtist(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	id := chi.URLParam(r, "id")
	if who.Role != "admin" && who.ArtistID != id {
		return httpx.ErrForbidden
	}
	var in struct {
		Bio      *string `json:"bio"`
		ImageURL *string `json:"image_url"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	_, err := a.db.Exec(r.Context(), `UPDATE artists SET bio = coalesce($2, bio), image_url = coalesce($3, image_url) WHERE id = $1`, id, in.Bio, in.ImageURL)
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func (a *app) genres(w http.ResponseWriter, r *http.Request) error {
	rows, err := a.db.Query(r.Context(), `SELECT genre, count(*) FROM albums WHERE status='published' AND genre <> '' GROUP BY genre ORDER BY 2 DESC`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type g struct {
		Name   string `json:"name"`
		Albums int    `json:"albums"`
	}
	out := []g{}
	for rows.Next() {
		var x g
		if err := rows.Scan(&x.Name, &x.Albums); err != nil {
			return err
		}
		out = append(out, x)
	}
	httpx.JSON(w, 200, map[string]any{"items": out})
	return nil
}

// /internal/tracks?ids= — для Stats и других сервисов: полные карточки без фильтров видимости.
func (a *app) internalTracks(w http.ResponseWriter, r *http.Request) error {
	idsList := strings.Split(r.URL.Query().Get("ids"), ",")
	cards, err := a.cardsByIDs(r.Context(), idsList)
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"items": cards})
	return nil
}

// /internal/labels/{id}/albums — альбомы лейбла (для отчётов по роялти).
func (a *app) internalLabelAlbums(w http.ResponseWriter, r *http.Request) error {
	rows, err := a.db.Query(r.Context(), `SELECT l.name, al.id, al.title FROM labels l LEFT JOIN albums al ON al.label_id = l.id WHERE l.id = $1`, chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	defer rows.Close()
	var name string
	type al struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	albums := []al{}
	for rows.Next() {
		var id, title *string
		if err := rows.Scan(&name, &id, &title); err != nil {
			return err
		}
		if id != nil {
			albums = append(albums, al{*id, *title})
		}
	}
	if name == "" {
		return httpx.ErrNotFound
	}
	httpx.JSON(w, 200, map[string]any{"label_id": chi.URLParam(r, "id"), "name": name, "albums": albums, "ts": time.Now()})
	return nil
}
