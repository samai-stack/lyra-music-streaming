package main

import "testing"

func TestBetween(t *testing.T) {
	cases := []struct {
		name             string
		prev             float64
		hasPrev          bool
		next             float64
		hasNext          bool
		want             float64
	}{
		{"empty playlist", 0, false, 0, false, 1},
		{"append", 4, true, 0, false, 5},
		{"prepend", 0, false, 1, true, 0},
		{"between 3 and 4", 3, true, 4, true, 3.5},
	}
	for _, c := range cases {
		if got := Between(c.prev, c.hasPrev, c.next, c.hasNext); got != c.want {
			t.Errorf("%s: want %v, got %v", c.name, c.want, got)
		}
	}
}

func TestRepeatedInsertsKeepOrder(t *testing.T) {
	prev, next := 3.0, 4.0
	for i := 0; i < 30; i++ {
		mid := Between(prev, true, next, true)
		if !(prev < mid && mid < next) {
			t.Fatalf("insert %d: %v not between %v and %v", i, mid, prev, next)
		}
		next = mid
	}
	if NeedsRebalance(3, 4) {
		t.Fatal("wide gap must not need rebalance")
	}
	if !NeedsRebalance(3, 3+1e-12) {
		t.Fatal("tiny gap must need rebalance")
	}
}
