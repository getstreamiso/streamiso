package app

// The artist and album pages: who an artist is (MusicBrainz: kind, where from, active years, genres) with the start
// of their Wikipedia article and its picture, and an album's artists and description. Each answer is kept for
// musicDays, so the pages show what was found also offline; without an answer they show the library's own
// albums and nothing more.

import (
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// musicDays is how long what MusicBrainz and Wikipedia say of an artist or album is kept.
const musicDays = 30

type Music struct {
	catalog *Catalog
	meta    ports.Metadata
	covers  ports.Covers
	db      ports.ArtistDB
	wiki    ports.Wiki
	lang    func() string // the details' language ("pt-BR"): the articles' first choice
	lyrics  ports.LyricsSource
	mu      sync.Mutex // one page's questions at a time: MusicBrainz takes about one a second
}

func NewMusic(catalog *Catalog, meta ports.Metadata, covers ports.Covers, db ports.ArtistDB, wiki ports.Wiki, lang func() string) *Music {
	return &Music{catalog: catalog, meta: meta, covers: covers, db: db, wiki: wiki, lang: lang}
}

// UseLyrics adds the songs' lyrics (LRCLIB).
func (m *Music) UseLyrics(l ports.LyricsSource) { m.lyrics = l }

var errNoLyrics = fail(404, "no_lyrics", "No lyrics found for this track")
var errLyricsDown = fail(502, "lyrics_unavailable", "The lyrics service does not answer, try again later")

// Lyrics are a CD track's words (n from 1), from LRCLIB, by the track's artist (else the CD's), its title, the
// album's shown title and its length; kept under "lyrics-<disc>-<n>" (a track with none for 7 days, then asked
// again), and asked again when the track's artist or title change.
func (m *Music) Lyrics(d *domain.Disc, n int, album string) (map[string]any, error) {
	var span *domain.Span
	for i := range d.Tracks {
		if d.Tracks[i].N == n {
			span = &d.Tracks[i]
		}
	}
	if d.Kind != "cd" || span == nil || span.Title == "" || m.lyrics == nil {
		return nil, errNoLyrics
	}
	artist := compat.FirstTruthy("", span.Artist, d.Artist).(string)
	asked := artist + "|" + span.Title + "|" + album
	key := "lyrics-" + d.ID + "-" + strconv.Itoa(n)
	old := m.kept(key)
	if old != nil && compat.Equal(old["asked"], asked) {
		days := musicDays
		if !compat.Truthy(old["found"]) {
			days = 7
		}
		if time.Since(time.Unix(compat.Int(old["checked"]), 0)) < time.Duration(days)*24*time.Hour {
			return lyricsView(old, n)
		}
	}
	seconds := 0.0
	if span.Length != nil {
		seconds = *span.Length
	}
	l, err := m.lyrics.Lyrics(artist, span.Title, album, seconds)
	if err != nil {
		if old != nil && compat.Equal(old["asked"], asked) {
			return lyricsView(old, n) // offline: what was kept
		}
		return nil, errLyricsDown
	}
	out := map[string]any{"asked": asked, "found": l != nil, "checked": now()}
	if l != nil {
		synced := []any{}
		for _, line := range l.Synced {
			synced = append(synced, map[string]any{"t": line.Time, "text": line.Text})
		}
		out["plain"], out["synced"], out["instrumental"] = l.Plain, synced, l.Instrumental
	}
	_ = m.meta.Store(key, out)
	return lyricsView(out, n)
}

func lyricsView(kept map[string]any, n int) (map[string]any, error) {
	if !compat.Truthy(kept["found"]) {
		return nil, errNoLyrics
	}
	synced := kept["synced"]
	if synced == nil {
		synced = []any{}
	}
	return map[string]any{"n": n, "plain": compat.FirstTruthy("", kept["plain"]), "synced": synced,
		"instrumental": compat.Truthy(kept["instrumental"]), "source": "LRCLIB"}, nil
}

// nameKey compares artists' names: lowered, letters and digits only, words apart by one space.
func nameKey(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}

// wikiLangs are the articles' languages, in order: the details' language, then English.
func wikiLangs(lang string) []string {
	first := strings.ToLower(strings.SplitN(lang, "-", 2)[0])
	if first == "" || first == "en" {
		return []string{"en"}
	}
	return []string{first, "en"}
}

// fresh tells whether a kept answer is recent enough, in the language asked.
func (m *Music) fresh(key string, langed bool) map[string]any {
	if !m.meta.Has(key) {
		return nil
	}
	old := m.meta.Read(key)
	if time.Since(time.Unix(compat.Int(old["checked"]), 0)) > musicDays*24*time.Hour {
		return nil
	}
	if langed && !compat.Equal(old["lang"], m.lang()) {
		return nil
	}
	return old
}

// kept is a kept answer however old: what to show when the services do not answer.
func (m *Music) kept(key string) map[string]any {
	if !m.meta.Has(key) {
		return nil
	}
	return m.meta.Read(key)
}

// summary is the article of a Wikidata entry in the details' language or English: its text, address and picture.
func (m *Music) summary(qid string) map[string]any {
	if qid == "" || m.wiki == nil {
		return map[string]any{}
	}
	s, err := m.wiki.Summary(qid, wikiLangs(m.lang()))
	if err != nil || s == nil {
		return map[string]any{}
	}
	return map[string]any{"about": s.Extract, "about_url": s.URL, "about_lang": s.Lang, "image": s.Image}
}

// album is what MusicBrainz and Wikipedia say of an album, kept under "album-<mbid>": {artists: [{mbid, name}],
// about, about_url, about_lang}. Nil when nothing is known.
func (m *Music) album(mbid string) map[string]any {
	if mbid == "" || m.db == nil {
		return nil
	}
	key := "album-" + mbid
	if old := m.fresh(key, true); old != nil {
		return old
	}
	info, err := m.db.AlbumInfo(mbid)
	if err != nil { // MusicBrainz turns away a request too close to another: once more, after its wait
		m.db.Pause()
		info, err = m.db.AlbumInfo(mbid)
	}
	if err != nil {
		return m.kept(key) // offline: what was kept
	}
	out := map[string]any{"artists": []any{}, "lang": m.lang(), "checked": now()}
	if info != nil {
		artists := []any{}
		for _, a := range info.Artists {
			artists = append(artists, map[string]any{"mbid": a.MBID, "name": a.Name})
		}
		out["artists"] = artists
		for k, v := range m.summary(info.Wikidata) {
			if k != "image" {
				out[k] = v
			}
		}
	}
	_ = m.meta.Store(key, out)
	return out
}

// Album is an album page's own part for a CD: its artists (with their MusicBrainz ids, for their pages) and its
// description from Wikipedia.
func (m *Music) Album(id string) map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]any{"artists": []any{}, "about": "", "about_url": ""}
	d := m.catalog.Disc(id)
	if d == nil || d.Kind != "cd" {
		return out
	}
	if d.Artist != "" {
		out["artists"] = []any{map[string]any{"name": d.Artist, "mbid": ""}}
	}
	a := m.album(compat.Str(compat.FirstTruthy("", m.meta.Read(d.ID)["mbid"])))
	if a == nil {
		return out
	}
	if list := objects(a["artists"]); len(list) > 0 {
		artists := []any{}
		for _, x := range list {
			artists = append(artists, map[string]any{"name": x["name"], "mbid": x["mbid"]})
		}
		out["artists"] = artists
	}
	out["about"] = compat.FirstTruthy("", a["about"])
	out["about_url"] = compat.FirstTruthy("", a["about_url"])
	return out
}

