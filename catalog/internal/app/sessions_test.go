package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

type memState struct {
	s    string
	opts []string
}

func (m *memState) Read() string                                 { return m.s }
func (m *memState) Write(s string, opts ...string) error         { m.s, m.opts = s, opts; return nil }
func (m *memState) Signal(string) error                          { return nil }
func (m *memState) BlurayTracks(string) (a, s []string, ok bool) { return nil, nil, false }
func (noVideo) Available() bool                                  { return false }
func (noVideo) Start() error                                     { return nil }
func (noVideo) WaitReady(time.Duration) bool                     { return true }
func (noVideo) Stop()                                            {}
func (noVideo) File(string) string                               { return "" }
func (noMeta) Read(string) map[string]any                        { return nil }
func (noMeta) Store(string, map[string]any) error                { return nil }
func (noMeta) Has(string) bool                                   { return false }
func (oneDisc) Scan() *domain.Catalog {
	c := domain.NewCatalog()
	c.Put(&domain.Disc{ID: "d1", FP: "fp1", Kind: "dvd", Title: "Heat", State: "/media/dvd/Heat.iso", Path: "/media/dvd/Heat.iso"})
	return c
}

type noVideo struct{}
type noMeta struct{}
type oneDisc struct{}

func newSessions(t *testing.T) (*PlayerSessions, *Catalog) {
	t.Helper()
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	state := &memState{}
	catalog := NewCatalog(oneDisc{})
	library := NewLibrary(db.Library(), noMeta{}, db.UserDiscs(), &memCovers{}, state, catalog, nil)
	return NewPlayerSessions(NewPlayback(nil, state, db.UserDiscs(), nil, noVideo{}, catalog, library)), catalog
}

func TestPlayerSessions(t *testing.T) {
	s, catalog := newSessions(t)
	ana := &domain.User{ID: 1, Name: "Ana"}
	bia := &domain.User{ID: 2, Name: "Bia"}

	list := s.List()
	if len(list) != 1 || list[0].ID != MainSession || list[0].Disc != nil || list[0].OpenedBy != nil {
		t.Fatalf("the sessions while idle: %+v", list)
	}
	if _, err := s.Get("other"); err == nil {
		t.Error("an unknown session was found")
	}
	if _, err := s.Play("other", catalog.Get(false).Get("d1"), false, nil, ana); err == nil {
		t.Error("a disc played in an unknown session")
	}

	if _, err := s.Play(MainSession, catalog.Get(false).Get("d1"), false, nil, ana); err != nil {
		t.Fatal(err)
	}
	s.Watching(ana, &domain.Session{ID: 7, Kind: domain.SessionApp, Name: "Living room TV"})
	time.Sleep(2 * time.Millisecond)
	s.Watching(bia, nil) // a media token: no login
	s.Watching(ana, &domain.Session{ID: 7, Kind: domain.SessionApp, Name: "Living room TV"})
	got, err := s.Get(MainSession)
	if err != nil {
		t.Fatal(err)
	}
	if got.Disc == nil || got.Disc.ID != "d1" || got.OpenedBy == nil || got.OpenedBy.UserName != "Ana" {
		t.Fatalf("the session playing: %+v", got)
	}
	if len(got.Viewers) != 2 || got.Viewers[0].Device.Name != "Living room TV" || got.Viewers[1].UserName != "Bia" {
		t.Fatalf("the viewers: %+v", got.Viewers)
	}

	// a viewer that stopped asking is gone after ViewerTimeout
	s.mu.Lock()
	s.viewers[7].seen = time.Now().Add(-ViewerTimeout - time.Second)
	s.mu.Unlock()
	if got, _ := s.Get(MainSession); len(got.Viewers) != 1 || got.Viewers[0].UserName != "Bia" {
		t.Errorf("the viewers after Ana's TV stopped asking: %+v", got.Viewers)
	}

	// Bia opens it again: she is the opener now; stopping leaves it idle
	if _, err := s.Play(MainSession, catalog.Get(false).Get("d1"), false, nil, bia); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(MainSession); got.OpenedBy.UserName != "Bia" {
		t.Errorf("the opener after Bia played: %+v", got.OpenedBy)
	}
	if err := s.Stop(MainSession); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(MainSession); got.Disc != nil || got.OpenedBy != nil || len(got.Viewers) != 0 {
		t.Errorf("the session after Stop: %+v", got)
	}
}

type oneLayout struct{}

func (oneLayout) Layout(string) (*domain.DVDLayout, error) {
	return &domain.DVDLayout{Titles: []domain.DVDTitle{
		{N: 1, Set: 1, Angles: 1, Duration: 3441.4, Chapters: []float64{0, 363.5, 794.6}},
		{N: 2, Set: 1, Angles: 1, Duration: 36.4, Chapters: []float64{0}},
		{N: 3, Set: 2, Angles: 1, Duration: 1167.1, Chapters: []float64{0, 0.4, 32.4}}, // begins with a stub
	}}, nil
}

