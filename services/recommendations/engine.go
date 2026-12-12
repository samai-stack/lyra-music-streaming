package main

import (
	"sort"

	"lyra/pkg/events"
)

// Engine — пакетный расчёт подборок (этап 7.2: «подборки считаются ночью пакетно
// и лежат в хранилище готовыми, днём их только отдают»).
type Engine struct {
	Tracks map[string]*CatalogTrack      // все опубликованные треки
	Plays  map[string]map[string]int64   // user → track → прослушивания
	co     map[string]map[string]float64 // track → похожий трек → сила связи
	pop    []string                      // треки по популярности
}

type CatalogTrack struct {
	Card        events.TrackCard
	ArtistID    string
	Genre       string
	PublishedAt int64
}

func NewEngine(tracks map[string]*CatalogTrack, plays map[string]map[string]int64) *Engine {
	e := &Engine{Tracks: tracks, Plays: plays, co: map[string]map[string]float64{}}
	e.build()
	return e
}

func (e *Engine) build() {
	total := map[string]int64{}
	for _, tp := range e.Plays {
		heard := make([]string, 0, len(tp))
		for t, n := range tp {
			if _, ok := e.Tracks[t]; !ok {
				continue
			}
			total[t] += n
			heard = append(heard, t)
		}
		// Совместные прослушивания: «кто слушал A, слушал и B».
		if len(heard) > 300 {
			heard = heard[:300]
		}
		for _, a := range heard {
			for _, b := range heard {
				if a == b {
					continue
				}
				if e.co[a] == nil {
					e.co[a] = map[string]float64{}
				}
				e.co[a][b]++
			}
		}
	}
	for id := range e.Tracks {
		e.pop = append(e.pop, id)
	}
	sort.SliceStable(e.pop, func(i, j int) bool {
		if total[e.pop[i]] != total[e.pop[j]] {
			return total[e.pop[i]] > total[e.pop[j]]
		}
		return e.Tracks[e.pop[i]].PublishedAt > e.Tracks[e.pop[j]].PublishedAt
	})
}

func (e *Engine) cards(ids []string, limit int) []events.TrackCard {
	out := []events.TrackCard{}
	for _, id := range ids {
		if t, ok := e.Tracks[id]; ok {
			out = append(out, t.Card)
			if len(out) == limit {
				break
			}
		}
	}
	return out
}

// Popular — самые прослушиваемые треки.
func (e *Engine) Popular(limit int) []events.TrackCard { return e.cards(e.pop, limit) }

// NewReleases — свежие треки по дате публикации.
func (e *Engine) NewReleases(limit int) []events.TrackCard {
	ids := make([]string, 0, len(e.Tracks))
	for id := range e.Tracks {
		ids = append(ids, id)
	}
	sort.SliceStable(ids, func(i, j int) bool {
		a, b := e.Tracks[ids[i]], e.Tracks[ids[j]]
		if a.PublishedAt != b.PublishedAt {
			return a.PublishedAt > b.PublishedAt
		}
		if a.Card.AlbumID != b.Card.AlbumID {
			return a.Card.AlbumID < b.Card.AlbumID
		}
		return a.Card.Position < b.Card.Position
	})
	return e.cards(ids, limit)
}

// Similar — похожие треки: совместные прослушивания, затем тот же исполнитель, затем жанр.
func (e *Engine) Similar(trackID string, limit int) []events.TrackCard {
	base, ok := e.Tracks[trackID]
	if !ok {
		return []events.TrackCard{}
	}
	score := map[string]float64{}
	for other, w := range e.co[trackID] {
		score[other] += 10 * w
	}
	for id, t := range e.Tracks {
		if id == trackID {
			continue
		}
		if t.ArtistID == base.ArtistID {
			score[id] += 3
		}
		if t.Genre != "" && t.Genre == base.Genre {
			score[id] += 1
		}
	}
	return e.cards(rank(score), limit)
}

// MyMix — «Мой микс»: новое от любимых исполнителей, похожее на часто слушаемое
// и популярное, которое человек ещё не слышал.
func (e *Engine) MyMix(userID string, limit int) []events.TrackCard {
	heard := e.Plays[userID]
	if len(heard) == 0 {
		return e.Popular(limit)
	}
	artistW := map[string]float64{}
	genreW := map[string]float64{}
	for t, n := range heard {
		if ct, ok := e.Tracks[t]; ok {
			artistW[ct.ArtistID] += float64(n)
			genreW[ct.Genre] += float64(n)
		}
	}
	score := map[string]float64{}
	for t, n := range heard {
		for other, w := range e.co[t] {
			score[other] += w * float64(n)
		}
	}
	for id, t := range e.Tracks {
		score[id] += 2*artistW[t.ArtistID] + 0.5*genreW[t.Genre]
		if heard[id] > 0 {
			score[id] *= 0.3 // уже слышанное — ниже, но не исключаем: микс должен быть узнаваемым
		}
	}
	for i, id := range e.pop { // немного популярного для разнообразия
		score[id] += float64(len(e.pop)-i) / float64(len(e.pop)+1)
	}
	return e.cards(rank(score), limit)
}

// TopHeard — самый слушаемый пользователем трек (для подборки «Похоже на …»).
func (e *Engine) TopHeard(userID string) string {
	best, bestN := "", int64(0)
	for t, n := range e.Plays[userID] {
		if _, ok := e.Tracks[t]; ok && (n > bestN || (n == bestN && t < best)) {
			best, bestN = t, n
		}
	}
	return best
}

func rank(score map[string]float64) []string {
	ids := make([]string, 0, len(score))
	for id, s := range score {
		if s > 0 {
			ids = append(ids, id)
		}
	}
	sort.SliceStable(ids, func(i, j int) bool {
		if score[ids[i]] != score[ids[j]] {
			return score[ids[i]] > score[ids[j]]
		}
		return ids[i] < ids[j]
	})
	return ids
}