// artistID is the MusicBrainz id of the artist of that name: from the credit of an album of theirs in the library
// (the albums the details found), else a search by the name, kept under "artistname-<name>".
func (m *Music) artistID(name string) string {
	want := nameKey(name)
	if want == "" || m.db == nil {
		return ""
	}
	for _, d := range m.catalog.Current() {
		if d.Kind != "cd" || nameKey(d.Artist) != want {
			continue
		}
		mbid := compat.Str(compat.FirstTruthy("", m.meta.Read(d.ID)["mbid"]))
		if mbid == "" {
			continue
		}
		for _, x := range objects(m.kept("album-" + mbid)["artists"]) {
			if nameKey(compat.Str(x["name"])) == want {
				return compat.Str(x["mbid"])
			}
		}
	}
	key := "artistname-" + want
	if old := m.fresh(key, false); old != nil {
		return compat.Str(compat.FirstTruthy("", old["mbid"]))
	}
	id, err := m.db.FindArtist(name)
	if err != nil {
		m.db.Pause()
		id, err = m.db.FindArtist(name)
	}
	if err != nil {
		return compat.Str(compat.FirstTruthy("", m.kept(key)["mbid"]))
	}
	_ = m.meta.Store(key, map[string]any{"mbid": id, "checked": now()})
	m.db.Pause()
	return id
}

