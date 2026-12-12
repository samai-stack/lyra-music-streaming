package main

import "testing"

func TestParseLyricsSynced(t *testing.T) {
	lines, synced := parseLyrics("[ti:demo]\n[00:12.50]вторая\n[00:01.2]первая\n[01:02.345][00:20]припев")
	if !synced || len(lines) != 4 {
		t.Fatalf("synced=%v lines=%v", synced, lines)
	}
	want := []int64{1200, 12500, 20000, 62345}
	for i, w := range want {
		if lines[i].TimeMs != w {
			t.Fatalf("line %d: %d != %d (%v)", i, lines[i].TimeMs, w, lines)
		}
	}
	if lines[0].Text != "первая" || lines[2].Text != "припев" {
		t.Fatalf("bad text %v", lines)
	}
}

func TestParseLyricsPlain(t *testing.T) {
	lines, synced := parseLyrics("\nстрока один\n\nстрока два\n")
	if synced || len(lines) != 3 || lines[0].TimeMs != -1 || lines[2].Text != "строка два" {
		t.Fatalf("synced=%v lines=%v", synced, lines)
	}
}
