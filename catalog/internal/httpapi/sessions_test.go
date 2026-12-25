package httpapi

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/app"
	"streamiso/internal/config"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// A player that plays whatever it is told to, at 10 s of 100.
type sessPlayer struct{ ports.Player }

func (sessPlayer) Status() (map[string]any, error) {
	return map[string]any{"state": "playing", "time": int64(10), "length": int64(100)}, nil
}

type sessState struct{ s string }

func (m *sessState) Read() string                                 { return m.s }
func (m *sessState) Write(s string, _ ...string) error            { m.s = s; return nil }
func (m *sessState) Signal(string) error                          { return nil }
func (m *sessState) BlurayTracks(string) (a, s []string, ok bool) { return nil, nil, false }

type sessVideo struct{}

func (sessVideo) Available() bool              { return false }
func (sessVideo) Start() error                 { return nil }
func (sessVideo) WaitReady(time.Duration) bool { return true }
func (sessVideo) Stop()                        {}
func (sessVideo) File(string) string           { return "" }

type sessMeta struct{}

func (sessMeta) Read(string) map[string]any         { return nil }
func (sessMeta) Store(string, map[string]any) error { return nil }
func (sessMeta) Has(string) bool                    { return false }

type sessCovers struct{ ports.Covers }

func (sessCovers) Version(*domain.Disc) int64 { return 3 }
func (sessCovers) Art(string, string) string  { return "" }

type sessDiscs struct{}

func (sessDiscs) Scan() *domain.Catalog {
	c := domain.NewCatalog()
	c.Put(&domain.Disc{ID: "d1", FP: "fp1", Kind: "dvd", Title: "Heat", Year: "1995", State: "/media/dvd/Heat.iso", Path: "/media/dvd/Heat.iso"})
	return c
}

func TestSessionsAPI(t *testing.T) {
	s := newAuthServer(t, config.Config{PlayerPort: "8081"})
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	state := &sessState{}
	s.catalog = app.NewCatalog(sessDiscs{})
	s.library = app.NewLibrary(db.Library(), sessMeta{}, db.UserDiscs(), sessCovers{}, state, s.catalog, nil)
	s.playback = app.NewPlayback(sessPlayer{}, state, db.UserDiscs(), sessCovers{}, sessVideo{}, s.catalog, s.library)
	s.sessions = app.NewPlayerSessions(s.playback)
	h := s.Handler()
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret"}`, "")
	call(h, "POST", "/api/users", `{"username":"Bia","name":"Bia","password":"pass1"}`, admin)
	_, body, _ := callApp(h, "POST", "/api/auth/token", `{"username":"bia","name":"bia","password":"pass1","device":"Living room TV"}`, "null", "", "")
	tv := field(t, body, "token").(string)

	body = mustGet(t, h, "/api/sessions", admin)
	if field(t, body, "sessions", "0", "id") != "main" || field(t, body, "sessions", "0", "disc") != nil {
		t.Fatalf("the sessions while idle: %s", body)
	}
	if code, body, _ := call(h, "GET", "/api/sessions/other", "", admin); code != 404 || !strings.Contains(body, "no_such_session") {
		t.Errorf("an unknown session: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/sessions/other/play/d1", "{}", admin); code != 404 || !strings.Contains(body, "no_such_session") {
		t.Errorf("playing in an unknown session: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/sessions/main/command", `{"action":"pause"}`, admin); code != 409 || !strings.Contains(body, "nothing_playing") {
		t.Errorf("a command with nothing open: %d %s", code, body)
	}

	// Ana opens a disc in the session; the TV (Bia's) and Ana's browser watch it
	if code, body, _ := call(h, "POST", "/api/sessions/main/play/d1", "{}", admin); code != 200 || field(t, body, "title") == nil {
		t.Fatalf("playing: %d %s", code, body)
	}
	if code, body, _ := callApp(h, "GET", "/api/sessions/main/status", "", "null", tv, ""); code != 200 || field(t, body, "state") != "playing" {
		t.Fatalf("the TV asking for the state: %d %s", code, body)
	}
	mustGet(t, h, "/api/player/status", admin) // the route of before counts too
	body = mustGet(t, h, "/api/sessions/main", admin)
	if field(t, body, "disc", "id") != "d1" || field(t, body, "opened_by", "user", "name") != "Ana" ||
		field(t, body, "player", "id") != "d1" || field(t, body, "player", "url") == nil {
		t.Errorf("the session playing: %s", body)
	}
	viewers := field(t, body, "viewers").([]any)
	if len(viewers) != 2 || field(t, body, "viewers", "0", "user", "name") != "Bia" ||
		field(t, body, "viewers", "0", "device", "name") != "Living room TV" || field(t, body, "viewers", "1", "user", "name") != "Ana" {
		t.Errorf("the viewers: %s", body)
	}

	// what the splash screen shows
	if field(t, body, "player", "name") != "Heat" || field(t, body, "player", "year") != 1995.0 ||
		field(t, body, "player", "cover") != "/api/cover/d1?v=3" || field(t, body, "player", "cover_fill") != true {
		t.Errorf("the splash screen's fields: %s", body)
	}

	// the routes of before are the session "main"
	if body := mustGet(t, h, "/api/player", admin); field(t, body, "id") != "d1" {
		t.Errorf("GET /api/player: %s", body)
	}
	if code, body, _ := callApp(h, "POST", "/api/stop", "{}", "null", tv, ""); code != 200 {
		t.Fatalf("stopping with the route of before: %d %s", code, body)
	}
	if body := mustGet(t, h, "/api/sessions/main", admin); field(t, body, "disc") != nil || field(t, body, "opened_by") != nil {
		t.Errorf("the session after stopping: %s", body)
	}
}
