package app

import (
	"encoding/json"
	"testing"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	v, err := compat.DecodeJSON([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v.(map[string]any)
}

func TestTMDBPeople(t *testing.T) {
	film := decode(t, `{"credits": {"cast": [{"id": 1, "name": "Al Pacino", "character": "Hanna", "profile_path": "/al.jpg"},
		{"id": 2, "name": "Robert De Niro", "character": "McCauley"}, {"id": 3, "name": ""}],
		"crew": [{"id": 9, "name": "Michael Mann", "job": "Director"}, {"id": 8, "name": "Someone", "job": "Editor"}]}}`)
	got := tmdbPeople(film, "movie")
	if len(got) != 3 {
		t.Fatalf("%v", got)
	}
	first, second := got[0].(map[string]any), got[1].(map[string]any)
	if first["name"] != "Michael Mann" || first["kind"] != "director" || second["role"] != "Hanna" || second["photo"] != "/al.jpg" {
		t.Errorf("%v", got)
	}
	series := decode(t, `{"created_by": [{"id": 5, "name": "David Crane"}],
		"aggregate_credits": {"cast": [{"id": 6, "name": "Jennifer Aniston", "roles": [{"character": "Rachel Green"}]}]}}`)
	got = tmdbPeople(series, "tv")
	if len(got) != 2 || got[0].(map[string]any)["kind"] != "creator" || got[1].(map[string]any)["role"] != "Rachel Green" {
		t.Errorf("%v", got)
	}
}

func TestPersonPage(t *testing.T) {
	tmdb := &fakeTMDB{answers: map[string]string{
		"/person/1": `{"id": 1, "name": "Al Pacino", "biography": "", "birthday": "1940-04-25", "profile_path": "/al.jpg"}`,
	}}
	m, meta, _ := newTestMetadata(tmdb, nil)
	heat := &domain.Disc{ID: "h", Kind: "dvd", Title: "Heat"}
	other := &domain.Disc{ID: "o", Kind: "dvd", Title: "Other"}
	meta.m["h"] = map[string]any{"people": []any{map[string]any{"id": json.Number("1"), "name": "Al Pacino", "role": "Hanna", "kind": "cast"}}}
	cat := NewCatalog(discsScanner{heat, other})
	cat.Get(true)
	m.catalog = cat
	l := NewLibrary(&memLib{lib: map[string]any{}}, meta, nil, &memCovers{}, nil, cat, m)

	p, err := l.Person("1", func(*domain.Disc) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	discs := p["discs"].([]any)
	if p["name"] != "Al Pacino" || p["photo"] != "/api/person/1/photo" || len(discs) != 1 || discs[0].(map[string]any)["role"] != "Hanna" {
		t.Errorf("%v", p)
	}
	// kept: TMDB is not asked again (the English biography was asked once, as the language's was empty)
	asked := len(tmdb.paths)
	if _, err := l.Person("1", func(*domain.Disc) bool { return false }); err != nil || len(tmdb.paths) != asked {
		t.Errorf("asked again: %v %v", err, tmdb.paths)
	}
	if hidden, _ := l.Person("1", func(*domain.Disc) bool { return false }); len(hidden["discs"].([]any)) != 0 {
		t.Error("a disc the user may not see")
	}
	if _, err := l.Person("2", func(*domain.Disc) bool { return true }); err == nil {
		t.Error("a person TMDB does not know")
	}
	if _, err := l.Person("../x", func(*domain.Disc) bool { return true }); err == nil {
		t.Error("a bad id")
	}
	if f := m.PersonPhoto("1"); f == "" || len(tmdb.images) != 1 || tmdb.images[0] != "/al.jpg@h632" {
		t.Errorf("photo %q, %v", f, tmdb.images)
	}
	if m.PersonPhoto("1"); len(tmdb.images) != 1 {
		t.Error("the photo was downloaded again")
	}
}
