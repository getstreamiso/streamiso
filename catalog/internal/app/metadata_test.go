package app

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// fakeTMDB answers the paths it was given (JSON), and "404" for any other.
type fakeTMDB struct {
	answers map[string]string
	images  []string // the posters downloaded
	paths   []string // the paths asked for
}

func (f *fakeTMDB) Get(path string, _ ...[2]string) (map[string]any, error) {
	f.paths = append(f.paths, path)
	a, ok := f.answers[path]
	if !ok {
		return nil, &ports.HTTPError{Code: 404}
	}
	v, err := compat.DecodeJSON([]byte(a))
	if err != nil {
		return nil, err
	}
	return v.(map[string]any), nil
}

func (f *fakeTMDB) Image(path string) ([]byte, error) {
	f.images = append(f.images, path)
	return []byte("\xff\xd8\xff poster"), nil
}

type fakeMusic struct {
	albums []ports.AlbumHit
	covers []string // the covers fetched
}

func (f *fakeMusic) LookupAlbum(string, string) (*ports.AlbumHit, error) { return nil, nil }
func (f *fakeMusic) SearchAlbums(string, string) ([]ports.AlbumHit, error) {
	return f.albums, nil
}
func (f *fakeMusic) Album(mbid string) (*ports.AlbumHit, error) {
	for _, a := range f.albums {
		if a.MBID == mbid {
			return &a, nil
		}
	}
	return nil, nil
}
func (f *fakeMusic) FetchCover(mbid string) ([]byte, error) {
	f.covers = append(f.covers, mbid)
	return []byte("\xff\xd8\xff cover"), nil
}
func (f *fakeMusic) Pause() {}

type memMeta struct{ m map[string]map[string]any }

func (s *memMeta) Read(id string) map[string]any { return s.m[id] }
func (s *memMeta) Store(id string, meta map[string]any) error {
	s.m[id] = meta
	return nil
}
func (s *memMeta) Has(id string) bool { return s.m[id] != nil }

type memLib struct {
	sync.Mutex
	lib map[string]any
}

func (l *memLib) Load() map[string]any { return l.lib }
func (l *memLib) Save(lib map[string]any) error {
	l.lib = lib
	return nil
}

type memCovers struct{ downloaded map[string][]byte }

func (c *memCovers) Custom(string) string                    { return "" }
func (c *memCovers) SaveCustom(string, string, []byte) error { return nil }
func (c *memCovers) DeleteCustom(string)                     {}
func (c *memCovers) Downloaded(id string) string             { return "" }
func (c *memCovers) SaveDownloaded(id string, data []byte) error {
	c.downloaded[id] = data
	return nil
}
func (c *memCovers) Version(*domain.Disc) int64 { return 0 }

func newTestMetadata(movies ports.MovieDB, music ports.MusicDB) (*Metadata, *memMeta, *memCovers) {
	meta := &memMeta{m: map[string]map[string]any{}}
	covers := &memCovers{downloaded: map[string][]byte{}}
	cfg := func() MetadataConfig { return MetadataConfig{TMDBKey: "k", TMDBLanguage: "en-US", MBContact: "a@b.c"} }
	return NewMetadata(cfg, movies, music, meta, &memLib{lib: map[string]any{}}, covers, nil), meta, covers
}

// discsScanner finds the same discs on every scan.
type discsScanner []*domain.Disc

func (s discsScanner) Scan() *domain.Catalog {
	c := domain.NewCatalog()
	for _, d := range s {
		c.Put(d)
	}
	return c
}

