package app

import (
	"path/filepath"
	"slices"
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
func (m *memState) Has(o string) bool                            { return slices.Contains(m.opts, o) }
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
	s, catalog, _ := newSessionsOf(t, 2)
	return s, catalog
}

// newSessionsOf: count is how many sessions the settings offer, which the test may change.
func newSessionsOf(t *testing.T, n int) (*PlayerSessions, *Catalog, *int) {
	t.Helper()
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	catalog := NewCatalog(twoDiscs{})
	library := NewLibrary(db.Library(), noMeta{}, db.UserDiscs(), &memCovers{}, catalog, nil)
	count := &n
	return NewPlayerSessions(func() int { return *count }, func(int) *Playback {
		return NewPlayback(nil, &memState{}, db.UserDiscs(), nil, noVideo{}, catalog, library)
	}), catalog, count
}

func TestHowManySessions(t *testing.T) {
	s, catalog, count := newSessionsOf(t, 1)
	heat, ran := catalog.Get(false).Get("d1"), catalog.Get(false).Get("d2")
	ana := &domain.User{ID: 1, Name: "Ana"}
	bia := &domain.User{ID: 2, Name: "Bia"}

	if list := s.List(); len(list) != 1 || list[0].ID != "1" {
		t.Fatalf("one session in the settings: %+v", list)
	}
	if _, err := s.Start(heat, false, nil, ana, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(ran, false, nil, bia, nil); err == nil {
		t.Error("a second disc with one session")
	}
	// two in the settings: the second is made, and Bia plays in it
	*count = 2
	if out, err := s.Start(ran, false, nil, bia, nil); err != nil || out["session"] != "2" {
		t.Fatalf("Bia with two sessions: %v %v", out, err)
	}
	// back to one: the second plays on, listed, until it is stopped; then it is gone and offered to no one
	*count = 1
	if list := s.List(); len(list) != 2 {
		t.Errorf("one session in the settings, two playing: %+v", list)
	}
	if err := s.Stop("2"); err != nil {
		t.Fatal(err)
	}
	if list := s.List(); len(list) != 1 {
		t.Errorf("after stopping the second: %+v", list)
	}
	if _, err := s.Start(ran, false, nil, bia, nil); err == nil {
		t.Error("the second session was offered again")
	}
	// a number past the limits is brought within them
	*count = 0
	if list := s.List(); len(list) != 1 {
		t.Errorf("0 sessions: %+v", list)
	}
}

type twoDiscs struct{}

func (twoDiscs) Scan() *domain.Catalog {
	c := oneDisc{}.Scan()
	c.Put(&domain.Disc{ID: "d2", FP: "fp2", Kind: "dvd", Title: "Ran", State: "/media/dvd/Ran.iso", Path: "/media/dvd/Ran.iso"})
	return c
}

func TestPlayerSessions(t *testing.T) {
	s, catalog := newSessions(t)
	heat, ran := catalog.Get(false).Get("d1"), catalog.Get(false).Get("d2")
	ana := &domain.User{ID: 1, Name: "Ana"}
	bia := &domain.User{ID: 2, Name: "Bia"}
	cris := &domain.User{ID: 3, Name: "Cris"}
	anaTV := &domain.Session{ID: 7, Kind: domain.SessionApp, Name: "Living room TV"}
	biaPhone := &domain.Session{ID: 8, Kind: domain.SessionApp, Name: "Phone"}

	list := s.List()
	if len(list) != 2 || list[0].ID != "1" || list[1].ID != "2" || list[0].Disc != nil || list[0].OpenedBy != nil {
		t.Fatalf("the sessions while idle: %+v", list)
	}
	if _, err := s.Get("3"); err == nil {
		t.Error("an unknown session was found")
	}
	if _, err := s.Play("3", heat, false, nil, ana, anaTV); err == nil {
		t.Error("a disc played in an unknown session")
	}

	// Ana starts a disc on her TV: the first session; Bia another on her phone: the second
	out, err := s.Start(heat, false, nil, ana, anaTV)
	if err != nil || out["session"] != "1" || out["player_url"] != "/player?session=1" {
		t.Fatalf("Ana playing: %v %v", out, err)
	}
	if out, err := s.Start(ran, false, nil, bia, biaPhone); err != nil || out["session"] != "2" {
		t.Fatalf("Bia playing: %v %v", out, err)
	}
	// every session plays: Cris cannot start one; Ana's TV plays the next disc in its own
	if _, err := s.Start(ran, false, nil, cris, nil); err == nil || !strings.Contains(err.Error(), "Every session") {
		t.Errorf("a third disc while two play: %v", err)
	}
	if out, err := s.Start(ran, false, nil, ana, anaTV); err != nil || out["session"] != "1" {
		t.Errorf("Ana's next disc: %v %v", out, err)
	}
	if d := s.OpenedBy(ana.ID); d == nil || d.ID != "d2" {
		t.Errorf("what Ana has open: %+v", d)
	}
	if d := s.OpenedBy(cris.ID); d != nil {
		t.Errorf("what Cris has open: %+v", d)
	}

	s.Watching("1", ana, anaTV)
	time.Sleep(2 * time.Millisecond)
	s.Watching("1", bia, nil) // a media token: no login
	s.Watching("1", ana, anaTV)
	s.Watching("2", bia, biaPhone)
	got, err := s.Get("1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Disc == nil || got.Disc.ID != "d2" || got.OpenedBy == nil || got.OpenedBy.UserName != "Ana" {
		t.Fatalf("the session playing: %+v", got)
	}
	if len(got.Viewers) != 2 || got.Viewers[0].Device.Name != "Living room TV" || got.Viewers[1].UserName != "Bia" {
		t.Fatalf("the viewers: %+v", got.Viewers)
	}
	if got, _ := s.Get("2"); len(got.Viewers) != 1 || got.Viewers[0].Device.Name != "Phone" {
		t.Errorf("the second session's viewers: %+v", got.Viewers)
	}

	// a viewer that stopped asking is gone after ViewerTimeout
	s.mu.Lock()
	s.list[0].viewers[7].seen = time.Now().Add(-ViewerTimeout - time.Second)
	s.mu.Unlock()
	if got, _ := s.Get("1"); len(got.Viewers) != 1 || got.Viewers[0].UserName != "Bia" {
		t.Errorf("the viewers after Ana's TV stopped asking: %+v", got.Viewers)
	}

	// stopping leaves a session idle, and Cris can start a disc in it
	if err := s.Stop("1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get("1"); got.Disc != nil || got.OpenedBy != nil || len(got.Viewers) != 0 {
		t.Errorf("the session after Stop: %+v", got)
	}
	if out, err := s.Start(heat, false, nil, cris, nil); err != nil || out["session"] != "1" {
		t.Errorf("Cris playing after Ana stopped: %v %v", out, err)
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

	if _, err := s.Play("1", d, false, &StartAt{Title: 1, Chapter: 2}, ana, nil); err == nil {
		t.Error("a chapter was opened without the disc's IFO files")
	}
	s.list[0].playback.UseDVDMenus(oneLayout{})
	for _, bad := range []StartAt{{Title: 4}, {Title: 1, Chapter: 4}, {Title: 0}} {
		if _, err := s.Play("1", d, false, &bad, ana, nil); err == nil {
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
		if _, err := s.Play("1", d, true, &c.at, ana, nil); err != nil {
			t.Fatal(err)
		}
		if _, res, _ := s.list[0].playback.pendingFor(d); res == nil || *res != c.want {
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
	library := NewLibrary(db.Library(), noMeta{}, db.UserDiscs(), &memCovers{}, catalog, nil)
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

// A Blu-ray opened as it is keeps its menus, and no place in it; at a title it has none, and is resumed there.
func TestBlurayAtATitle(t *testing.T) {
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CreateUser(&domain.User{Name: "Ana", Admin: true}, "x"); err != nil { // user 1
		t.Fatal(err)
	}
	catalog := NewCatalog(oneDisc{})
	library := NewLibrary(db.Library(), noMeta{}, db.UserDiscs(), &memCovers{}, catalog, nil)
	p := NewPlayback(nil, &memState{}, db.UserDiscs(), nil, noVideo{}, catalog, library)
	d := &domain.Disc{ID: "b1", FP: "fpb", Kind: "dvd", Format: "bluray", Title: "Glee", State: "bluray:/media/g.iso", Path: "/media/g.iso"}
	p.UseDVDMenus(oneLayout{})

	if _, err := p.Play(d, false, nil, 1); err != nil {
		t.Fatal(err)
	}
	p.pending.set = false
	p.rememberPosition(d, int64(900), int64(3441), int64(1))
	if p.state.Has(noMenus) || len(p.resume.Resume(1, "fpb")) != 0 {
		t.Error("opened as it is: without its menus, or its position was kept")
	}

	if _, err := p.Play(d, false, &StartAt{Title: 1, Chapter: 2}, 1); err != nil {
		t.Fatal(err)
	}
	if !p.state.Has(noMenus) || !p.state.Has("title=1") || !p.state.Has("chapter=2") {
		t.Error("at a title: with its menus, or not there")
	}
	p.pending.set = false
	p.rememberPosition(d, int64(900), int64(3441), int64(1))
	if len(p.resume.Resume(1, "fpb")) == 0 {
		t.Fatal("at a title: its position was not kept")
	}

	if _, err := p.Play(d, true, nil, 1); err != nil {
		t.Fatal(err)
	}
	if _, res, _ := p.pendingFor(d); !p.state.Has("title=1") || !p.state.Has("start=895") || res == nil || res.Title != 1 {
		t.Errorf("resumed at %+v", res)
	}
}

// A Blu-ray has the languages its viewer chose, with its menus or at a title; its tracks go by their PIDs, and its
// openings and credits only without its menus.
type blurayPlayer struct {
	ports.Player
	length int64
	title  int64
}

func (b *blurayPlayer) Title() (int64, error)   { return b.title, nil }
func (b *blurayPlayer) Length() (any, error)    { return b.length, nil }
func (b *blurayPlayer) SetAudio(int64) error    { return nil }
func (b *blurayPlayer) SetSubtitle(int64) error { return nil }
func (b *blurayPlayer) SetTitle(n int64) error  { b.title = n; return nil }
func (b *blurayPlayer) Status() (map[string]any, error) {
	return map[string]any{"state": "playing", "title": b.title, "length": b.length, "time": int64(0)}, nil
}

type blurayLayout struct{}

func (blurayLayout) Layout(string) (*domain.DVDLayout, error) {
	set := func(lang string) domain.DVDSet {
		return domain.DVDSet{Audio: []domain.DVDAudio{{Lang: "en", PID: 4352}, {Lang: "pt", PID: 4353}},
			Subtitles: []domain.DVDSubtitle{{Lang: lang, PID: 4608}}}
	}
	return &domain.DVDLayout{Bluray: true,
		Titles: []domain.DVDTitle{{N: 1, Set: 1, Duration: 2885, Chapters: []float64{0}}, {N: 2, Set: 2, Duration: 2656, Chapters: []float64{0}},
			{N: 3, Set: 3, Duration: 2656.4, Chapters: []float64{0}}},
		Sets: map[int]domain.DVDSet{1: set("pt"), 2: set("es"), 3: set("fr")}}, nil
}

func TestBlurayLanguagesAndSkip(t *testing.T) {
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CreateUser(&domain.User{Name: "Ana", Admin: true}, "x"); err != nil { // user 1
		t.Fatal(err)
	}
	catalog, state := NewCatalog(oneDisc{}), &memState{}
	library := NewLibrary(db.Library(), noMeta{}, db.UserDiscs(), &memCovers{}, catalog, nil)
	player := &blurayPlayer{length: 2885, title: 1}
	p := NewPlayback(player, state, db.UserDiscs(), nil, noVideo{}, catalog, library)
	p.UseDVDMenus(blurayLayout{})
	p.UseSegments(func(string, int) (domain.Segment, bool) { return domain.Segment{Credits: 2800, Next: 2}, true })
	d := &domain.Disc{ID: "b1", FP: "fpb", Kind: "dvd", Format: "bluray", Title: "Glee", State: "bluray:/media/g.iso", Path: "/media/g.iso"}

	if err := library.SetLangs(d, 1, domain.DiscLangs{Audio: "pt", Subtitles: domain.SubtitlesOff}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Play(d, false, nil, 1); err != nil {
		t.Fatal(err)
	}
	if strings.Join(state.opts, " ") != "audio-language=pt sub-language=none" {
		t.Errorf("with its menus, opened with %q", state.opts)
	}
	p.rememberLang(d, false, 4608) // the title of that length
	if got := p.resume.Langs(1, "fpb").Subtitles; got != "pt" {
		t.Errorf("with its menus, kept %q", got)
	}
	player.length = 2656 // two titles of that length, in different languages
	p.rememberLang(d, false, 4608)
	if got := p.resume.Langs(1, "fpb").Subtitles; got != "pt" {
		t.Errorf("kept %q for a title it cannot tell", got)
	}
	if err := p.skipPart(d, "credits"); err == nil {
		t.Error("skipped the credits of a title it cannot tell")
	}

	if _, err := p.Play(d, false, &StartAt{Title: 2}, 1); err != nil {
		t.Fatal(err)
	}
	if !state.Has("audio-language=pt") || !state.Has("sub-language=pt") || !state.Has(noMenus) || !state.Has("title=2") {
		t.Errorf("at a title, opened with %q", state.opts)
	}
	player.title = 2
	p.rememberLang(d, false, 4608)
	p.rememberLang(d, true, 4352)
	if got := p.resume.Langs(1, "fpb"); got.Subtitles != "es" || got.Audio != "en" {
		t.Errorf("at a title, kept %+v", got)
	}
	player.title = 1
	if err := p.skipPart(d, "credits"); err != nil || player.title != 2 {
		t.Errorf("the credits led to title %d: %v", player.title, err)
	}
}

func TestClosingWhatNobodyWatches(t *testing.T) {
	s, catalog := newSessions(t)
	heat := catalog.Get(false).Get("d1")
	ana := &domain.User{ID: 1, Name: "Ana"}
	open := func() bool { got, _ := s.Get("1"); return got.Disc != nil }
	ago := func() { // the last time anyone was known to watch
		s.mu.Lock()
		s.list[0].watched = time.Now().Add(-time.Hour)
		s.mu.Unlock()
	}
	play := func() {
		t.Helper()
		if _, err := s.Play("1", heat, false, nil, ana, nil); err != nil {
			t.Fatal(err)
		}
	}

	play()
	s.CloseUnwatched(time.Minute)
	if !open() {
		t.Fatal("a disc just opened was closed")
	}
	ago()
	s.Watching("1", ana, nil)
	s.CloseUnwatched(time.Minute)
	if !open() {
		t.Fatal("a disc someone watches was closed")
	}

	// a page in the background asks for nothing, but its stream is connected; and a player that does not say
	p := s.list[0].playback
	watched, failed := true, error(nil)
	p.UseAudience(func() (bool, error) { return watched, failed })
	ago()
	s.CloseUnwatched(time.Minute)
	if !open() {
		t.Fatal("a disc playing to a page in the background was closed")
	}
	watched, failed = false, NoSuchSession()
	ago()
	s.CloseUnwatched(time.Minute)
	if !open() {
		t.Fatal("a disc was closed without knowing who watches")
	}

	failed = nil
	s.CloseUnwatched(time.Minute)
	if got, _ := s.Get("1"); got.Disc != nil || got.OpenedBy != nil {
		t.Fatalf("a disc nobody watches stays open: %+v", got)
	}

	// open since before the server restarted: it counts from when it is first seen
	if err := p.state.Write(heat.State); err != nil {
		t.Fatal(err)
	}
	s.CloseUnwatched(time.Minute)
	if !open() {
		t.Fatal("a disc open since before a restart was closed at once")
	}
	ago()
	s.CloseUnwatched(time.Minute)
	if open() {
		t.Fatal("a disc open since before a restart was never closed")
	}
}
