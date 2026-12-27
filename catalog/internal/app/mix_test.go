package app

import (
	"math/rand"
	"path/filepath"
	"testing"

	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/domain"
)

func mixLibrary(t *testing.T) (*Library, *domain.User) {
	cd := func(id, artist string, genres []string, tracks ...string) *domain.Disc {
		d := &domain.Disc{ID: id, FP: "fp-" + id, Kind: "cd", Title: id, Artist: artist, GenresAuto: genres}
		for i, a := range tracks {
			d.Tracks = append(d.Tracks, domain.Span{N: i + 1, Title: "t", Artist: a})
		}
		return d
	}
	discs := []*domain.Disc{
		cd("q1", "Queen", []string{"Rock"}, "", "", ""),
		cd("q2", "QUEEN", []string{"Rock"}, "", ""),
		cd("comp", "Various", []string{"Pop"}, "Queen", "Abba", "Abba"),
		cd("rock", "Other Band", []string{"Rock"}, "", "", "", ""),
		cd("jazz", "Jazzman", []string{"Jazz"}, "", ""),
		{ID: "dvd", FP: "fp-dvd", Kind: "dvd", Title: "Film"},
	}
	meta := &memMeta{m: map[string]map[string]any{"q1": {"year": "1975"}, "q2": {"year": "1991"}, "rock": {"year": "1993"},
		"comp": {"year": "1999"}, "jazz": {"year": "1959"}}}
	cat := NewCatalog(discsScanner(discs))
	cat.Get(true)
	lib := &memLib{lib: map[string]any{}}
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	noKey := NewMetadata(func() MetadataConfig { return MetadataConfig{} }, nil, nil, meta, lib, &memCovers{}, cat)
	return NewLibrary(lib, meta, db.UserDiscs(), &memCovers{}, cat, noKey), &domain.User{ID: 1, Admin: true, AllLibraries: true, Lang: "pt-BR"}
}

func discsOf(q *Queue) map[string]int {
	out := map[string]int{}
	for _, it := range q.Items {
		out[it.Disc]++
	}
	return out
}

func TestMixes(t *testing.T) {
	l, u := mixLibrary(t)
	rnd := rand.New(rand.NewSource(1))
	q, err := l.Mix(u, "artist", "queen", false, nil, rnd)
	if err != nil {
		t.Fatal(err)
	}
	if got := discsOf(q); got["q1"] != 3 || got["q2"] != 2 || got["comp"] != 1 || len(got) != 3 {
		t.Errorf("artist mix %v", got)
	}
	if q.Name != "Mix: queen" || q.Mix["by"] != "artist" || q.Items[4].Pos != 4 {
		t.Errorf("mix %q %v", q.Name, q.Mix)
	}
	if q, _ := l.Mix(u, "genre", "Rock", false, nil, rnd); len(discsOf(q)) != 3 || discsOf(q)["rock"] != 4 {
		t.Errorf("genre mix %v", discsOf(q))
	}
	if q, _ := l.Mix(u, "year", "1990s", false, nil, rnd); len(q.Items) != 9 || discsOf(q)["q1"] != 0 {
		t.Errorf("decade mix %v", discsOf(q))
	}
	if q, _ := l.Mix(u, "year", "1990s", true, nil, rnd); q.Name != "Rádio: Anos 1990" {
		t.Errorf("decade radio name %q", q.Name)
	}
	if q, _ := l.Mix(u, "all", "", false, nil, rnd); len(q.Items) != 14 {
		t.Errorf("all CDs %d", len(q.Items))
	}
	for _, c := range [][2]string{{"artist", "Nobody"}, {"genre", "Polka"}, {"year", "1800"}} {
		if _, err := l.Mix(u, c[0], c[1], false, nil, rnd); err != errEmptyMix && err != errBadMix {
			t.Errorf("%v: %v", c, err)
		}
	}
	if _, err := l.Mix(u, "year", "199x", false, nil, rnd); err != errBadMix {
		t.Errorf("a bad year: %v", err)
	}
	if _, err := l.Mix(u, "mood", "x", false, nil, rnd); err != errBadMix {
		t.Errorf("a bad kind: %v", err)
	}
}

func TestArtistRadioWidensToSharedGenres(t *testing.T) {
	l, u := mixLibrary(t)
	q, err := l.Mix(u, "artist", "Queen", true, nil, rand.New(rand.NewSource(2)))
	if err != nil {
		t.Fatal(err)
	}
	got := discsOf(q)
	if got["rock"] != 4 || got["jazz"] != 0 || got["q1"]+got["q2"]+got["comp"] != 6 {
		t.Errorf("radio %v", got)
	}
	// two of the artist's, then one of another's
	if q.Items[2].Disc != "rock" && q.Items[2].Disc != "comp" {
		t.Errorf("the third track %v", q.Items[2])
	}
	// the artist's own genres from MusicBrainz widen it further
	q, _ = l.Mix(u, "artist", "Queen", true, []string{"Jazz"}, rand.New(rand.NewSource(2)))
	if discsOf(q)["jazz"] != 2 {
		t.Errorf("radio with the artist's genres %v", discsOf(q))
	}
}

func TestDecade(t *testing.T) {
	for v, want := range map[string][2]int{"1997": {1997, 1997}, "1990s": {1990, 1999}} {
		if from, to, ok := decade(v); !ok || from != want[0] || to != want[1] {
			t.Errorf("%s: %d-%d %v", v, from, to, ok)
		}
	}
	for _, v := range []string{"1995s", "abc", "", "99"} {
		if _, _, ok := decade(v); ok {
			t.Errorf("%q read", v)
		}
	}
}