func TestBackgroundLookupsLeaveAMatchPickedByHand(t *testing.T) {
	tmdb := &fakeTMDB{answers: map[string]string{"/search/movie": `{"results": []}`, "/search/tv": `{"results": []}`}}
	d := &domain.Disc{ID: "d1", FP: "f1", Kind: "dvd", Title: "Friends S02 D1"}
	meta := &memMeta{m: map[string]map[string]any{
		// picked for season 1: the disc is now season 2, which would search again
		"d1": {"tmdb_kind": "tv", "tmdb_id": json.Number("1668"), "genres": []any{}, "season_checked": json.Number("1"),
			"matched": byHand, "language": "en-US"},
	}}
	cfg := func() MetadataConfig { return MetadataConfig{TMDBKey: "k", TMDBLanguage: "en-US"} }
	m := NewMetadata(cfg, tmdb, &fakeMusic{}, meta, &memLib{lib: map[string]any{}},
		&memCovers{downloaded: map[string][]byte{}}, NewCatalog(discsScanner{d}))
	m.EnrichAll()
	for _, p := range tmdb.paths {
		if strings.HasPrefix(p, "/search/") {
			t.Fatalf("searched again (%s): the match picked by hand would be lost", p)
		}
	}
	if compat.Str(meta.Read("d1")["tmdb_id"]) != "1668" {
		t.Errorf("the match changed: %v", meta.Read("d1"))
	}
}

func errCode(err error) string {
	var f *Failure
	if errors.As(err, &f) {
		return f.Code
	}
	return ""
}

func TestSearchAsListsTheMatchesAndAppliesThePickedOne(t *testing.T) {
	tmdb := &fakeTMDB{answers: map[string]string{
		"/search/movie": `{"results": [
			{"id": 348, "title": "Alien", "release_date": "1979-05-25", "poster_path": "/a.jpg", "overview": "In space."},
			{"id": 679, "title": "Aliens", "release_date": "1986-07-18", "poster_path": "/b.jpg", "overview": "More."},
			{"id": 9, "title": "Alien (no poster)"}]}`,
		"/search/tv": `{"results": []}`,
		"/movie/679": `{"id": 679, "title": "Aliens", "release_date": "1986-07-18", "poster_path": "/b.jpg",
			"overview": "More.", "vote_average": 7.9, "genres": [{"name": "Action"}]}`,
	}}
	m, meta, covers := newTestMetadata(tmdb, &fakeMusic{})
	d := &domain.Disc{ID: "d1", FP: "f1", Kind: "dvd", Title: "Alien"}

	out, err := m.Matches(d, "")
	if err != nil {
		t.Fatal(err)
	}
	matches := out["matches"].([]any)
	if len(matches) != 2 {
		t.Fatalf("matches %v, want the two with a poster", matches)
	}
	if first := matches[0].(map[string]any); first["title"] != "Alien" || first["year"] != "1979" || first["overview"] != "In space." {
		t.Errorf("first match %v", first)
	}
	if meta.Has("d1") || len(tmdb.images) != 0 {
		t.Error("listing the matches changed the disc")
	}

	got, err := m.Match(d, map[string]any{"tmdb_kind": "movie", "tmdb_id": json.Number("679")}, true)
	if err != nil || !got {
		t.Fatalf("Match: %v, %v", got, err)
	}
	stored := meta.Read("d1")
	if compat.Str(stored["tmdb_id"]) != "679" || stored["tmdb_title"] != "Aliens" || stored["whole"] != true ||
		stored["overview"] != "More." || stored["poster_path"] != "/b.jpg" {
		t.Errorf("stored %v", stored)
	}
	if len(covers.downloaded) != 1 {
		t.Error("the poster was not saved as the cover")
	}

	// without the cover: the details change, the cover does not
	tmdb.images, covers.downloaded = nil, map[string][]byte{}
	if got, err := m.Match(d, map[string]any{"tmdb_kind": "movie", "tmdb_id": json.Number("679")}, false); err != nil || got {
		t.Errorf("Match without the cover: %v, %v", got, err)
	}
	if len(tmdb.images) != 0 || len(covers.downloaded) != 0 {
		t.Error("a match without the cover downloaded the poster")
	}

	for _, bad := range []map[string]any{nil, {"tmdb_kind": "book", "tmdb_id": json.Number("1")},
		{"tmdb_kind": "movie", "tmdb_id": "679"}, {"tmdb_kind": "movie", "tmdb_id": json.Number("-1")}} {
		if _, err := m.Match(d, bad, true); errCode(err) != "invalid_match" {
			t.Errorf("%v: %v, want invalid_match", bad, err)
		}
	}
	if _, err := m.Match(d, map[string]any{"tmdb_kind": "tv", "tmdb_id": json.Number("5")}, true); errCode(err) != "match_not_found" {
		t.Errorf("a title TMDB does not have: %v", err)
	}
}

