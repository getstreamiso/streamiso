package app

import (
	"encoding/json"
	"testing"

	"streamiso/internal/domain"
)

func TestEditCollection(t *testing.T) {
	film := func(id, library string) *domain.Disc {
		return &domain.Disc{ID: id, FP: "f" + id, Kind: "dvd", Title: id, Path: "/m/" + id, State: "/m/" + id, Libraries: []string{library}}
	}
	discs := []*domain.Disc{film("jp1", "TV"), film("jp2", "TV"), film("jp3", "Films"), film("jp4", "TV"), film("heat", "TV"),
		{ID: "cd", FP: "fcd", Kind: "cd", Title: "cd", Path: "/m/cd", State: "/m/cd", Libraries: []string{"TV"}}}
	jp := map[string]any{"collection": map[string]any{"id": json.Number("328"), "name": "Jurassic Park Collection"}}
	meta := &memMeta{m: map[string]map[string]any{"jp1": jp, "jp2": jp, "jp3": jp}}
	cat := NewCatalog(discsScanner(discs))
	cat.Get(true)
	lib := &memLib{lib: map[string]any{"fjp1": map[string]any{"title": "Mine"}}}
	l := NewLibrary(lib, meta, nil, &memCovers{}, cat, nil)
	l.UseLibraries(func() []domain.Library { return []domain.Library{{ID: "TV", Name: "TV"}, {ID: "Films", Name: "Films"}} })
	ana := &domain.User{Admin: true}
	bia := &domain.User{Libraries: []string{"TV"}} // does not see jp3
	in := func(want ...string) {
		t.Helper()
		data := lib.Load()
		for i, d := range discs {
			c := domain.Collection(libRec(data, d.FP), meta.Read(d.ID), domain.CollectionNames(data))
			got := ""
			if c != nil {
				got = c["key"].(string) + "=" + c["name"].(string)
			}
			if got != want[i] {
				t.Errorf("%s is in %q, want %q", d.ID, got, want[i])
			}
		}
	}
	const tmdb = "tmdb:328=Jurassic Park Collection"
	in(tmdb, tmdb, tmdb, "", "", "")

	if _, _, err := l.EditCollection(ana, "tmdb:328", "  ", nil, false); code(err) != "collection_name_missing" {
		t.Errorf("no name: %v", err)
	}
	if _, _, err := l.EditCollection(ana, "tmdb:1", "x", nil, false); code(err) != "no_such_collection" {
		t.Errorf("not there: %v", err)
	}

	// renamed, a film out, another and a CD in; the one the user does not see stays, with the new name
	key, changed, err := l.EditCollection(bia, "tmdb:328", " Dinos ", []string{"jp1", "heat", "cd"}, false)
	if err != nil || key != "name:dinos" || len(changed) != 5 {
		t.Fatalf("%q %d %v", key, len(changed), err)
	}
	const dinos = "name:dinos=Dinos"
	in(dinos, "", dinos, "", dinos, dinos)
	if e := libRec(lib.Load(), "fjp1"); e["title"] != "Mine" || e["collection"] != nil {
		t.Errorf("the disc's other edits stay, and TMDB's films need none: %v", e)
	}
	// a film that comes later joins it by itself
	meta.m["jp4"] = jp
	in(dinos, "", dinos, dinos, dinos, dinos)

	// renamed again, with the film back and the CD out
	key, _, err = l.EditCollection(ana, key, "Dinossauros", []string{"jp1", "jp2", "jp3", "jp4", "heat"}, false)
	const novo = "name:dinossauros=Dinossauros"
	if err != nil || key != "name:dinossauros" {
		t.Fatalf("%q %v", key, err)
	}
	in(novo, novo, novo, novo, novo, "")

	// a film out, then everything as TMDB says
	if key, _, err = l.EditCollection(ana, key, "Dinossauros", []string{"jp1", "jp3", "jp4", "heat"}, false); err != nil {
		t.Fatal(err)
	}
	in(novo, "", novo, novo, novo, "")
	if key, _, err = l.EditCollection(ana, key, "", nil, true); err != nil || key != "tmdb:328" {
		t.Fatalf("%q %v", key, err)
	}
	in(tmdb, tmdb, tmdb, tmdb, "", "")
	if data := lib.Load(); len(data) != 1 || libRec(data, "fjp1")["title"] != "Mine" {
		t.Errorf("nothing of it is left in the edits: %v", data)
	}
}

