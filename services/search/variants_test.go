package main

import (
	"slices"
	"testing"
)

func TestWrongLayout(t *testing.T) {
	if got := SwapLayout("rbyj"); got != "кино" {
		t.Fatalf("rbyj → %q, want кино", got)
	}
	if got := SwapLayout("ыфьфе"); got != "samat" {
		t.Fatalf("ыфьфе → %q, want samat", got)
	}
}

func TestTranslit(t *testing.T) {
	cases := map[string]string{"kino": "кино", "tsoy": "цой", "zhara": "жара", "shchuka": "щука"}
	for in, want := range cases {
		if got := ToCyrillic(in); got != want {
			t.Errorf("%s → %q, want %q", in, got, want)
		}
	}
	if got := ToLatin("Кино"); got != "kino" {
		t.Errorf("Кино → %q, want kino", got)
	}
}

func TestVariantsContainCyrillicForKino(t *testing.T) {
	v := Variants("kino")
	if v[0] != "kino" || !slices.Contains(v, "кино") {
		t.Fatalf("variants of kino: %v", v)
	}
	v = Variants("rbyj")
	if !slices.Contains(v, "кино") {
		t.Fatalf("variants of rbyj: %v", v)
	}
}
