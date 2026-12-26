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

func (f *fakeTMDB) Image(path, size string) ([]byte, error) {
	f.images = append(f.images, path+"@"+size)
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

type memCovers struct{ downloaded, art map[string][]byte }

func (c *memCovers) Custom(string) string                    { return "" }
func (c *memCovers) SaveCustom(string, string, []byte) error { return nil }
func (c *memCovers) DeleteCustom(string)                     {}
func (c *memCovers) Downloaded(id string) string             { return "" }
func (c *memCovers) SaveDownloaded(id string, data []byte) error {
	c.downloaded[id] = data
	return nil
}
func (c *memCovers) Version(*domain.Disc) int64 { return 0 }
func (c *memCovers) Art(id, name string) string {
	if c.art[id+"."+name] != nil {
		return id + "." + name
	}
	return ""
}
func (c *memCovers) SaveArt(id, name string, data []byte) error {
	if c.art == nil {
		c.art = map[string][]byte{}
	}
	if data == nil {
		delete(c.art, id+"."+name)
	} else {
		c.art[id+"."+name] = data
	}
	return nil
}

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
	cat := NewCatalog(discsScanner{d})
	cat.Get(true)
	m := NewMetadata(cfg, tmdb, &fakeMusic{}, meta, &memLib{lib: map[string]any{}},
		&memCovers{downloaded: map[string][]byte{}}, cat)
	m.EnrichAll()
	if len(tmdb.paths) == 0 {
		t.Fatal("nothing was looked at")
	}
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

func TestTheDiscPageExtras(t *testing.T) {
	movie := `{"id": 679, "title": "Aliens", "release_date": "1986-07-18", "poster_path": "/b.jpg", "backdrop_path": "/bd.jpg",
		"overview": "Mais.", "runtime": 137, "tagline": "Desta vez é guerra.", "genres": [],
		"images": {"logos": [{"file_path": "/fr.png", "iso_639_1": "fr"}, {"file_path": "/en.png", "iso_639_1": "en"},
			{"file_path": "/pt.png", "iso_639_1": "pt"}]},
		"videos": {"results": [
			{"site": "YouTube", "type": "Teaser", "key": "teaser", "iso_639_1": "pt", "official": true},
			{"site": "YouTube", "type": "Trailer", "key": "unofficial", "iso_639_1": "pt", "official": false},
			{"site": "YouTube", "type": "Trailer", "key": "trailer", "iso_639_1": "pt", "official": true},
			{"site": "Vimeo", "type": "Trailer", "key": "vimeo", "iso_639_1": "pt", "official": true}]},
		"release_dates": {"results": [
			{"iso_3166_1": "US", "release_dates": [{"certification": "R"}]},
			{"iso_3166_1": "BR", "release_dates": [{"certification": ""}, {"certification": "14"}]}]}}`
	tmdb := &fakeTMDB{answers: map[string]string{
		"/search/movie":     `{"results": [{"id": 679, "title": "Aliens", "release_date": "1986-07-18", "poster_path": "/b.jpg"}]}`,
		"/search/tv":        `{"results": []}`,
		"/movie/679":        movie,
		"/genre/movie/list": `{"genres": []}`,
		"/genre/tv/list":    `{"genres": []}`,
	}}
	meta := &memMeta{m: map[string]map[string]any{}}
	covers := &memCovers{downloaded: map[string][]byte{}}
	cfg := func() MetadataConfig { return MetadataConfig{TMDBKey: "k", TMDBLanguage: "pt-BR"} }
	d := &domain.Disc{ID: "d1", FP: "f1", Kind: "dvd", Title: "Aliens"}
	cat := NewCatalog(discsScanner{d})
	cat.Get(true)
	m := NewMetadata(cfg, tmdb, &fakeMusic{}, meta, &memLib{lib: map[string]any{}}, covers, cat)

	// found by the background lookup's search: the extras come from the details
	m.EnrichAll()
	s := meta.Read("d1")
	if s["backdrop_path"] != "/bd.jpg" || s["logo_path"] != "/pt.png" || s["trailer"] != "trailer" || s["age_rating"] != "14" ||
		compat.Str(s["runtime"]) != "137" || s["tagline"] != "Desta vez é guerra." || compat.Int(s["details_v"]) != detailsVersion {
		t.Errorf("stored %v", s)
	}
	if covers.art["d1.backdrop"] == nil || covers.art["d1.logo"] == nil {
		t.Errorf("art saved: %v", covers.art)
	}
	if got := strings.Join(tmdb.images, ","); !strings.Contains(got, "/bd.jpg@w1280") || !strings.Contains(got, "/pt.png@w500") {
		t.Errorf("images downloaded: %s", got)
	}

	// details from before the extras are fetched again, keeping the match; art the title no longer has goes
	meta.m["d1"] = map[string]any{"tmdb_kind": "movie", "tmdb_id": json.Number("679"), "genres": []any{}, "language": "pt-BR",
		"poster_path": "/chosen.jpg", "season_checked": nil, "searched": "Aliens"}
	tmdb.answers["/movie/679"] = `{"id": 679, "title": "Aliens", "poster_path": "/b.jpg", "genres": []}`
	m.EnrichAll()
	if s := meta.Read("d1"); compat.Int(s["details_v"]) != detailsVersion || s["poster_path"] != "/chosen.jpg" || s["backdrop_path"] != nil {
		t.Errorf("refreshed %v", s)
	}
	if len(covers.art) != 0 {
		t.Errorf("art left behind: %v", covers.art)
	}
}

type fakeArt struct {
	logos, backdrops []ports.ArtImage
	asked            []ports.TitleRef
}

func (f *fakeArt) Ready() bool { return true }
func (f *fakeArt) Art(t ports.TitleRef) ([]ports.ArtImage, []ports.ArtImage, error) {
	f.asked = append(f.asked, t)
	return f.logos, f.backdrops, nil
}

type fakeRatings struct {
	ready bool
	asked []string
}

func (f *fakeRatings) Ready() bool { return f.ready }
func (f *fakeRatings) Ratings(id string) (*ports.Ratings, error) {
	f.asked = append(f.asked, id)
	return &ports.Ratings{IMDb: "8.4", IMDbVotes: "800,000", RottenTomatoes: "97%", Metacritic: "84"}, nil
}

func TestFanartAndOMDbExtras(t *testing.T) {
	tmdb := &fakeTMDB{answers: map[string]string{
		"/search/movie": `{"results": [{"id": 679, "title": "Aliens", "release_date": "1986-07-18", "poster_path": "/b.jpg"}]}`,
		"/search/tv":    `{"results": []}`,
		"/movie/679": `{"id": 679, "title": "Aliens", "imdb_id": "tt0090605", "genres": [], "backdrop_path": "/bd.jpg",
			"images": {"logos": [{"file_path": "/en.png", "iso_639_1": "en"}]}}`,
		"/genre/movie/list": `{"genres": []}`,
		"/genre/tv/list":    `{"genres": []}`,
	}}
	meta := &memMeta{m: map[string]map[string]any{}}
	covers := &memCovers{downloaded: map[string][]byte{}}
	cfg := func() MetadataConfig { return MetadataConfig{TMDBKey: "k", TMDBLanguage: "pt-BR"} }
	d := &domain.Disc{ID: "d1", FP: "f1", Kind: "dvd", Title: "Aliens"}
	cat := NewCatalog(discsScanner{d})
	cat.Get(true)
	m := NewMetadata(cfg, tmdb, &fakeMusic{}, meta, &memLib{lib: map[string]any{}}, covers, cat)
	art := &fakeArt{
		logos: []ports.ArtImage{{URL: "https://f/fr.png", Lang: "fr"}, {URL: "https://f/en.png", Lang: "en"},
			{URL: "https://f/pt.png", Lang: "pt"}, {URL: "https://f/pt2.png", Lang: "pt"}},
		backdrops: []ports.ArtImage{{URL: "https://f/bg-en.jpg", Lang: "en"}, {URL: "https://f/bg.jpg"}},
	}
	ratings := &fakeRatings{}
	images := &fakeImages{}
	m.UseExtras(art, ratings, images)

	m.EnrichAll()
	s := meta.Read("d1")
	if s["imdb_id"] != "tt0090605" || s["ratings"] != nil || s["extra_sources"] != "fanart" {
		t.Errorf("without an OMDb key: %v", s)
	}
	if s["fanart_logo"] != "https://f/pt.png" || s["fanart_backdrop"] != "https://f/bg.jpg" {
		t.Errorf("the logo in the language (the most liked), the backdrop without words: %v %v", s["fanart_logo"], s["fanart_backdrop"])
	}
	if len(art.asked) == 0 || art.asked[0].Kind != "movie" || art.asked[0].TMDBID != "679" {
		t.Errorf("fanart.tv asked for %v", art.asked)
	}
	// the logo from fanart.tv, the backdrop from TMDB
	if strings.Join(images.fetched, ",") != "https://f/pt.png" || string(covers.art["d1.logo"]) != "\x89PNG\r\n\x1a\n art" {
		t.Errorf("fanart.tv pictures: %v", images.fetched)
	}
	if !strings.Contains(strings.Join(tmdb.images, ","), "/bd.jpg@w1280") || strings.Contains(strings.Join(tmdb.images, ","), "/en.png") {
		t.Errorf("TMDB pictures: %v", tmdb.images)
	}

	// an OMDb key set later: the details are fetched again, with the ratings
	ratings.ready = true
	m.EnrichAll()
	s = meta.Read("d1")
	r, _ := s["ratings"].(map[string]any)
	if r["imdb"] != "8.4" || r["rotten_tomatoes"] != "97%" || r["metacritic"] != "84" || s["extra_sources"] != "fanart+omdb" {
		t.Errorf("with the ratings: %v", s)
	}
	if strings.Join(ratings.asked, ",") != "tt0090605" {
		t.Errorf("OMDb asked for %v", ratings.asked)
	}
	// nothing new: not asked again
	m.EnrichAll()
	if len(ratings.asked) != 1 {
		t.Errorf("asked again: %v", ratings.asked)
	}

	// a backdrop only fanart.tv has
	tmdb.answers["/movie/679"] = `{"id": 679, "title": "Aliens", "genres": []}`
	meta.m["d1"]["details_v"] = 0
	images.fetched = nil
	m.EnrichAll()
	if got := strings.Join(images.fetched, ","); got != "https://f/bg.jpg,https://f/pt.png" && got != "https://f/pt.png,https://f/bg.jpg" {
		t.Errorf("fanart.tv's backdrop when TMDB has none: %v", got)
	}
}