func TestCreateCollection(t *testing.T) {
	disc := func(id, kind, library string) *domain.Disc {
		return &domain.Disc{ID: id, FP: "f" + id, Kind: kind, Title: id, Path: "/m/" + id, State: "/m/" + id, Libraries: []string{library}}
	}
	discs := []*domain.Disc{disc("jp1", "dvd", "TV"), disc("heat", "dvd", "TV"), disc("cd", "cd", "TV"), disc("hidden", "dvd", "Films")}
	jp := map[string]any{"collection": map[string]any{"id": json.Number("328"), "name": "Jurassic Park Collection"}}
	meta := &memMeta{m: map[string]map[string]any{"jp1": jp}}
	cat := NewCatalog(discsScanner(discs))
	cat.Get(true)
	lib := &memLib{lib: map[string]any{"fheat": map[string]any{"title": "Mine", "no_collection": true}}}
	l := NewLibrary(lib, meta, nil, &memCovers{}, cat, nil)
	l.UseLibraries(func() []domain.Library { return []domain.Library{{ID: "TV", Name: "TV"}, {ID: "Films", Name: "Films"}} })
	bia := &domain.User{Libraries: []string{"TV"}} // does not see "hidden"

	for _, c := range []struct {
		name, want string
		ids        []string
	}{
		{"  ", "collection_name_missing", []string{"jp1", "heat"}},
		{"Mix", "collection_too_small", []string{"heat"}},
		{"Mix", "collection_too_small", []string{"heat", "hidden", "gone"}},
		{"jurassic park COLLECTION", "collection_exists", []string{"heat", "cd"}},
	} {
		if _, _, err := l.CreateCollection(bia, c.name, c.ids); code(err) != c.want {
			t.Errorf("%q %v: %v, want %s", c.name, c.ids, err, c.want)
		}
	}
	key, changed, err := l.CreateCollection(bia, " Mix ", []string{"jp1", "heat", "cd", "hidden"})
	if err != nil || key != "name:mix" || len(changed) != 3 {
		t.Fatalf("%q %d %v", key, len(changed), err)
	}
	data := lib.Load()
	for _, d := range discs {
		c := domain.Collection(libRec(data, d.FP), meta.Read(d.ID), domain.CollectionNames(data))
		if in := c != nil && c["key"] == "name:mix"; in != (d.ID != "hidden") {
			t.Errorf("%s: %v", d.ID, c)
		}
	}
	if libRec(data, "fheat")["title"] != "Mine" {
		t.Error("the disc's other edits stay")
	}
	if _, _, err := l.CreateCollection(bia, "mix", []string{"jp1", "heat"}); code(err) != "collection_exists" {
		t.Errorf("twice: %v", err)
	}
}

func TestDeleteCollection(t *testing.T) {
	disc := func(id, library string) *domain.Disc {
		return &domain.Disc{ID: id, FP: "f" + id, Kind: "dvd", Title: id, Path: "/m/" + id, State: "/m/" + id, Libraries: []string{library}}
	}
	discs := []*domain.Disc{disc("jp1", "TV"), disc("jp2", "TV"), disc("cars", "TV"), disc("heat", "TV"), disc("hidden", "Films")}
	of := func(id, name string) map[string]any {
		return map[string]any{"collection": map[string]any{"id": json.Number(id), "name": name}}
	}
	meta := &memMeta{m: map[string]map[string]any{"jp1": of("328", "Jurassic"), "jp2": of("328", "Jurassic"), "cars": of("87", "Cars")}}
	cat := NewCatalog(discsScanner(discs))
	cat.Get(true)
	disney := func() map[string]any { return map[string]any{"collection": "Disney"} }
	heat := disney()
	heat["title"] = "Mine"
	lib := &memLib{lib: map[string]any{"fcars": disney(), "fheat": heat, "fhidden": disney()}}
	l := NewLibrary(lib, meta, nil, &memCovers{}, cat, nil)
	l.UseLibraries(func() []domain.Library { return []domain.Library{{ID: "TV", Name: "TV"}, {ID: "Films", Name: "Films"}} })
	bia := &domain.User{Libraries: []string{"TV"}} // does not see "hidden"
	in := func(want ...string) {
		t.Helper()
		data := lib.Load()
		for i, d := range discs {
			got := ""
			if c := domain.Collection(libRec(data, d.FP), meta.Read(d.ID), domain.CollectionNames(data)); c != nil {
				got = c["name"].(string)
			}
			if got != want[i] {
				t.Errorf("%s is in %q, want %q", d.ID, got, want[i])
			}
		}
	}
	if changed, err := l.DeleteCollection(bia, "name:disney"); err != nil || len(changed) != 2 {
		t.Fatalf("%d %v", len(changed), err)
	}
	in("Jurassic", "Jurassic", "Cars", "", "Disney")
	if e := libRec(lib.Load(), "fheat"); e["title"] != "Mine" {
		t.Error("the disc's other edits stay")
	}
	if _, err := l.DeleteCollection(bia, "name:disney"); code(err) != "no_such_collection" {
		t.Errorf("one the user does not see: %v", err)
	}
	// TMDB's own, also with a name given to it
	if _, _, err := l.EditCollection(bia, "tmdb:328", "Dinos", []string{"jp1", "jp2"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := l.DeleteCollection(bia, "name:dinos"); err != nil {
		t.Fatal(err)
	}
	in("", "", "Cars", "", "Disney")
}