func TestPlayingATitleAndChapter(t *testing.T) {
	s, catalog := newSessions(t)
	ana := &domain.User{ID: 1, Name: "Ana"}
	d := catalog.Get(false).Get("d1")

	if _, err := s.Play(MainSession, d, false, &StartAt{Title: 1, Chapter: 2}, ana); err == nil {
		t.Error("a chapter was opened without the disc's IFO files")
	}
	s.playback.UseDVDMenus(oneLayout{})
	for _, bad := range []StartAt{{Title: 4}, {Title: 1, Chapter: 4}, {Title: 0}} {
		if _, err := s.Play(MainSession, d, false, &bad, ana); err == nil {
			t.Errorf("%+v opened", bad)
		}
	}
	cases := []struct {
		at   StartAt
		want resumeAt
	}{
		{StartAt{Title: 1, Chapter: 3}, resumeAt{Title: 1, Chapter: 3, Time: 794, Asked: true}},
		{StartAt{Title: 2}, resumeAt{Title: 2, Time: 0, Asked: true}},
		{StartAt{Title: 3}, resumeAt{Title: 3, Chapter: 2, Time: 0, Asked: true}}, // past the stub (0.4 s, whole seconds)
		{StartAt{Title: 3, Chapter: 1}, resumeAt{Title: 3, Chapter: 2, Time: 0, Asked: true}},
		{StartAt{Title: 1, Chapter: 1}, resumeAt{Title: 1, Time: 0, Asked: true}},
	}
	for _, c := range cases {
		if _, err := s.Play(MainSession, d, true, &c.at, ana); err != nil {
			t.Fatal(err)
		}
		if _, res, _ := s.playback.pendingFor(d); res == nil || *res != c.want {
			t.Errorf("%+v opens at %+v, want %+v", c.at, res, c.want)
		}
	}
}

// A player that plays title 1 and takes any track.
type langPlayer struct{ ports.Player }

func (langPlayer) Title() (int64, error)   { return 1, nil }
func (langPlayer) SetAudio(int64) error    { return nil }
func (langPlayer) SetSubtitle(int64) error { return nil }

type langLayout struct{}

func (langLayout) Layout(string) (*domain.DVDLayout, error) {
	return &domain.DVDLayout{
		Titles: []domain.DVDTitle{{N: 1, Set: 1, Angles: 1, Duration: 3441.4, Chapters: []float64{0}}},
		Sets: map[int]domain.DVDSet{1: {
			Audio:     []domain.DVDAudio{{Codec: "AC-3", Lang: "en"}, {Codec: "AC-3", Lang: "es"}, {Codec: "AC-3", Lang: "pt"}},
			Subtitles: []domain.DVDSubtitle{{Lang: "en"}, {Lang: "pt"}},
		}},
	}, nil
}

func TestDiscLanguages(t *testing.T) {
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	state := &memState{}
	catalog := NewCatalog(oneDisc{})
	library := NewLibrary(db.Library(), noMeta{}, db.UserDiscs(), &memCovers{}, state, catalog, nil)
	p := NewPlayback(langPlayer{}, state, db.UserDiscs(), nil, noVideo{}, catalog, library)
	p.UseDVDMenus(langLayout{})
	d := catalog.Get(false).Get("d1")
	if err := db.CreateUser(&domain.User{Name: "Ana", Admin: true}, "x"); err != nil { // user 1
		t.Fatal(err)
	}

	// none chosen: the disc opens with the settings' languages (the player's own)
	if _, err := p.Play(d, false, nil, 1); err != nil {
		t.Fatal(err)
	}
	if state.s != d.State || len(state.opts) != 0 {
		t.Fatalf("opened %q with %q", state.s, state.opts)
	}
	if err := library.SetLangs(d, 1, domain.DiscLangs{Audio: "pt-br"}); err == nil {
		t.Error("a language that is not a code was kept")
	}
	if err := library.SetLangs(d, 1, domain.DiscLangs{Menu: "es", Subtitles: domain.SubtitlesOff}); err != nil {
		t.Fatal(err)
	}

	// choosing a track while it plays keeps its language for the disc, for the one who opened it
	if _, err := p.Play(d, false, nil, 1); err != nil {
		t.Fatal(err)
	}
	if strings.Join(state.opts, " ") != "menu-language=es sub-language=none" {
		t.Errorf("opened with %q", state.opts)
	}
	for _, c := range []map[string]any{{"action": "audio", "value": 0xBD82}, {"action": "subtitle", "value": 0xBD21}} {
		if err := p.Command(c); err != nil {
			t.Fatal(err)
		}
	}
	if got := db.UserDiscs().Langs(1, d.FP); got != (domain.DiscLangs{Menu: "es", Audio: "pt", Subtitles: "pt"}) {
		t.Errorf("kept %+v", got)
	}
	if err := p.Command(map[string]any{"action": "subtitle", "value": -1}); err != nil {
		t.Fatal(err)
	}
	if got := db.UserDiscs().Langs(1, d.FP); got.Subtitles != domain.SubtitlesOff {
		t.Errorf("subtitles turned off kept as %q", got.Subtitles)
	}
	if got := db.UserDiscs().Langs(2, d.FP); got != (domain.DiscLangs{}) {
		t.Errorf("another user's languages: %+v", got)
	}
	if _, err := p.Play(d, false, nil, 1); err != nil {
		t.Fatal(err)
	}
	if strings.Join(state.opts, " ") != "menu-language=es audio-language=pt sub-language=none" {
		t.Errorf("opened with %q", state.opts)
	}
}