// artist is what MusicBrainz and Wikipedia say of an artist, kept under "artist-<mbid>". Nil when nothing is known.
func (m *Music) artist(mbid string) map[string]any {
	key := "artist-" + mbid
	if old := m.fresh(key, true); old != nil {
		return old
	}
	a, err := m.db.Artist(mbid)
	if err != nil {
		m.db.Pause()
		a, err = m.db.Artist(mbid)
	}
	if err != nil || a == nil {
		return m.kept(key)
	}
	genres := make([]any, len(a.Genres))
	for i, g := range a.Genres {
		genres[i] = g
	}
	out := map[string]any{"mbid": mbid, "name": a.Name, "type": a.Type, "area": a.Area, "begin_area": a.BeginArea,
		"begin": a.Begin, "end": a.End, "ended": a.Ended, "disambiguation": a.Disambiguation, "genres": genres,
		"lang": m.lang(), "checked": now()}
	for k, v := range m.summary(a.Wikidata) {
		out[k] = v
	}
	_ = m.meta.Store(key, out)
	return out
}

// Artist is an artist page's own part: who they are, with a photo's address when their article has a picture.
// Only the name when nothing is known of them (no match, or the services never answered).
func (m *Music) Artist(name string) map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	name = compat.Strip(name)
	out := map[string]any{"name": name, "mbid": "", "type": "", "area": "", "begin_area": "", "begin": "", "end": "",
		"ended": false, "disambiguation": "", "genres": []any{}, "about": "", "about_url": "", "photo": nil}
	mbid := m.artistID(name)
	if mbid == "" {
		return out
	}
	out["mbid"] = mbid
	a := m.artist(mbid)
	if a == nil {
		return out
	}
	for _, k := range []string{"type", "area", "begin_area", "begin", "end", "ended", "disambiguation", "genres", "about", "about_url"} {
		if v, ok := a[k]; ok && v != nil {
			out[k] = v
		}
	}
	if compat.Truthy(a["image"]) {
		out["photo"] = "/api/artist/" + mbid + "/photo"
	}
	return out
}

// ArtistGenres are an artist's genres on MusicBrainz, as kept by their page (nothing asked here: a radio adds them
// when they are known).
func (m *Music) ArtistGenres(name string) []string {
	want := nameKey(name)
	mbid := compat.Str(compat.FirstTruthy("", m.kept("artistname-" + want)["mbid"]))
	if mbid == "" {
		return nil
	}
	var out []string
	list, _ := m.kept("artist-" + mbid)["genres"].([]any)
	for _, g := range list {
		out = append(out, compat.Str(g))
	}
	return out
}

// ArtistPhoto is the file of an artist's picture, downloaded from Wikimedia the first time ("" when none).
func (m *Music) ArtistPhoto(mbid string) string {
	if !mbidOK(mbid) {
		return ""
	}
	if p := m.covers.Art("artist-"+mbid, "photo"); p != "" {
		return p
	}
	image := compat.Str(compat.FirstTruthy("", m.kept("artist-" + mbid)["image"]))
	if image == "" || m.wiki == nil {
		return ""
	}
	data, err := m.wiki.Image(image)
	if err != nil || m.covers.SaveArt("artist-"+mbid, "photo", data) != nil {
		return ""
	}
	return m.covers.Art("artist-"+mbid, "photo")
}

// mbidOK tells a MusicBrainz id (a UUID) from anything else.
func mbidOK(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if r != '-' {
				return false
			}
		case !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f'):
			return false
		}
	}
	return true
}
