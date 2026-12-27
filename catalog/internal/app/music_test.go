package app

import (
	"errors"
	"testing"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

const artistMBID = "0383dadf-2a4e-4d10-a46a-e9e041da8eb3"
const albumMBID = "1dc4c347-a1db-32aa-b14f-bc9cc507b843"

type fakeArtists struct {
	calls   []string
	offline bool
}

func (f *fakeArtists) Artist(mbid string) (*ports.ArtistInfo, error) {
	f.calls = append(f.calls, "artist "+mbid)
	if f.offline {
		return nil, errors.New("offline")
	}
	return &ports.ArtistInfo{MBID: mbid, Name: "Queen", Type: "Group", Area: "United Kingdom", Begin: "1970",
		Genres: []string{"Rock"}, Wikidata: "Q15862"}, nil
}
func (f *fakeArtists) FindArtist(name string) (string, error) {
	f.calls = append(f.calls, "find "+name)
	if f.offline {
		return "", errors.New("offline")
	}
	if nameKey(name) == "queen" {
		return artistMBID, nil
	}
	return "", nil
}
func (f *fakeArtists) AlbumInfo(mbid string) (*ports.AlbumInfo, error) {
	f.calls = append(f.calls, "album "+mbid)
	if f.offline {
		return nil, errors.New("offline")
	}
	return &ports.AlbumInfo{Artists: []ports.ArtistRef{{MBID: artistMBID, Name: "Queen"}}, Wikidata: "Q1"}, nil
}
func (f *fakeArtists) Pause() {}

type fakeWiki struct{ langs []string }

func (f *fakeWiki) Summary(qid string, langs []string) (*ports.WikiSummary, error) {
	f.langs = langs
	if qid == "Q15862" {
		return &ports.WikiSummary{Extract: "Banda britânica.", URL: "https://pt.wikipedia.org/wiki/Queen", Lang: "pt",
			Image: "https://upload.wikimedia.org/x/320px-Queen.jpg"}, nil
	}
	return &ports.WikiSummary{Extract: "Um álbum.", URL: "https://pt.wikipedia.org/wiki/A", Lang: "pt"}, nil
}
func (f *fakeWiki) Image(string) ([]byte, error) { return []byte("jpeg"), nil }

func newTestMusic(db *fakeArtists, discs ...*domain.Disc) (*Music, *memMeta, *fakeWiki) {
	meta := &memMeta{m: map[string]map[string]any{}}
	w := &fakeWiki{}
	return NewMusic(NewCatalog(discsScanner(discs)), meta, &memCovers{downloaded: map[string][]byte{}, art: map[string][]byte{}},
		db, w, func() string { return "pt-BR" }), meta, w
}

func TestArtistPageFromTheirAlbumsCredit(t *testing.T) {
	db := &fakeArtists{}
	cd := &domain.Disc{ID: "c1", Kind: "cd", Title: "A Night at the Opera", Artist: "QUEEN"}
	m, meta, w := newTestMusic(db, cd)
	meta.m["c1"] = map[string]any{"mbid": albumMBID}

	album := m.Album("c1")
	if album["about"] != "Um álbum." || len(album["artists"].([]any)) != 1 {
		t.Fatalf("album %v", album)
	}
	if len(w.langs) != 2 || w.langs[0] != "pt" || w.langs[1] != "en" {
		t.Errorf("article languages %v", w.langs)
	}
	db.calls = nil
	a := m.Artist("Queen")
	if a["mbid"] != artistMBID || a["type"] != "Group" || a["about"] != "Banda britânica." || a["photo"] != "/api/artist/"+artistMBID+"/photo" {
		t.Fatalf("artist %v", a)
	}
	if len(db.calls) != 1 || db.calls[0] != "artist "+artistMBID {
		t.Errorf("the album's credit gives the id, no search: %v", db.calls)
	}
	db.calls = nil
	m.Artist("Queen")
	m.Album("c1")
	if len(db.calls) != 0 {
		t.Errorf("kept answers ask nothing again: %v", db.calls)
	}
	if m.ArtistPhoto(artistMBID) == "" {
		t.Error("no photo file")
	}
	if m.ArtistPhoto("../etc") != "" {
		t.Error("a photo for a bad id")
	}
}

func TestArtistPageBySearchAndOffline(t *testing.T) {
	db := &fakeArtists{}
	m, _, _ := newTestMusic(db)
	if a := m.Artist("Queen"); a["mbid"] != artistMBID || db.calls[0] != "find Queen" {
		t.Fatalf("artist %v, calls %v", a, db.calls)
	}
	if a := m.Artist("Nobody Known"); a["mbid"] != "" || a["name"] != "Nobody Known" {
		t.Fatalf("unknown artist %v", a)
	}

	off := &fakeArtists{offline: true}
	m2, _, _ := newTestMusic(off)
	if a := m2.Artist("Queen"); a["name"] != "Queen" || a["mbid"] != "" {
		t.Fatalf("offline artist %v", a)
	}
	if a := m2.Album("nope"); len(a["artists"].([]any)) != 0 {
		t.Fatalf("album of no disc %v", a)
	}
}

func TestAlbumOfADVDIsEmpty(t *testing.T) {
	m, _, _ := newTestMusic(&fakeArtists{}, &domain.Disc{ID: "d1", Kind: "dvd", Title: "Film"})
	if a := m.Album("d1"); a["about"] != "" {
		t.Fatalf("a DVD's album %v", a)
	}
}

type fakeLyrics struct {
	asked   []string
	offline bool
}

func (f *fakeLyrics) Lyrics(artist, title, album string, seconds float64) (*ports.Lyrics, error) {
	f.asked = append(f.asked, artist+"|"+title+"|"+album)
	if f.offline {
		return nil, errors.New("offline")
	}
	if title == "Silent" {
		return nil, nil
	}
	return &ports.Lyrics{Plain: "la la", Synced: []ports.LyricLine{{Time: 1.5, Text: "la la"}}}, nil
}

func TestLyricsOfATrack(t *testing.T) {
	length := 200.0
	cd := &domain.Disc{ID: "c1", Kind: "cd", Title: "Album", Artist: "Band", Tracks: []domain.Span{
		{N: 1, Title: "Song", Length: &length}, {N: 2, Title: "Silent", Artist: "Guest"}}}
	m, _, _ := newTestMusic(&fakeArtists{}, cd)
	src := &fakeLyrics{}
	m.UseLyrics(src)
	l, err := m.Lyrics(cd, 1, "Album")
	if err != nil || l["plain"] != "la la" || len(l["synced"].([]any)) != 1 {
		t.Fatalf("lyrics %v %v", l, err)
	}
	if src.asked[0] != "Band|Song|Album" {
		t.Errorf("asked %v", src.asked)
	}
	if _, err := m.Lyrics(cd, 2, "Album"); err != errNoLyrics || src.asked[1] != "Guest|Silent|Album" {
		t.Errorf("a track with none: %v, asked %v", err, src.asked)
	}
	m.Lyrics(cd, 1, "Album")
	m.Lyrics(cd, 2, "Album")
	if len(src.asked) != 2 {
		t.Errorf("kept answers ask again: %v", src.asked)
	}
	m.Lyrics(cd, 1, "Album (edited)")
	if len(src.asked) != 3 {
		t.Errorf("an edited album asks again: %v", src.asked)
	}
	src.offline = true
	if l, err := m.Lyrics(cd, 1, "Album (edited)"); err != nil || l["plain"] != "la la" {
		t.Errorf("offline, kept: %v %v", l, err)
	}
	if _, err := m.Lyrics(cd, 1, "Another"); err != errLyricsDown {
		t.Errorf("offline, nothing kept: %v", err)
	}
	if _, err := m.Lyrics(cd, 9, "Album"); err != errNoLyrics {
		t.Errorf("no such track: %v", err)
	}
}
