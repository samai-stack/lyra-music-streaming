package main

import (
	"fmt"
	"testing"
	"time"

	"lyra/pkg/events"
	"lyra/pkg/plays"
)

type memState struct {
	day     map[string]int64
	devices map[string]map[string]bool
	blocked map[string]bool
}

func newMem() *memState {
	return &memState{day: map[string]int64{}, devices: map[string]map[string]bool{}, blocked: map[string]bool{}}
}

func (m *memState) IncrUserTrackDay(u, t string, d time.Time) int64 {
	k := u + t + d.Format("2006-01-02")
	m.day[k]++
	return m.day[k]
}
func (m *memState) UsersOnDevice(dev, u string) int64 {
	if m.devices[dev] == nil {
		m.devices[dev] = map[string]bool{}
	}
	m.devices[dev][u] = true
	return int64(len(m.devices[dev]))
}
func (m *memState) IsBlocked(u string) bool { return m.blocked[u] }

func ev(id, user, track string, played int64) events.PlayEvent {
	return events.PlayEvent{EventID: id, Type: "counted", UserID: user, TrackID: track, DeviceID: "dev_" + user,
		PlayedMS: played, TS: time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)}
}

func TestDedupWithinWindow(t *testing.T) {
	w := NewWindow()
	e := ev("6f1c-02", "u1", "trk_1", 30000)
	if !w.Add(e, "") {
		t.Fatal("first event must be accepted")
	}
	if w.Add(e, "") {
		t.Fatal("repeated event_id must be dropped")
	}
	if w.Counts["trk_1"] != 1 {
		t.Fatalf("want 1 play, got %d", w.Counts["trk_1"])
	}
}

func TestStartEventsAreStoredButNotCounted(t *testing.T) {
	w := NewWindow()
	e := ev("a", "u1", "trk_1", 0)
	e.Type = "start"
	w.Add(e, Verdict(&e, newMem()))
	if w.Len() != 1 || w.Counts["trk_1"] != 0 {
		t.Fatalf("start must be stored (len=%d) but not counted (%d)", w.Len(), w.Counts["trk_1"])
	}
}

func TestFraudTooShort(t *testing.T) {
	e := ev("a", "u1", "trk_1", 5000)
	if got := Verdict(&e, newMem()); got != "too_short" {
		t.Fatalf("want too_short, got %q", got)
	}
}

func TestFraudTooManyPlaysPerDay(t *testing.T) {
	st := newMem()
	var last string
	for i := 0; i <= MaxPlaysPerDay; i++ {
		e := ev(fmt.Sprint(i), "bot", "trk_1", 31000)
		last = Verdict(&e, st)
		if i < MaxPlaysPerDay && last != "" {
			t.Fatalf("play %d must be clean, got %q", i+1, last)
		}
	}
	if last != "too_many_plays" {
		t.Fatalf("101st play must be fraud, got %q", last)
	}
}

func TestFraudSharedDevice(t *testing.T) {
	st := newMem()
	var last string
	for i := 0; i <= MaxUsersPerDevice; i++ {
		e := ev(fmt.Sprint(i), fmt.Sprint("user", i), "trk_1", 31000)
		e.DeviceID = "farm_phone"
		last = Verdict(&e, st)
	}
	if last != "shared_device" {
		t.Fatalf("want shared_device, got %q", last)
	}
}

func TestFraudExcludedFromCounts(t *testing.T) {
	w := NewWindow()
	e := ev("a", "u1", "trk_1", 1000)
	w.Add(e, Verdict(&e, newMem()))
	if w.Counts["trk_1"] != 0 || !w.Rows[0].Fraud {
		t.Fatal("fraud event must be stored with flag and not counted")
	}
}

func TestPlanSingleKeyForNormalTrack(t *testing.T) {
	w := NewWindow()
	for i := 0; i < 3; i++ {
		e := ev(fmt.Sprint(i), fmt.Sprint("u", i), "trk_1", 31000)
		w.Add(e, "")
	}
	ops := w.Plan(plays.Key, plays.ShardKey, plays.Shards)
	if len(ops) != 1 || ops[0].Key != "plays:trk_1" || ops[0].By != 3 {
		t.Fatalf("want one INCRBY 3, got %+v", ops)
	}
}

func TestPlanShardsHotTrack(t *testing.T) {
	w := NewWindow()
	const n = 3300 // ≈ прослушиваний в секунду одного трека в премьеру
	for i := 0; i < n; i++ {
		e := ev(fmt.Sprint(i), fmt.Sprint("u", i), "trk_hot", 31000)
		w.Add(e, "")
	}
	ops := w.Plan(plays.Key, plays.ShardKey, plays.Shards)
	if len(ops) != plays.Shards {
		t.Fatalf("want %d shard ops, got %d", plays.Shards, len(ops))
	}
	var sum int64
	for _, op := range ops {
		sum += op.By
	}
	if sum != n {
		t.Fatalf("shards must sum to %d, got %d", n, sum)
	}
}
