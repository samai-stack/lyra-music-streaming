package main

import (
	"testing"

	"lyra/pkg/events"
)

func tr(id, artist, genre string, at int64) *CatalogTrack {
	return &CatalogTrack{Card: events.TrackCard{ID: id, Title: id}, ArtistID: artist, Genre: genre, PublishedAt: at}
}

func TestMyMixPrefersFavouriteArtist(t *testing.T) {
	tracks := map[string]*CatalogTrack{
		"a1": tr("a1", "A", "rock", 1), "a2": tr("a2", "A", "rock", 2),
		"b1": tr("b1", "B", "pop", 3), "b2": tr("b2", "B", "pop", 4),
	}
	plays := map[string]map[string]int64{"u": {"a1": 10}}
	mix := NewEngine(tracks, plays).MyMix("u", 4)
	if len(mix) == 0 || mix[0].ID != "a2" {
		t.Fatalf("new track of favourite artist must lead the mix, got %+v", mix)
	}
}

func TestSimilarUsesCoListening(t *testing.T) {
	tracks := map[string]*CatalogTrack{"x": tr("x", "X", "", 1), "y": tr("y", "Y", "", 1), "z": tr("z", "Z", "", 1)}
	plays := map[string]map[string]int64{"u1": {"x": 1, "y": 1}, "u2": {"x": 1, "y": 1}, "u3": {"z": 1}}
	sim := NewEngine(tracks, plays).Similar("x", 2)
	if len(sim) == 0 || sim[0].ID != "y" {
		t.Fatalf("y is co-listened with x, got %+v", sim)
	}
}

func TestColdStartGetsPopular(t *testing.T) {
	tracks := map[string]*CatalogTrack{"p": tr("p", "P", "", 1), "q": tr("q", "Q", "", 2)}
	plays := map[string]map[string]int64{"other": {"p": 50}}
	mix := NewEngine(tracks, plays).MyMix("newbie", 2)
	if len(mix) == 0 || mix[0].ID != "p" {
		t.Fatalf("new user must get popular tracks, got %+v", mix)
	}
}
