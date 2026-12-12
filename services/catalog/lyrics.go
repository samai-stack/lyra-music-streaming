// Тексты песен. Их добавляет правообладатель (исполнитель или лейбл трека) либо
// администратор. Поддерживается синхронизированный формат LRC ([мм:сс.xx] строка):
// тогда клиент подсвечивает текущую строку. Обычный текст хранится без меток времени.
package main

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"lyra/pkg/httpx"
)

type lyricLine struct {
	TimeMs int64  `json:"t_ms"` // -1, если текст без синхронизации
	Text   string `json:"text"`
}

var lrcTag = regexp.MustCompile(`^\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)

// parseLyrics разбирает LRC. Если меток времени нет, возвращает строки с t_ms = -1.
func parseLyrics(src string) (lines []lyricLine, synced bool) {
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		s := strings.TrimSpace(raw)
		var stamps []int64
		for {
			m := lrcTag.FindStringSubmatch(s)
			if m == nil {
				break
			}
			min, _ := strconv.ParseInt(m[1], 10, 64)
			sec, _ := strconv.ParseInt(m[2], 10, 64)
			frac := int64(0)
			if m[3] != "" {
				f, _ := strconv.ParseInt(m[3], 10, 64)
				switch len(m[3]) {
				case 1:
					frac = f * 100
				case 2:
					frac = f * 10
				default:
					frac = f
				}
			}
			stamps = append(stamps, min*60000+sec*1000+frac)
			s = strings.TrimSpace(s[len(m[0]):])
		}
		// служебные теги LRC вида [ar:...], [ti:...] пропускаем
		if len(stamps) == 0 && strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") && strings.Contains(s, ":") {
			continue
		}
		if len(stamps) == 0 {
			lines = append(lines, lyricLine{TimeMs: -1, Text: s})
			continue
		}
		synced = true
		for _, t := range stamps {
			lines = append(lines, lyricLine{TimeMs: t, Text: s})
		}
	}
	if synced {
		// строки без меток в синхронизированном тексте не показываем, остальные по времени
		out := lines[:0]
		for _, l := range lines {
			if l.TimeMs >= 0 {
				out = append(out, l)
			}
		}
		lines = out
		for i := 1; i < len(lines); i++ {
			for j := i; j > 0 && lines[j].TimeMs < lines[j-1].TimeMs; j-- {
				lines[j], lines[j-1] = lines[j-1], lines[j]
			}
		}
	} else {
		// убираем пустые строки по краям
		for len(lines) > 0 && lines[0].Text == "" {
			lines = lines[1:]
		}
		for len(lines) > 0 && lines[len(lines)-1].Text == "" {
			lines = lines[:len(lines)-1]
		}
	}
	return lines, synced
}

// GET /v1/tracks/{id}/lyrics
func (a *app) getLyrics(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	var src string
	err := a.db.QueryRow(r.Context(), `SELECT l.lrc FROM track_lyrics l JOIN tracks t ON t.id = l.track_id
		WHERE l.track_id = $1 AND t.published AND NOT t.removed`, id).Scan(&src)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.E(404, "LYRICS_NOT_FOUND", "Текст для этого трека пока не добавлен")
	}
	if err != nil {
		return err
	}
	lines, synced := parseLyrics(src)
	httpx.JSON(w, 200, map[string]any{"track_id": id, "synced": synced, "lines": lines})
	return nil
}

// PUT /v1/tracks/{id}/lyrics — {"text": "..."}; пустой текст удаляет.
func (a *app) putLyrics(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	id := chi.URLParam(r, "id")
	if who.Role != "admin" {
		var ok bool
		err := a.db.QueryRow(r.Context(), `SELECT EXISTS (
			SELECT 1 FROM tracks t JOIN albums al ON al.id = t.album_id
			WHERE t.id = $1 AND (al.label_id = $2 OR al.artist_id = $3
				OR EXISTS (SELECT 1 FROM track_artists ta WHERE ta.track_id = t.id AND ta.artist_id = $3)))`,
			id, who.LabelID, who.ArtistID).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.ErrForbidden
		}
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if len(in.Text) > 20000 {
		return httpx.BadRequest("Текст слишком длинный (до 20 000 символов)")
	}
	if strings.TrimSpace(in.Text) == "" {
		if _, err := a.db.Exec(r.Context(), `DELETE FROM track_lyrics WHERE track_id = $1`, id); err != nil {
			return err
		}
		w.WriteHeader(204)
		return nil
	}
	tag, err := a.db.Exec(r.Context(), `INSERT INTO track_lyrics (track_id, lrc, updated_by) SELECT id, $2, $3 FROM tracks WHERE id = $1
		ON CONFLICT (track_id) DO UPDATE SET lrc = EXCLUDED.lrc, updated_by = EXCLUDED.updated_by, updated_at = now()`, id, in.Text, who.UserID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.ErrNotFound
	}
	lines, synced := parseLyrics(in.Text)
	httpx.JSON(w, 200, map[string]any{"track_id": id, "synced": synced, "lines": lines})
	return nil
}
