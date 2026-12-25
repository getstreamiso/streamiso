package app

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"

	"streamiso/internal/adapters/sqlitestore"

	"streamiso/internal/domain"
)

// seriesDiscs gives each disc's path the same layout: 1 plays all, 2 to 4 are episodes of 22 minutes, 5 an extra.
type seriesDiscs struct{}

func (seriesDiscs) Layout(string) (*domain.DVDLayout, error) {
	t := func(n int, d float64) domain.DVDTitle {
		return domain.DVDTitle{N: n, Set: 1, Duration: d, Chapters: make([]float64, n)}
	}
	return &domain.DVDLayout{Titles: []domain.DVDTitle{t(1, 3*1320), t(2, 1320), t(3, 1300), t(4, 1340), t(5, 300)}}, nil
}

func TestEpisodes(t *testing.T) {
	d1 := &domain.Disc{ID: "d1", FP: "f1", Kind: "dvd", Title: "Friends S02 D1", Path: "/m/1.iso"}
	d2 := &domain.Disc{ID: "d2", FP: "f2", Kind: "dvd", Title: "Friends S02 D2", Path: "/m/2.iso"}
	film := &domain.Disc{ID: "f", FP: "ff", Kind: "dvd", Title: "Heat", Path: "/m/h.iso"}
	season := []any{}
	for n := 1; n <= 8; n++ {
		season = append(season, map[string]any{"n": json.Number(itoa(n)), "name": "Episode " + itoa(n), "overview": "", "runtime": json.Number("22")})
	}
	tv := func() map[string]any {
		return map[string]any{"tmdb_kind": "tv", "tmdb_id": json.Number("1668"), "episodes": season}
	}
	meta := &memMeta{m: map[string]map[string]any{"d1": tv(), "d2": tv(), "f": {"tmdb_kind": "movie", "tmdb_id": json.Number("949")}}}
	cat := NewCatalog(discsScanner{d1, d2, film})
	cat.Get(true)
	lib := &memLib{lib: map[string]any{}}
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ana := &domain.User{Name: "Ana", Admin: true}
	if err := db.CreateUser(ana, "x"); err != nil {
		t.Fatal(err)
	}
	noKey := NewMetadata(func() MetadataConfig { return MetadataConfig{} }, nil, nil, meta, lib, &memCovers{}, cat)
	l := NewLibrary(lib, meta, db.UserDiscs(), &memCovers{}, &memState{}, cat, noKey)
	l.UseDVD(seriesDiscs{})

	numbers := func(d *domain.Disc) (out []int, playAll any) {
		layout, _ := seriesDiscs{}.Layout("")
		e := l.episodes(d, layout, lib.Load())
		for _, x := range e["list"].([]any) {
			m := x.(map[string]any)
			out = append(out, m["title"].(int)*100+m["episode"].(int))
		}
		return out, e["play_all"]
	}
	if got, all := numbers(d1); len(got) != 3 || got[0] != 201 || got[2] != 403 || all != 1 {
		t.Errorf("disc 1: %v, play all %v", got, all)
	}
	// disc 2 goes on after disc 1's three
	if got, _ := numbers(d2); len(got) != 3 || got[0] != 204 || got[2] != 406 {
		t.Errorf("disc 2: %v", got)
	}
	// by hand on disc 1: title 3 is not an episode, title 5 is episode 4; disc 2 then starts at 4 still (3 episodes)
	if err := l.SetEpisodes(d1, map[string]any{"titles": map[string]any{"3": json.Number("0"), "5": json.Number("4")}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := numbers(d1); len(got) != 3 || got[0] != 201 || got[1] != 403 || got[2] != 504 {
		t.Errorf("disc 1 by hand: %v", got)
	}
	if e := l.episodes(d1, nil, lib.Load()); e["by_hand"] != true {
		t.Error("not by hand")
	}
	// the editor's save keeps them
	if _, err := l.SaveEdits(d1, map[string]any{"title": "Friends S02 D1"}, ana.ID); err != nil {
		t.Fatal(err)
	}
	if libRec(lib.Load(), "f1")["episodes"] == nil {
		t.Error("the editor dropped the episodes numbered by hand")
	}
	if err := l.SetEpisodes(d1, map[string]any{"titles": map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	if libRec(lib.Load(), "f1")["episodes"] != nil {
		t.Error("back to automatic kept them")
	}
	for _, bad := range []map[string]any{{}, {"titles": map[string]any{"x": json.Number("1")}}, {"titles": map[string]any{"3": json.Number("1.5")}}} {
		if err := l.SetEpisodes(d1, bad); err == nil {
			t.Errorf("%v saved", bad)
		}
	}
	if e := l.episodes(film, nil, lib.Load()); e != nil {
		t.Errorf("a film's episodes: %v", e)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestTMDBEpisodes(t *testing.T) {
	var season map[string]any
	if err := json.Unmarshal([]byte(`{"episodes": [{"episode_number": 1, "name": "Pilot", "overview": "It starts.", "runtime": 22},
		{"episode_number": 2, "name": "Two", "runtime": null}, {"name": "no number"}]}`), &season); err != nil {
		t.Fatal(err)
	}
	got := tmdbEpisodes(season)
	if len(got) != 2 {
		t.Fatalf("%v", got)
	}
	first := got[0].(map[string]any)
	if first["n"] != float64(1) || first["name"] != "Pilot" || first["overview"] != "It starts." || first["runtime"] != float64(22) {
		t.Errorf("%v", first)
	}
	if second := got[1].(map[string]any); second["overview"] != "" || second["runtime"] != nil {
		t.Errorf("%v", second)
	}
}
