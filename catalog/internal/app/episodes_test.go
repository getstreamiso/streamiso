package app

import (
	"encoding/json"
	"path/filepath"
	"reflect"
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
	l := NewLibrary(lib, meta, db.UserDiscs(), &memCovers{}, cat, noKey)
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

// boxSet gives each disc its own number of episodes.
type boxSet map[string]int

func (b boxSet) Layout(path string) (*domain.DVDLayout, error) {
	l := &domain.DVDLayout{}
	for n := 1; n <= b[path]; n++ {
		l.Titles = append(l.Titles, domain.DVDTitle{N: n, Set: 1, Duration: 1320, Chapters: make([]float64, 1),
			Spans: [][2]int64{{int64(n) * 1000, int64(n)*1000 + 999}}})
	}
	return l, nil
}

func TestEpisodesOfTheSeasonBefore(t *testing.T) {
	// season 1 has 17 episodes and season 2 has 8; the last 3 of season 1 come on season 2's first disc
	count := map[string]int{"S01 D1": 7, "S01 D2": 7, "S02 D1": 7, "S02 D2": 4}
	numbers := func(count map[string]int) map[string][]int {
		var discs discsScanner
		meta := &memMeta{m: map[string]map[string]any{}}
		paths := boxSet{}
		for _, name := range []string{"S01 D1", "S01 D2", "S02 D1", "S02 D2"} {
			d := &domain.Disc{ID: name, FP: name, Kind: "dvd", Title: "Scooby " + name, Path: name}
			discs = append(discs, d)
			paths[name] = count[name]
			season := []any{}
			for n := 1; n <= map[byte]int{'1': 17, '2': 8}[name[2]]; n++ {
				season = append(season, map[string]any{"n": json.Number(itoa(n)), "name": "", "overview": "", "runtime": json.Number("22")})
			}
			meta.m[name] = map[string]any{"tmdb_kind": "tv", "tmdb_id": json.Number("926"), "episodes": season}
		}
		cat := NewCatalog(discs)
		cat.Get(true)
		l := &Library{lib: &memLib{lib: map[string]any{}}, meta: meta, catalog: cat}
		l.UseDVD(paths)
		out := map[string][]int{}
		for _, d := range discs {
			for _, x := range l.episodes(d, l.dvdLayout(d), map[string]any{})["list"].([]any) {
				out[d.ID] = append(out[d.ID], x.(map[string]any)["title"].(int)*100+x.(map[string]any)["episode"].(int))
			}
		}
		return out
	}
	got := numbers(count)
	if want := []int{401, 502, 603, 704}; !reflect.DeepEqual(got["S02 D1"], want) {
		t.Errorf("season 2, disc 1: %v, want %v", got["S02 D1"], want)
	}
	if want := []int{105, 206, 307, 408}; !reflect.DeepEqual(got["S02 D2"], want) {
		t.Errorf("season 2, disc 2: %v, want %v", got["S02 D2"], want)
	}
	// the season before lacks another number: no proof, so nothing moves
	count["S01 D2"] = 6
	if got := numbers(count); got["S02 D1"][0] != 101 {
		t.Errorf("season 2, disc 1 with no proof: %v", got["S02 D1"])
	}
}
