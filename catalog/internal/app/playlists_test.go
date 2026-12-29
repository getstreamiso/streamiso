package app

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// queuePlayer reports the status it is given (a CD's position too), and keeps the title and times it was told.
type queuePlayer struct {
	ports.Player
	mu      sync.Mutex
	st      map[string]any
	title   int64
	seeks   []int64
	toggles int
}

func (p *queuePlayer) SetTitle(n int64) error { p.mu.Lock(); p.title = n; p.mu.Unlock(); return nil }
func (p *queuePlayer) Title() (int64, error)  { p.mu.Lock(); defer p.mu.Unlock(); return p.title, nil }
func (p *queuePlayer) SetChapter(int64) error { return nil }
func (p *queuePlayer) SeekTo(t int64) error {
	p.mu.Lock()
	p.seeks = append(p.seeks, t)
	p.mu.Unlock()
	return nil
}
func (p *queuePlayer) Status() (map[string]any, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st, nil
}
func (p *queuePlayer) Playback(bool) (map[string]any, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return map[string]any{"state": p.st["state"], "time": p.st["time"]}, nil
}
func (p *queuePlayer) Pause() error { p.mu.Lock(); p.toggles++; p.mu.Unlock(); return nil }
func (p *queuePlayer) Play() error  { return p.Pause() }

type playlistsFixture struct {
	db       *sqlitestore.Store
	cat      *Catalog
	lib      *Library
	pl       *Playlists
	series   *domain.Disc
	film     *domain.Disc
	cd       *domain.Disc
	kidsOnly *domain.Disc
	ana, bia *domain.User
}

func newPlaylistsFixture(t *testing.T) *playlistsFixture {
	t.Helper()
	f := &playlistsFixture{}
	f.series = &domain.Disc{ID: "a", FP: "fa", Kind: "dvd", Title: "Friends S02 D1", Path: "/m/a.iso", State: "/m/a.iso", Libraries: []string{"TV"}}
	f.film = &domain.Disc{ID: "f", FP: "ff", Kind: "dvd", Title: "Heat", Path: "/m/f.iso", State: "/m/f.iso", Libraries: []string{"TV"}}
	end1, end2, end3 := 200.0, 400.0, 600.0
	l1, l2, l3 := 200.0, 200.0, 200.0
	f.cd = &domain.Disc{ID: "c", FP: "fc", Kind: "cd", Title: "Kind of Blue", Path: "/m/c.cue", State: "/m/c.cue", Raw: true,
		Libraries: []string{"Music"}, Tracks: []domain.Span{
			{N: 1, Title: "So What", Start: 0, End: &end1, Length: &l1},
			{N: 2, Title: "Freddie Freeloader", Start: 200, End: &end2, Length: &l2},
			{N: 3, Title: "Blue in Green", Start: 400, End: &end3, Length: &l3}}}
	f.kidsOnly = &domain.Disc{ID: "k", FP: "fk", Kind: "dvd", Title: "Ran", Path: "/m/k.iso", State: "/m/k.iso", Libraries: []string{"Films"}}
	season := []any{}
	for n := 1; n <= 8; n++ {
		season = append(season, map[string]any{"n": json.Number(itoa(n)), "name": "Episode " + itoa(n), "overview": "", "runtime": json.Number("22")})
	}
	meta := &memMeta{m: map[string]map[string]any{
		"a": {"tmdb_kind": "tv", "tmdb_id": json.Number("1668"), "episodes": season},
		"f": {"tmdb_kind": "movie", "tmdb_id": json.Number("949")}}}
	f.cat = NewCatalog(discsScanner{f.series, f.film, f.cd, f.kidsOnly})
	f.cat.Get(true)
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f.db = db
	f.ana = &domain.User{Username: "ana", Name: "Ana", Admin: true}
	f.bia = &domain.User{Username: "bia", Name: "Bia", Libraries: []string{"TV", "Music"}}
	for _, u := range []*domain.User{f.ana, f.bia} {
		if err := db.CreateUser(u, "x"); err != nil {
			t.Fatal(err)
		}
	}
	lib := &memLib{lib: map[string]any{}}
	noKey := NewMetadata(func() MetadataConfig { return MetadataConfig{} }, nil, nil, meta, lib, &memCovers{}, f.cat)
	f.lib = NewLibrary(lib, meta, db.UserDiscs(), &memCovers{}, f.cat, noKey)
	f.lib.UseDVD(seriesDiscs{})
	f.lib.UseLibraries(func() []domain.Library {
		return []domain.Library{{ID: "TV", Name: "TV"}, {ID: "Music", Name: "Music"}, {ID: "Films", Name: "Films"}}
	})
	f.pl = NewPlaylists(db, f.cat, f.lib)
	return f
}

