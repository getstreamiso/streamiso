package httpapi

import (
	"path/filepath"
	"strings"
	"sync/atomic"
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

func (sessPlayer) SetVolume(int64) error { return nil }

// A state in memory. Timers write it while a test reads it.
type sessState struct{ s atomic.Value }

func (m *sessState) Read() string                                 { s, _ := m.s.Load().(string); return s }
func (m *sessState) Write(s string, _ ...string) error            { m.s.Store(s); return nil }
func (m *sessState) Has(string) bool                              { return false }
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
	s.catalog = app.NewCatalog(sessDiscs{})
	s.library = app.NewLibrary(db.Library(), sessMeta{}, db.UserDiscs(), sessCovers{}, s.catalog, nil)
	s.sessions = app.NewPlayerSessions(func() int { return 2 }, func(int) *app.Playback {
		return app.NewPlayback(sessPlayer{}, &sessState{}, db.UserDiscs(), sessCovers{}, sessVideo{}, s.catalog, s.library)
	})
	s.library.UsePlaying(s.sessions.OpenedBy)
	h := s.Handler()
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")
	call(h, "POST", "/api/users", `{"username":"Bia","name":"Bia","password":"pass1-longer"}`, admin)
	_, body, _ := callApp(h, "POST", "/api/auth/token", `{"username":"bia","name":"bia","password":"pass1-longer","device":"Living room TV"}`, "null", "", "")
	tv := field(t, body, "token").(string)

	body = mustGet(t, h, "/api/sessions", admin)
	if field(t, body, "sessions", "0", "id") != "1" || field(t, body, "sessions", "1", "id") != "2" ||
		field(t, body, "sessions", "0", "disc") != nil {
		t.Fatalf("the sessions while idle: %s", body)
	}
	if code, body, _ := call(h, "GET", "/api/sessions/3", "", admin); code != 404 || !strings.Contains(body, "no_such_session") {
		t.Errorf("an unknown session: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/sessions/3/play/d1", "{}", admin); code != 404 || !strings.Contains(body, "no_such_session") {
		t.Errorf("playing in an unknown session: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/sessions/1/command", `{"action":"pause"}`, admin); code != 409 || !strings.Contains(body, "nothing_playing") {
		t.Errorf("a command with nothing open: %d %s", code, body)
	}

	// Ana opens a disc: the first session; the TV (Bia's) and Ana's browser watch it
	if code, body, _ := call(h, "POST", "/api/play/d1", "{}", admin); code != 200 || field(t, body, "title") == nil ||
		field(t, body, "session") != "1" || field(t, body, "player_url") != "/player?session=1" {
		t.Fatalf("playing: %d %s", code, body)
	}
	if code, body, _ := callApp(h, "GET", "/api/sessions/1/status", "", "null", tv, ""); code != 200 || field(t, body, "state") != "playing" {
		t.Fatalf("the TV asking for the state: %d %s", code, body)
	}
	mustGet(t, h, "/api/sessions/1/status", admin)
	body = mustGet(t, h, "/api/sessions/1", admin)
	if field(t, body, "disc", "id") != "d1" || field(t, body, "opened_by", "user", "name") != "Ana" ||
		field(t, body, "player", "id") != "d1" || !strings.Contains(field(t, body, "player", "url").(string), ":8081/1/?") {
		t.Errorf("the session playing: %s", body)
	}
	call(h, "PUT", "/api/users/2", `{"all_libraries":false,"libraries":[]}`, admin)
	if _, list, _ := callApp(h, "GET", "/api/sessions", "", "null", tv, ""); field(t, list, "sessions", "0", "busy") != true ||
		field(t, list, "sessions", "0", "disc") != nil || strings.Contains(list, "Ana") {
		t.Errorf("someone who may not see the disc sees: %s", list)
	}
	call(h, "PUT", "/api/users/2", `{"all_libraries":true}`, admin)
	// the list shows a session to who opened it, and to the others only while watching together is on
	disc := func(token, query string) any {
		_, list, _ := callApp(h, "GET", "/api/sessions"+query, "", "null", token, "")
		if token == admin {
			list = mustGet(t, h, "/api/sessions"+query, admin)
		}
		if field(t, list, "sessions", "0", "busy") != true {
			t.Errorf("the session is busy for everyone: %s", list)
		}
		return field(t, list, "sessions", "0", "disc")
	}
	if disc(admin, "") == nil || disc(tv, "") != nil || disc(tv, "?all=1") != nil {
		t.Error("Ana's session, not together, is for her alone")
	}
	call(h, "PUT", "/api/sessions/1/together", `{"on":true}`, admin)
	if disc(admin, "") == nil || disc(tv, "") == nil {
		t.Error("watching together, Ana's session is for everyone")
	}
	call(h, "PUT", "/api/sessions/1/together", `{"on":false}`, admin)
	if disc(tv, "") != nil {
		t.Error("watching together off again, Ana's session is hers")
	}
	// Bia's: the administrator sees it in the dashboard only
	callApp(h, "POST", "/api/sessions/2/play/d1", "{}", "null", tv, "")
	if list := mustGet(t, h, "/api/sessions", admin); field(t, list, "sessions", "1", "disc") != nil || field(t, list, "sessions", "1", "busy") != true {
		t.Errorf("Bia's session in Ana's list: %s", list)
	}
	if list := mustGet(t, h, "/api/sessions?all=1", admin); field(t, list, "sessions", "1", "opened_by", "user", "name") != "Bia" {
		t.Errorf("Bia's session in the dashboard: %s", list)
	}
	callApp(h, "POST", "/api/sessions/2/stop", "", "null", tv, "")
	viewers := field(t, body, "viewers").([]any)
	if len(viewers) != 2 || field(t, body, "viewers", "0", "user", "name") != "Bia" ||
		field(t, body, "viewers", "0", "device", "name") != "Living room TV" || field(t, body, "viewers", "1", "user", "name") != "Ana" {
		t.Errorf("the viewers: %s", body)
	}

	// an account that does not see the disc does not see the session playing it either
	_, made, _ := call(h, "POST", "/api/users", `{"username":"Kim","name":"Kim","password":"pass3-longer","kids":true}`, admin)
	_, _, kim := call(h, "POST", "/api/auth/login", `{"username":"kim","password":"pass3-longer"}`, "")
	if kim == "" {
		t.Fatalf("the Kids account: %s", made)
	}
	for _, c := range [][2]string{{"GET", ""}, {"GET", "/status"}, {"GET", "/group"}, {"GET", "/hls/index.m3u8"},
		{"POST", "/hls"}, {"POST", "/command"}, {"POST", "/chat"}, {"PUT", "/control"}, {"PUT", "/together"}} {
		if code, body, _ := call(h, c[0], "/api/sessions/1"+c[1], "{}", kim); code != 404 || !strings.Contains(body, "no_such_session") {
			t.Errorf("%s %s of a disc not for the user: %d %s", c[0], c[1], code, body)
		}
	}

	// what the splash screen shows
	if field(t, body, "player", "name") != "Heat" || field(t, body, "player", "year") != 1995.0 ||
		field(t, body, "player", "cover") != "/api/cover/d1?v=3" || field(t, body, "player", "cover_fill") != true {
		t.Errorf("the splash screen's fields: %s", body)
	}

	// the TV starts another disc: the second session, its stream page under /2/; then neither has room
	if code, body, _ := callApp(h, "POST", "/api/play/d1", "{}", "null", tv, ""); code != 200 || field(t, body, "session") != "2" {
		t.Fatalf("the TV playing: %d %s", code, body)
	}
	if body := mustGet(t, h, "/api/sessions/2", admin); !strings.Contains(field(t, body, "player", "url").(string), ":8081/2/?") {
		t.Errorf("the second session's stream page: %s", body)
	}
	_, body, _ = call(h, "POST", "/api/users", `{"username":"Cris","name":"Cris","password":"pass2-longer"}`, admin)
	_, body, _ = callApp(h, "POST", "/api/auth/token", `{"username":"cris","name":"cris","password":"pass2-longer","device":"Tablet"}`, "null", "", "")
	cris := field(t, body, "token").(string)
	if code, body, _ := callApp(h, "POST", "/api/play/d1", "{}", "null", cris, ""); code != 409 || !strings.Contains(body, "no_free_session") {
		t.Errorf("a third disc: %d %s", code, body)
	}
	if code, body, _ := callApp(h, "POST", "/api/sessions/2/stop", "{}", "null", tv, ""); code != 200 {
		t.Fatalf("stopping: %d %s", code, body)
	}
	if body := mustGet(t, h, "/api/sessions/2", admin); field(t, body, "disc") != nil || field(t, body, "opened_by") != nil {
		t.Errorf("the session after stopping: %s", body)
	}
	if code, body, _ := callApp(h, "POST", "/api/play/d1", "{}", "null", cris, ""); code != 200 || field(t, body, "session") != "2" {
		t.Errorf("a disc once the second session is free: %d %s", code, body)
	}
}
