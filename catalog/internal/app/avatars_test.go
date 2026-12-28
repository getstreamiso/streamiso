package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"testing"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// memAvatars is the gallery in memory, with the users' choices.
type memAvatars struct {
	list   []domain.Avatar
	chosen map[int64]string
}

func (m *memAvatars) ListAvatars() ([]domain.Avatar, error) {
	out := append([]domain.Avatar{}, m.list...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Origin != out[j].Origin {
			return out[i].Origin < out[j].Origin
		}
		return out[i].Order < out[j].Order
	})
	return out, nil
}

func (m *memAvatars) Avatar(id string) (*domain.Avatar, error) {
	for _, a := range m.list {
		if a.ID == id {
			return &a, nil
		}
	}
	return nil, nil
}

func (m *memAvatars) ReplaceAvatars(origin string, list []domain.Avatar) error {
	var out []domain.Avatar
	for _, a := range m.list {
		used := false
		for _, c := range m.chosen {
			used = used || c == a.ID
		}
		if a.Origin != origin || (used && !slices.ContainsFunc(list, func(x domain.Avatar) bool { return x.ID == a.ID })) {
			out = append(out, a)
		}
	}
	for _, a := range list {
		a.Origin = origin
		out = append(out, a)
	}
	m.list = out
	return nil
}

func (m *memAvatars) AvatarOrigins() ([]string, error) {
	var out []string
	for _, a := range m.list {
		if !slices.Contains(out, a.Origin) {
			out = append(out, a.Origin)
		}
	}
	return out, nil
}

func (m *memAvatars) SetUserAvatar(uid int64, id string) error {
	if m.chosen == nil {
		m.chosen = map[int64]string{}
	}
	m.chosen[uid] = id
	return nil
}

// fakeSource gives the characters it was given, and records what it was asked for.
type fakeSource struct {
	name  string
	ready bool
	chars []ports.Character
	err   error
	asked []ports.TitleRef
}

func (f *fakeSource) Name() string { return f.name }
func (f *fakeSource) Ready() bool  { return f.ready }
func (f *fakeSource) Characters(t ports.TitleRef) ([]ports.Character, error) {
	f.asked = append(f.asked, t)
	if f.name == "tvdb" && t.TVDBID == "" {
		return nil, nil // as TVDB, which needs the id
	}
	return f.chars, f.err
}

type fakeImages struct{ fetched []string }

func (f *fakeImages) Fetch(url string) ([]byte, error) {
	f.fetched = append(f.fetched, url)
	return []byte("\x89PNG\r\n\x1a\n art"), nil
}

func ids(list []domain.Avatar) []string {
	var out []string
	for _, a := range list {
		out = append(out, a.ID)
	}
	return out
}