func items(list ...map[string]any) []any {
	out := []any{}
	for _, m := range list {
		out = append(out, m)
	}
	return out
}

func code(err error) string {
	if f, ok := err.(*Failure); ok {
		return f.Code
	}
	return ""
}

func TestPlaylists(t *testing.T) {
	f := newPlaylistsFixture(t)
	ana, bia := f.ana, f.bia

	if _, err := f.pl.Create(ana, map[string]any{"name": "  "}); code(err) != "playlist_name_missing" {
		t.Errorf("no name: %v", err)
	}
	if _, err := f.pl.Create(ana, map[string]any{"name": strings.Repeat("x", 101)}); code(err) != "playlist_name_too_long" {
		t.Errorf("a long name: %v", err)
	}
	// the items are checked against their discs
	for _, bad := range []map[string]any{
		{"disc": "zz"},                          // no such disc
		{"disc": "a", "track": 1},               // a DVD has no tracks
		{"disc": "c", "track": 4},               // the CD has three
		{"disc": "c", "title": 1},               // a CD has no titles
		{"disc": "a", "chapter": 2},             // a chapter needs its title
		{"disc": "a", "title": 1.5},             // not a whole number
		{"disc": "a", "title": "two"},           // not a number
		{"disc": "a", "title": int64(-1)},       // out of range
		{"disc": "a", "title": 6},               // the disc has five
		{"disc": "a", "title": 2, "chapter": 3}, // that title has two chapters
	} {
		if _, err := f.pl.Create(ana, map[string]any{"name": "Bad", "items": items(bad)}); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	if _, err := f.pl.Create(ana, map[string]any{"name": "Bad", "items": "a"}); code(err) != "bad_playlist_items" {
		t.Errorf("items not a list: %v", err)
	}

	out, err := f.pl.Create(ana, map[string]any{"name": " Sunday   night ", "items": items(
		map[string]any{"disc": "a", "title": json.Number("3")},
		map[string]any{"disc": "c", "track": json.Number("2")},
		map[string]any{"disc": "f"})})
	if err != nil {
		t.Fatal(err)
	}
	id := out["id"].(int64)
	if out["name"] != "Sunday night" || out["count"] != 3 {
		t.Errorf("created: %v", out)
	}
	list := out["items"].([]any)
	ep, track, film := list[0].(map[string]any), list[1].(map[string]any), list[2].(map[string]any)
	if ep["episode"] != 2 || ep["name"] != "Episode 2" || ep["duration"] != int64(1300) || ep["disc_title"] == nil {
		t.Errorf("the episode: %v", ep)
	}
	if track["name"] != "Freddie Freeloader" || track["kind"] != "cd" || track["duration"] != int64(200) {
		t.Errorf("the track: %v", track)
	}
	if film["missing"] != false || film["name"] != nil || film["cover"] == nil {
		t.Errorf("the film: %v", film)
	}
	if covers := out["covers"].([]any); len(covers) != 3 {
		t.Errorf("covers: %v", covers)
	}

	// added at the end
	if out, err = f.pl.Add(ana, id, map[string]any{"disc": "c", "track": 3}); err != nil || out["count"] != 4 {
		t.Fatalf("added: %v %v", out, err)
	}
	if _, err := f.pl.Add(ana, id, map[string]any{"disc": "c", "track": 9}); err == nil {
		t.Error("added a track the CD does not have")
	}

	// nobody else sees it, not even to change it
	if _, err := f.pl.Get(bia, id); code(err) != "no_such_playlist" {
		t.Errorf("Bia got Ana's playlist: %v", err)
	}
	if _, err := f.pl.Update(bia, id, map[string]any{"name": "Mine"}); code(err) != "no_such_playlist" {
		t.Errorf("Bia renamed Ana's playlist: %v", err)
	}
	if err := f.pl.Delete(bia, id); code(err) != "no_such_playlist" {
		t.Errorf("Bia deleted Ana's playlist: %v", err)
	}
	if mine, _ := f.pl.List(bia); len(mine) != 0 {
		t.Errorf("Bia's playlists: %v", mine)
	}

	// renamed and reordered (the film first, the second track gone)
	out, err = f.pl.Update(ana, id, map[string]any{"name": "Weekend", "items": items(
		map[string]any{"disc": "f"}, map[string]any{"disc": "a", "title": 3}, map[string]any{"disc": "c", "track": 3})})
	if err != nil {
		t.Fatal(err)
	}
	if out["name"] != "Weekend" || out["count"] != 3 || out["items"].([]any)[0].(map[string]any)["disc"] != "f" {
		t.Errorf("updated: %v", out)
	}
	if all, _ := f.pl.List(ana); len(all) != 1 || all[0].(map[string]any)["name"] != "Weekend" || all[0].(map[string]any)["items"] != nil {
		t.Errorf("listed: %v", all)
	}

	// a disc that leaves the library is missing, kept in the playlist, and left out of what plays
	f.cat = NewCatalog(discsScanner{f.series, f.cd})
	f.cat.Get(true)
	f.pl.catalog = f.cat
	got, _ := f.pl.Get(ana, id)
	if it := got["items"].([]any)[0].(map[string]any); it["missing"] != true {
		t.Errorf("the film gone: %v", it)
	}
	if _, err := f.pl.Update(ana, id, map[string]any{"items": got["items"]}); err != nil {
		t.Errorf("a missing item given back: %v", err)
	}
	q, err := f.pl.Queue(ana, id, 0)
	if err != nil || len(q.Items) != 2 || q.Items[0].Pos != 1 || q.Name != "Weekend" {
		t.Fatalf("the queue: %+v %v", q, err)
	}
	if q, err := f.pl.Queue(ana, id, 2); err != nil || len(q.Items) != 1 || q.Items[0].Track != 3 {
		t.Errorf("from the third: %+v %v", q, err)
	}
	if _, err := f.pl.Queue(ana, id, 3); code(err) != "no_such_item" {
		t.Errorf("past the end: %v", err)
	}

	// a disc Bia may not see: not hers to add, nor to play
	bias, err := f.pl.Create(bia, map[string]any{"name": "Bia's"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pl.Add(bia, bias["id"].(int64), map[string]any{"disc": "k"}); code(err) != "no_such_disc" {
		t.Errorf("Bia added a disc she cannot see: %v", err)
	}
	if _, err := f.pl.Queue(bia, bias["id"].(int64), 0); code(err) != "playlist_empty" {
		t.Errorf("an empty playlist played: %v", err)
	}

	if err := f.pl.Delete(ana, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pl.Get(ana, id); code(err) != "no_such_playlist" {
		t.Errorf("deleted, still there: %v", err)
	}
}

func TestPlaylistPlays(t *testing.T) {
	f := newPlaylistsFixture(t)
	player := &queuePlayer{st: map[string]any{"state": "stopped"}}
	state := &memState{}
	p := NewPlayback(player, state, f.db.UserDiscs(), &memCovers{}, noVideo{}, f.cat, f.lib)
	p.UseDVDMenus(seriesDiscs{})
	p.UseAutoNext(func() bool { return true })

	created, err := f.pl.Create(f.ana, map[string]any{"name": "Mix", "items": items(
		map[string]any{"disc": "a", "title": 3},
		map[string]any{"disc": "a", "title": 2},
		map[string]any{"disc": "f"},
		map[string]any{"disc": "c", "track": 2},
		map[string]any{"disc": "c", "track": 3})})
	if err != nil {
		t.Fatal(err)
	}
	q, err := f.pl.Queue(f.ana, created["id"].(int64), 0)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.PlayQueue(q, f.ana.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pl := out["playlist"].(map[string]any); pl["index"] != 0 || pl["count"] != 5 || pl["name"] != "Mix" {
		t.Errorf("playing: %v", out)
	}
	if state.s != f.series.State || p.pending.Resume == nil || p.pending.Resume.Title != 3 {
		t.Fatalf("opened %q at %+v", state.s, p.pending.Resume)
	}
	p.pending.Wait = false // the page started it

	poll := func(st map[string]any) map[string]any {
		t.Helper()
		player.mu.Lock()
		player.st = st
		player.mu.Unlock()
		out, err := p.Status()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	index := func(want int) {
		t.Helper()
		for i := 0; i < 100; i++ {
			if q := p.queueView(); q != nil && q["index"] == want {
				p.qMu.Lock()
				busy := p.queue.busy
				p.qMu.Unlock()
				if !busy {
					return
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("the queue is at %v, want %d", p.queueView(), want)
	}

	// the first episode: seen, then the disc goes back to its menu; the next one is in the same disc: a jump
	if st := poll(map[string]any{"state": "playing", "title": int64(3), "time": int64(10), "length": int64(1300)}); st["playlist"] == nil {
		t.Errorf("the status has no playlist: %v", st)
	}
	poll(map[string]any{"state": "playing", "title": int64(0), "time": int64(1), "length": int64(30)})
	index(1)
	if player.title != 2 || state.s != f.series.State {
		t.Errorf("jumped to title %d, open %q", player.title, state.s)
	}
	// that one ends: the film opens in its place, at its main title, and starts by itself
	poll(map[string]any{"state": "playing", "title": int64(2), "time": int64(10), "length": int64(1320)})
	poll(map[string]any{"state": "playing", "title": int64(5), "time": int64(1), "length": int64(300)})
	index(2)
	if state.s != f.film.State || p.pending.Resume == nil || p.pending.Resume.Title != 1 {
		t.Fatalf("opened %q at %+v", state.s, p.pending.Resume)
	}
	poll(map[string]any{"state": "paused", "title": int64(1), "time": int64(0), "length": int64(3960)})
	if player.toggles != 1 {
		t.Errorf("the film was started %d times", player.toggles)
	}
	// the film to its end: watched, and the CD opens at its second track (not the season's next disc)
	poll(map[string]any{"state": "playing", "title": int64(1), "time": int64(3950), "length": int64(3960)})
	poll(map[string]any{"state": "playing", "title": int64(0), "time": int64(1), "length": int64(30)})
	if !f.db.UserDiscs().Watched(f.ana.ID)[f.film.FP] {
		t.Error("the film is not watched")
	}
	index(3)
	if state.s != f.cd.State {
		t.Fatalf("opened %q, want the CD", state.s)
	}
	// it starts by itself, at its second track
	poll(map[string]any{"state": "paused", "time": int64(0)})
	if player.toggles != 2 || len(player.seeks) == 0 || player.seeks[len(player.seeks)-1] != 200 {
		t.Errorf("the CD: started %d times, seeks %v", player.toggles, player.seeks)
	}
	// the track plays, then the next one begins: the next item, sought to its start
	poll(map[string]any{"state": "playing", "time": int64(250)})
	seeks := len(player.seeks)
	poll(map[string]any{"state": "playing", "time": int64(410)})
	index(4)
	if len(player.seeks) != seeks+1 || player.seeks[seeks] != 400 {
		t.Errorf("seeks: %v", player.seeks)
	}
	// the last track to the end of the CD: the playlist is over, the disc stays
	poll(map[string]any{"state": "playing", "time": int64(450)})
	if err := p.Command(map[string]any{"action": "playlist_next"}); code(err) != "playlist_edge" {
		t.Errorf("next past the last: %v", err)
	}
	poll(map[string]any{"state": "stopped", "time": int64(0)})
	for i := 0; i < 100 && p.queueView() != nil; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if p.queueView() != nil || state.s != f.cd.State {
		t.Errorf("after the last: %v, open %q", p.queueView(), state.s)
	}

	// another disc played by hand ends the playlist; so does stopping
	if _, err := p.PlayQueue(q, f.ana.ID); err != nil {
		t.Fatal(err)
	}
	p.pending.Wait = false
	if err := p.Command(map[string]any{"action": "playlist_next"}); err != nil {
		t.Fatal(err)
	}
	index(1)
	if err := p.Command(map[string]any{"action": "playlist_prev"}); err != nil {
		t.Fatal(err)
	}
	index(0)
	if _, err := p.Play(f.film, false, nil, f.ana.ID); err != nil || p.queueView() != nil {
		t.Errorf("played by hand: %v %v", p.queueView(), err)
	}
	if err := p.Command(map[string]any{"action": "playlist_next"}); code(err) != "no_playlist" {
		t.Errorf("next with no playlist: %v", err)
	}
	if _, err := p.PlayQueue(q, f.ana.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.Stop(); err != nil || p.queueView() != nil {
		t.Errorf("stopped: %v %v", p.queueView(), err)
	}
}
