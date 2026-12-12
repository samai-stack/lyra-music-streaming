package main

import (
	"time"

	"lyra/pkg/events"
)

// Правила антифрода (этап 5.2).
const (
	MinCountedMS      = 30_000 // засчитанное прослушивание короче 30 с подозрительно
	MaxPlaysPerDay    = 100    // больше 100 прослушиваний одного трека от аккаунта за сутки
	MaxUsersPerDevice = 5      // тысячи аккаунтов с одного устройства — локально порог 5
	HotThreshold      = 20     // столько прослушиваний трека за окно — трек «горячий», пишем в шарды
)

// FraudState — внешние счётчики, которые нужны правилам (в проде — Redis).
type FraudState interface {
	// IncrUserTrackDay увеличивает счётчик прослушиваний трека пользователем за день.
	IncrUserTrackDay(userID, trackID string, day time.Time) int64
	// UsersOnDevice добавляет пользователя к устройству и возвращает число аккаунтов.
	UsersOnDevice(deviceID, userID string) int64
	IsBlocked(userID string) bool
}

// Verdict проверяет событие правилами антифрода. Пустая строка — всё в порядке.
func Verdict(e *events.PlayEvent, st FraudState) string {
	if e.Type != "counted" {
		return ""
	}
	if st.IsBlocked(e.UserID) {
		return "blocked_account"
	}
	if e.PlayedMS < MinCountedMS {
		return "too_short"
	}
	if e.DeviceID != "" && st.UsersOnDevice(e.DeviceID, e.UserID) > MaxUsersPerDevice {
		return "shared_device"
	}
	if st.IncrUserTrackDay(e.UserID, e.TrackID, e.TS) > MaxPlaysPerDay {
		return "too_many_plays"
	}
	return ""
}

// Row — строка для ClickHouse.
type Row struct {
	events.PlayEvent
	Fraud       bool
	FraudReason string
}

// Window копит события за окно (5 с) и считает прослушивания по трекам.
// Повторы внутри окна отсекаются по event_id ещё до похода в Redis.
type Window struct {
	Seen   map[string]struct{}
	Rows   []Row
	Counts map[string]int64 // track_id → засчитанные (не фрод) прослушивания
}

func NewWindow() *Window {
	return &Window{Seen: map[string]struct{}{}, Counts: map[string]int64{}}
}

// Add добавляет событие; false — дубль внутри окна.
func (w *Window) Add(e events.PlayEvent, fraudReason string) bool {
	if _, dup := w.Seen[e.EventID]; dup {
		return false
	}
	w.Seen[e.EventID] = struct{}{}
	w.Rows = append(w.Rows, Row{PlayEvent: e, Fraud: fraudReason != "", FraudReason: fraudReason})
	if e.Type == "counted" && fraudReason == "" {
		w.Counts[e.TrackID]++
	}
	return true
}

func (w *Window) Len() int { return len(w.Rows) }

// Increment — одна операция INCRBY в Redis.
type Increment struct {
	Key string
	By  int64
}

// Plan превращает счётчики окна в операции INCRBY: один INCRBY на трек за окно
// вместо тысяч обновлений строки. Горячий трек раскладывается по шардам,
// которые суммируются при чтении.
func (w *Window) Plan(key func(string) string, shardKey func(string, int) string, shards int) []Increment {
	out := make([]Increment, 0, len(w.Counts))
	for track, n := range w.Counts {
		if n < HotThreshold || shards <= 1 {
			out = append(out, Increment{Key: key(track), By: n})
			continue
		}
		per, rest := n/int64(shards), n%int64(shards)
		for i := 0; i < shards; i++ {
			by := per
			if int64(i) < rest {
				by++
			}
			if by > 0 {
				out = append(out, Increment{Key: shardKey(track, i), By: by})
			}
		}
	}
	return out
}