func TestAvatarsTask(t *testing.T) {
	film := &domain.Disc{ID: "f", Kind: "dvd", Title: "The Matrix", Path: "/m/f.iso"}
	toon := &domain.Disc{ID: "s", Kind: "dvd", Title: "Simpsons D1", Path: "/m/s.iso"}
	toon2 := &domain.Disc{ID: "s2", Kind: "dvd", Title: "Simpsons D2", Path: "/m/s2.iso"} // the same series: once
	anime := &domain.Disc{ID: "a", Kind: "dvd", Title: "Dragon Ball", Path: "/m/a.iso"}
	cd := &domain.Disc{ID: "c", Kind: "cd", Title: "An album", Path: "/m/c.cue"}
	cat := NewCatalog(discsScanner{film, toon, toon2, anime, cd})
	cat.Get(true)
	meta := &memMeta{m: map[string]map[string]any{
		"f":  {"tmdb_kind": "movie", "tmdb_id": 603, "tmdb_title": "Matrix"},
		"s":  {"tmdb_kind": "tv", "tmdb_id": 456, "tmdb_title": "Os Simpsons"},
		"s2": {"tmdb_kind": "tv", "tmdb_id": 456, "tmdb_title": "Os Simpsons"},
		"a":  {"tmdb_kind": "tv", "tmdb_id": 12971, "tmdb_title": "Dragon Ball Z"},
	}}
	movies := &fakeTMDB{answers: map[string]string{
		"/movie/603": `{"title": "The Matrix", "genres": [{"id": 28}], "credits": {"cast": [{"id": 1, "name": "Keanu Reeves", "character": "Self - Host", "profile_path": "/k.jpg"}]}}`,
		"/tv/456": `{"name": "The Simpsons", "original_name": "The Simpsons", "original_language": "en",
			"genres": [{"id": 16}, {"id": 35}], "external_ids": {"tvdb_id": 71663, "imdb_id": "tt0096697"},
			"aggregate_credits": {"cast": [{"id": 1, "name": "Dan Castellaneta", "profile_path": "/dan.jpg"}]}}`,
		"/tv/12971": `{"name": "Dragon Ball Z", "original_name": "ドラゴンボールZ", "original_language": "ja",
			"genres": [{"id": 16}], "external_ids": {"tvdb_id": null}}`,
	}}
	tvdb := &fakeSource{name: "tvdb", ready: true, chars: []ports.Character{
		{Key: "1", Name: "Homer Simpson", Image: "https://t/homer.jpg"}, {Key: "2", Name: "Marge Simpson", Image: "https://t/marge.jpg"}}}
	fanart := &fakeSource{name: "fanart", ready: false}
	anilist := &fakeSource{name: "anilist", ready: true, chars: []ports.Character{{Key: "246", Name: "Goku", Image: "https://a/goku.png"}}}
	store := &memAvatars{}
	covers := &memCovers{}
	images := &fakeImages{}
	tmdb := true
	a := NewAvatars(store, movies, func() bool { return tmdb }, meta, cat, covers, images, tvdb, fanart, anilist)
	ctx := context.Background()

	tmdb = false
	if out, _ := a.Task(ctx, func(float64) {}); out["skipped"] != "no_tmdb_key" {
		t.Fatalf("no key: %v", out)
	}
	tmdb = true
	out, err := a.Task(ctx, func(float64) {})
	if err != nil || out["titles"] != 3 || out["failed"] != 0 {
		t.Fatalf("task: %v %v", out, err)
	}
	list, _ := store.ListAvatars()
	got := ids(list)
	want := []string{"tmdb-1", // the film: its actor, as TVDB does not know it
		"anilist-246",      // the anime: AniList's main characters
		"tvdb-1", "tvdb-2"} // the cartoon: its characters, not its voice actor
	if !slices.Equal(got, want) {
		t.Fatalf("gallery %v, want %v", got, want)
	}
	if list[0].Name != "Keanu Reeves" || list[0].Role != "" {
		t.Errorf("as himself: %+v", list[0])
	}
	if h := list[2]; h.Name != "Homer Simpson" || h.Title != "Os Simpsons" || h.Role != "" {
		t.Errorf("a character: %+v", h)
	}
	simpsons := slices.IndexFunc(tvdb.asked, func(r ports.TitleRef) bool { return r.TMDBID == "456" })
	if len(tvdb.asked) != 3 || simpsons < 0 || tvdb.asked[simpsons].TVDBID != "71663" || tvdb.asked[simpsons].IMDBID != "tt0096697" || tvdb.asked[simpsons].Title != "The Simpsons" {
		t.Errorf("TVDB asked %+v", tvdb.asked) // asked for the film and the anime too, with no TVDB id
	}
	if len(anilist.asked) != 1 || anilist.asked[0].OriginalTitle != "ドラゴンボールZ" {
		t.Errorf("AniList asked %+v: only for the anime", anilist.asked)
	}
	if a.Image("tvdb-1") == "" || a.Image("../x") != "" {
		t.Error("the pictures' files")
	}

	// Again: nothing downloaded twice.
	n := len(images.fetched)
	if _, err := a.Task(ctx, func(float64) {}); err != nil || len(images.fetched) != n {
		t.Fatalf("again: %v, %d fetched (was %d)", err, len(images.fetched), n)
	}

	// A source that fails keeps the title's avatars as they were.
	tvdb.err = errors.New("down")
	out, _ = a.Task(ctx, func(float64) {})
	if out["failed"] != 1 {
		t.Errorf("a failed title: %v", out)
	}
	if list, _ := store.ListAvatars(); !slices.Contains(ids(list), "tvdb-1") {
		t.Error("a failed lookup dropped the avatars")
	}
	tvdb.err = nil

	// Choosing one: a user keeps it after its title leaves the library; the rest of the title goes.
	if _, err := a.Choose(&domain.User{ID: 5}, "nope-1"); !isFailure(err, 404) {
		t.Errorf("an unknown avatar: %v", err)
	}
	u, err := a.Choose(&domain.User{ID: 5}, "tvdb-2")
	if err != nil || u.Avatar != "tvdb-2" || store.chosen[5] != "tvdb-2" {
		t.Fatalf("choose: %+v %v", u, err)
	}
	delete(meta.m, "s")
	delete(meta.m, "s2")
	if _, err := a.Task(ctx, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	list, _ = store.ListAvatars()
	if got := ids(list); slices.Contains(got, "tvdb-1") || !slices.Contains(got, "tvdb-2") {
		t.Errorf("after the series left: %v", got)
	}
	if u, err := a.Choose(&domain.User{ID: 5}, ""); err != nil || u.Avatar != "" {
		t.Errorf("no avatar: %+v %v", u, err)
	}
}

func isFailure(err error, status int) bool {
	var f *Failure
	return errors.As(err, &f) && f.Status == status
}

func TestAvatarsListSameName(t *testing.T) {
	store := &memAvatars{}
	store.ReplaceAvatars("movie:1", []domain.Avatar{{ID: "tmdb-1", Title: "Heidi"}})
	store.ReplaceAvatars("movie:2", []domain.Avatar{{ID: "tmdb-1", Title: "Heidi"}, {ID: "tmdb-2", Title: "Heidi", Order: 1}})
	store.ReplaceAvatars("movie:3", []domain.Avatar{{ID: "tmdb-1", Title: "Xuxa"}})
	a := NewAvatars(store, nil, nil, nil, nil, nil, nil)
	list, err := a.List()
	if got := ids(list); err != nil || !slices.Equal(got, []string{"tmdb-1", "tmdb-2", "tmdb-1"}) {
		t.Errorf("once under films of the same name, and under each other title: %v %v", got, err)
	}
}

// A title with actors gives its characters, then who plays the ones with no picture; all its actors without TVDB.
func TestAvatarsOfActors(t *testing.T) {
	cat := NewCatalog(discsScanner{&domain.Disc{ID: "f", Kind: "dvd", Title: "Lua de Cristal", Path: "/m/f.iso"}})
	cat.Get(true)
	meta := &memMeta{m: map[string]map[string]any{"f": {"tmdb_kind": "movie", "tmdb_id": 45179}}}
	cast := ""
	for i := 1; i <= 12; i++ {
		photo := fmt.Sprintf(`"/p%d.jpg"`, i)
		if i == 2 {
			photo = "null" // no photo: left out
		}
		cast += fmt.Sprintf(`%s{"id": %d, "name": "Actor %d", "character": "Role %d (uncredited)", "profile_path": %s}`,
			map[bool]string{true: "", false: ","}[i == 1], i, i, i, photo)
	}
	movies := &fakeTMDB{answers: map[string]string{"/movie/45179": `{"title": "Lua de Cristal", "original_language": "ja", "genres": [{"id": 35}],
		"external_ids": {"imdb_id": "tt0174882", "tvdb_id": 1}, "credits": {"cast": [` + cast + `]}}`}}
	tvdb := &fakeSource{name: "tvdb", ready: true, chars: []ports.Character{
		{Key: "9", Name: "Maria / Rôle 3", Image: "https://t/m.jpg"}, {Key: "10", Name: "Her Father", Actor: "actor 5", Image: "https://t/f.jpg"}}}
	anilist := &fakeSource{name: "anilist", ready: true, chars: []ports.Character{{Key: "1", Name: "Wrong", Image: "https://a/w.png"}}}
	store := &memAvatars{}
	a := NewAvatars(store, movies, func() bool { return true }, meta, cat, &memCovers{}, &fakeImages{}, tvdb, anilist)
	order := []string{"anilist", "tvdb"}
	a.UseOrder(func() []string { return order })
	is := func(what string, want ...string) {
		t.Helper()
		if _, err := a.Task(context.Background(), func(float64) {}); err != nil {
			t.Fatal(err)
		}
		if list, _ := store.ListAvatars(); !slices.Equal(ids(list), want) {
			t.Errorf("%s: %v, want %v", what, ids(list), want)
		}
	}
	is("its characters, then the others' actors, up to 8; AniList not asked: no cartoon",
		"tvdb-9", "tvdb-10", "tmdb-1", "tmdb-4", "tmdb-6", "tmdb-7", "tmdb-8", "tmdb-9")
	if x, y := store.list[0], store.list[1]; x.Name != "Maria / Rôle 3" || x.Role != "" || y.Name != "actor 5" || y.Role != "Her Father" {
		t.Errorf("the actor is with the character: %+v %+v", x, y)
	}
	actors := []string{"tmdb-1", "tmdb-3", "tmdb-4", "tmdb-5", "tmdb-6", "tmdb-7", "tmdb-8", "tmdb-9"} // the first 8 with a photo
	tvdb.chars = nil
	is("no character known: its actors", actors...)
	tvdb.ready = false
	is("no TVDB key: its actors", actors...)
	if x := store.list[0]; x.Name != "Actor 1" || x.Role != "Role 1" || x.Title != "Lua de Cristal" || x.Origin != "movie:45179" {
		t.Errorf("an actor: %+v", x)
	}
	tvdb.ready, order = true, []string{"anilist"}
	is("TVDB unchecked: its actors", actors...)
}