func TestSearchAsForACD(t *testing.T) {
	music := &fakeMusic{albums: []ports.AlbumHit{
		{MBID: "11111111-1111-1111-1111-111111111111", Title: "Kind of Blue", Artist: "Miles Davis", Year: "1959",
			Genres: []string{"Jazz"}, Thumb: "https://caa/x"},
		{MBID: "22222222-2222-2222-2222-222222222222", Title: "Kind of Blue (Legacy)", Artist: "Miles Davis", Year: "2009"},
	}}
	m, meta, covers := newTestMetadata(&fakeTMDB{}, music)
	d := &domain.Disc{ID: "c1", FP: "g1", Kind: "cd", Title: "Kind of Blue", Artist: "Miles Davis"}

	out, err := m.Matches(d, "")
	if err != nil {
		t.Fatal(err)
	}
	if matches := out["matches"].([]any); len(matches) != 2 || matches[0].(map[string]any)["thumb"] != "https://caa/x" {
		t.Errorf("matches %v", matches)
	}
	got, err := m.Match(d, map[string]any{"mbid": "22222222-2222-2222-2222-222222222222"}, true)
	if err != nil || !got {
		t.Fatalf("Match: %v, %v", got, err)
	}
	if s := meta.Read("c1"); s["mbid"] != "22222222-2222-2222-2222-222222222222" || s["year"] != "2009" {
		t.Errorf("stored %v", s)
	}
	if got := domain.LocalizedTitle(d, meta.Read("c1")); got != "Kind of Blue (Legacy)" {
		t.Errorf("the title of an album picked by hand: %q", got)
	}
	if len(covers.downloaded) != 1 || strings.Join(music.covers, ",") != "22222222-2222-2222-2222-222222222222" {
		t.Errorf("covers fetched %v", music.covers)
	}
	if _, err := m.Match(d, map[string]any{"mbid": "33333333-3333-3333-3333-333333333333"}, true); errCode(err) != "match_not_found" {
		t.Errorf("an album MusicBrainz does not have: %v", err)
	}
}

func TestSearchAsNeedsTheKeyOrTheContact(t *testing.T) {
	tmdb, music := &fakeTMDB{}, &fakeMusic{}
	cfg := func() MetadataConfig { return MetadataConfig{TMDBLanguage: "pt-BR"} } // neither a TMDB key nor a contact
	m := NewMetadata(cfg, tmdb, music, &memMeta{m: map[string]map[string]any{}}, &memLib{lib: map[string]any{}},
		&memCovers{downloaded: map[string][]byte{}}, nil)
	dvd := &domain.Disc{ID: "d1", FP: "f1", Kind: "dvd", Title: "Alien"}
	cd := &domain.Disc{ID: "c1", FP: "g1", Kind: "cd", Title: "Kind of Blue"}
	if _, err := m.Matches(dvd, ""); errCode(err) != "tmdb_not_set" {
		t.Errorf("a DVD without a TMDB key: %v", err)
	}
	if _, err := m.Matches(cd, ""); errCode(err) != "musicbrainz_contact_not_set" {
		t.Errorf("a CD without a contact: %v", err)
	}
	if _, err := m.Match(cd, map[string]any{"mbid": "11111111-1111-1111-1111-111111111111"}, true); errCode(err) != "musicbrainz_contact_not_set" {
		t.Errorf("a CD's match without a contact: %v", err)
	}
	if len(tmdb.paths) != 0 || len(music.covers) != 0 {
		t.Error("a service was called")
	}
	// the genre tags are in Portuguese without a key too
	if a := m.GenreAliases(); a["Action"] != "Ação" || a["Science Fiction"] != "Ficção científica" || a["Drama"] != "" {
		t.Errorf("aliases without a key: %v", a)
	}
}
