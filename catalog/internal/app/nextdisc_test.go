package app

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// endPlayer reports the status it is given, counts the times it was told to pause or play, and keeps the title
// it was told to jump to.
type endPlayer struct {
	ports.Player
	st      map[string]any
	toggles int
	title   int64
}

func (p *endPlayer) SetTitle(n int64) error { p.title = n; return nil }
func (p *endPlayer) Title() (int64, error)  { return p.title, nil }
func (p *endPlayer) SeekTo(int64) error     { return nil }
func (p *endPlayer) SetChapter(int64) error { return nil }

func (p *endPlayer) Status() (map[string]any, error) { return p.st, nil }
func (p *endPlayer) Playback(bool) (map[string]any, error) {
	return map[string]any{"state": p.st["state"], "time": int64(0)}, nil
}
func (p *endPlayer) Pause() error { p.toggles++; return nil }
func (p *endPlayer) Play() error  { return p.Pause() }

func TestNextDiscPlaysByItself(t *testing.T) {
	disc := func(id, title string, libs ...string) *domain.Disc {
		return &domain.Disc{ID: id, FP: "fp-" + id, Kind: "dvd", Title: title, Path: "/m/" + id + ".iso",
			State: "/m/" + id + ".iso", Libraries: libs}
	}
	s2d1 := disc("a", "Friends S02 D1", "TV")
	s2d2 := disc("b", "Friends S02 D2", "TV")
	s3d1 := disc("c", "Friends S03 D1", "TV")
	elsewhere := disc("d", "Friends S03 D2", "Other")
	film := disc("f", "Heat", "TV")
	tv := func() map[string]any {
		return map[string]any{"tmdb_kind": "tv", "tmdb_id": json.Number("1668")}
	}
	meta := &memMeta{m: map[string]map[string]any{"a": tv(), "b": tv(), "c": tv(), "d": tv(),
		"f": {"tmdb_kind": "movie", "tmdb_id": json.Number("949")}}}
	cat := NewCatalog(discsScanner{s2d1, s2d2, s3d1, elsewhere, film})
	cat.Get(true)
	lib := &memLib{lib: map[string]any{}}
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CreateUser(&domain.User{Name: "Ana", Admin: true}, "x"); err != nil { // user 1
		t.Fatal(err)
	}
	noKey := NewMetadata(func() MetadataConfig { return MetadataConfig{} }, nil, nil, meta, lib, &memCovers{}, cat)
	l := NewLibrary(lib, meta, db.UserDiscs(), &memCovers{}, cat, noKey)
	l.UseDVD(seriesDiscs{})

	for _, c := range []struct{ from, want *domain.Disc }{{s2d1, s2d2}, {s2d2, s3d1}, {s3d1, nil}, {film, nil}} {
		if got := l.NextDisc(c.from); got != c.want {
			t.Errorf("after %s: %v, want %v", c.from.Title, got, c.want)
		}
	}
	// the last episode (title 4), and the title that plays them all (1)
	if l.FirstPart(s2d2) != 2 {
		t.Errorf("the next disc starts at title %d", l.FirstPart(s2d2))
	}
	if parts := l.LastPart(s2d1); len(parts) != 2 || !parts[4] || !parts[1] {
		t.Errorf("last parts: %v", parts)
	}

	player := &endPlayer{}
	state := &memState{}
	p := NewPlayback(player, state, db.UserDiscs(), nil, noVideo{}, cat, l)
	auto := true
	p.UseDVDMenus(seriesDiscs{})
	p.UseAutoNext(func() bool { return auto })
	if _, err := p.Play(s2d1, false, nil, 1); err != nil {
		t.Fatal(err)
	}
	p.pending.Wait = false // the page started it
	poll := func(st map[string]any) {
		t.Helper()
		player.st = st
		if _, err := p.Status(); err != nil {
			t.Fatal(err)
		}
	}
	// the last episode near its end, then taken back: nothing yet
	poll(map[string]any{"state": "playing", "title": int64(4), "time": int64(1320), "length": int64(1340)})
	poll(map[string]any{"state": "playing", "title": int64(4), "time": int64(600), "length": int64(1340)})
	poll(map[string]any{"state": "playing", "title": int64(0), "time": int64(0), "length": int64(0)})
	if state.s != s2d1.State || db.UserDiscs().Watched(1)[s2d1.FP] {
		t.Fatal("ended without reaching the end")
	}
	// played to its end, the disc goes back to its menu: watched, and the next disc opens and starts by itself
	poll(map[string]any{"state": "playing", "title": int64(4), "time": int64(1320), "length": int64(1340)})
	poll(map[string]any{"state": "playing", "title": int64(0), "time": int64(3), "length": int64(30)})
	if !db.UserDiscs().Watched(1)[s2d1.FP] {
		t.Error("not marked watched")
	}
	if state.s != s2d2.State {
		t.Fatalf("opened %q, want the next disc", state.s)
	}
	poll(map[string]any{"state": "paused", "title": int64(1), "time": int64(0), "length": int64(30)})
	if player.toggles != 1 || player.title != 2 {
		t.Errorf("the next disc was started %d times, at title %d", player.toggles, player.title)
	}
	if st, _ := p.Status(); st["disc"] != s2d2.ID {
		t.Errorf("the status names %v", st["disc"])
	}

	// with autoplay off, the last disc only gets watched
	auto = false
	p.pending.Wait = false
	poll(map[string]any{"state": "playing", "title": int64(4), "time": int64(1330), "length": int64(1340)})
	poll(map[string]any{"state": "stopped", "title": int64(4), "time": int64(0), "length": int64(0)})
	if !db.UserDiscs().Watched(1)[s2d2.FP] || state.s != s2d2.State {
		t.Errorf("watched %v, open %q", db.UserDiscs().Watched(1)[s2d2.FP], state.s)
	}
}
