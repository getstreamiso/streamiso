package httpapi

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/app"
	"streamiso/internal/config"
)

// volumePlayer keeps the volumes it was given.
type volumePlayer struct {
	sessPlayer
	set *[]int64
}

func (p volumePlayer) SetVolume(v int64) error { *p.set = append(*p.set, v); return nil }

func TestWatchingTogether(t *testing.T) {
	s := newAuthServer(t, config.Config{PlayerPort: "8081"})
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s.catalog = app.NewCatalog(sessDiscs{})
	s.library = app.NewLibrary(db.Library(), sessMeta{}, db.UserDiscs(), sessCovers{}, s.catalog, nil)
	var volumes []int64
	s.sessions = app.NewPlayerSessions(func() int { return 2 }, func(int) *app.Playback {
		return app.NewPlayback(volumePlayer{set: &volumes}, &sessState{}, db.UserDiscs(), sessCovers{}, sessVideo{}, s.catalog, s.library)
	})
	h := s.Handler()
	_, _, ana := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")
	call(h, "POST", "/api/users", `{"username":"Bia","name":"Bia","password":"pass1-longer"}`, ana)
	_, body, _ := callApp(h, "POST", "/api/auth/token", `{"username":"bia","password":"pass1-longer","device":"Living room TV"}`, "null", "", "")
	bia := field(t, body, "token").(string)
	group := func(token, after string) string { // Bia's TV by its token, Ana's browser by its cookie
		t.Helper()
		code, body, _ := callApp(h, "GET", "/api/sessions/1/group?after="+after, "", "null", token, "")
		if token == ana {
			code, body, _ = call(h, "GET", "/api/sessions/1/group?after="+after, "", ana)
		}
		if code != 200 {
			t.Fatalf("the group: %d %s", code, body)
		}
		return body
	}
	as := func(token, method, path, payload string) (int, string) {
		code, body, _ := callApp(h, method, path, payload, "null", token, "")
		return code, body
	}

	if code, body, _ := call(h, "POST", "/api/play/d1", "{}", ana); code != 200 || field(t, body, "session") != "1" {
		t.Fatalf("playing: %d %s", code, body)
	}
	// off at first: only Ana controls it, nobody chats, and only she turns it on
	body = group(bia, "0")
	if field(t, body, "together") != false || field(t, body, "can_control") != false || field(t, body, "can_switch") != false {
		t.Errorf("the group, off: %s", body)
	}
	if code, body := as(bia, "POST", "/api/sessions/1/command", `{"action":"volume","value":20}`); code != 403 {
		t.Errorf("Bia's command, off: %d %s", code, body)
	}
	if code, body := as(bia, "POST", "/api/sessions/1/chat", `{"text":"oi"}`); code != 409 || !strings.Contains(body, "together_off") {
		t.Errorf("a message, off: %d %s", code, body)
	}
	if code, body := as(bia, "PUT", "/api/sessions/1/together", `{"on":true}`); code != 403 || !strings.Contains(body, "not_session_owner") {
		t.Errorf("Bia turning it on: %d %s", code, body)
	}
	volume := func() (int, string) {
		code, body, _ := call(h, "POST", "/api/sessions/1/command", `{"action":"volume","value":20}`, ana)
		return code, body
	}
	if code, body := volume(); code != 200 {
		t.Errorf("the session's volume, off: %d %s", code, body)
	}
	if code, body, _ := call(h, "PUT", "/api/sessions/1/together", `{"on":true}`, ana); code != 200 ||
		field(t, body, "together") != true || field(t, body, "can_switch") != true {
		t.Fatalf("Ana turning it on: %d %s", code, body)
	}
	// each device has its own volume then: the session's is whole, and nobody changes it
	if code, body := volume(); code != 409 || !strings.Contains(body, "volume_per_device") {
		t.Errorf("the session's volume, on: %d %s", code, body)
	}
	if !slices.Equal(volumes, []int64{20, 100}) {
		t.Errorf("the volumes set: %v", volumes)
	}
	if _, body, _ := call(h, "GET", "/api/sessions", "", ana); field(t, body, "sessions", "0", "together") != true {
		t.Errorf("the sessions say it is on: %s", body)
	}

	// on, everyone watching may control it by default; the group lists who watches and the reactions
	body = group(bia, "0")
	if field(t, body, "can_control") != true || field(t, body, "control", "everyone") != true ||
		field(t, body, "viewers", "0", "user", "name") != "Bia" || len(field(t, body, "reactions").([]any)) != len(app.Reactions) {
		t.Errorf("the group at first: %s", body)
	}

	// Ana keeps the control: Bia's commands and stop are refused, starting the disc is not hers to refuse
	if code, body := as(bia, "PUT", "/api/sessions/1/control", `{"everyone":false}`); code != 403 || !strings.Contains(body, "not_session_opener") {
		t.Fatalf("Bia changing the control of Ana's session: %d %s", code, body)
	}
	if code, body, _ := call(h, "PUT", "/api/sessions/1/control", `{"everyone":false}`, ana); code != 200 ||
		field(t, body, "control", "everyone") != false || field(t, body, "can_control") != true || field(t, body, "can_set_control") != true {
		t.Fatalf("Ana keeping the control: %d %s", code, body)
	}
	if body = group(bia, "0"); field(t, body, "can_control") != false || field(t, body, "can_set_control") != false {
		t.Errorf("Bia still controls: %s", body)
	}
	for _, c := range [][3]string{{"POST", "/api/sessions/1/command", `{"action":"volume","value":20}`},
		{"POST", "/api/sessions/1/stop", ""}, {"POST", "/api/sessions/1/play/d1", "{}"}} {
		if code, body := as(bia, c[0], c[1], c[2]); code != 403 || !strings.Contains(body, "not_in_control") {
			t.Errorf("Bia's %s %s: %d %s", c[0], c[1], code, body)
		}
	}
	// Ana lets Bia, by name
	if code, body, _ := call(h, "PUT", "/api/sessions/1/control", `{"everyone":false,"users":[2]}`, ana); code != 200 ||
		field(t, body, "control", "users", "0", "name") != "Bia" {
		t.Fatalf("letting Bia: %d %s", code, body)
	}
	if body = group(bia, "0"); field(t, body, "can_control") != true {
		t.Errorf("Bia was let and cannot: %s", body)
	}

	// the chat: messages and reactions, after the last one seen
	if code, body := as(bia, "POST", "/api/sessions/1/chat", `{"text":"  Olá!  "}`); code != 200 ||
		field(t, body, "text") != "Olá!" || field(t, body, "user", "name") != "Bia" || field(t, body, "id") != 1.0 {
		t.Fatalf("a message: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/sessions/1/chat", `{"reaction":"🔥"}`, ana); code != 200 ||
		field(t, body, "reaction") != "🔥" || field(t, body, "text") != nil {
		t.Fatalf("a reaction: %d %s", code, body)
	}
	for payload, code := range map[string]string{`{"reaction":"🍕"}`: "unknown_reaction", `{"text":"  "}`: "empty_message",
		`{"text":"` + strings.Repeat("a", app.MaxChatText+1) + `"}`: "message_too_long"} {
		if got, body, _ := call(h, "POST", "/api/sessions/1/chat", payload, ana); got != 400 || !strings.Contains(body, code) {
			t.Errorf("%.30s: %d %s", payload, got, body)
		}
	}
	if body = group(ana, "0"); len(field(t, body, "messages").([]any)) != 2 || field(t, body, "last") != 2.0 {
		t.Errorf("all the messages: %s", body)
	}
	if body = group(ana, "1"); len(field(t, body, "messages").([]any)) != 1 || field(t, body, "messages", "0", "reaction") != "🔥" {
		t.Errorf("the messages after the first: %s", body)
	}

	// turning it off and on again clears the chat and who controls it
	call(h, "PUT", "/api/sessions/1/together", `{"on":false}`, ana)
	call(h, "PUT", "/api/sessions/1/together", `{"on":true}`, ana)
	if body = group(ana, "0"); len(field(t, body, "messages").([]any)) != 0 || field(t, body, "control", "everyone") != true {
		t.Errorf("off and on again: %s", body)
	}

	// stopping the disc starts the group over, off; the ids go on
	if code, body, _ := call(h, "POST", "/api/sessions/1/stop", "", ana); code != 200 {
		t.Fatalf("stopping: %d %s", code, body)
	}
	if code, body := as(bia, "POST", "/api/sessions/1/chat", `{"text":"hi"}`); code != 409 {
		t.Errorf("a message with nothing playing: %d %s", code, body)
	}
	if body = group(ana, "0"); len(field(t, body, "messages").([]any)) != 0 || field(t, body, "last") != 2.0 ||
		field(t, body, "control", "everyone") != true || field(t, body, "together") != false {
		t.Errorf("after stopping: %s", body)
	}

	// Watch together on a disc's page: the disc opens with watching together on
	if code, body, _ := call(h, "POST", "/api/play/d1", `{"together":true}`, ana); code != 200 ||
		field(t, body, "session") != "1" || field(t, body, "together") != true {
		t.Fatalf("playing together: %d %s", code, body)
	}
	if body = group(bia, "0"); field(t, body, "together") != true || field(t, body, "can_control") != true {
		t.Errorf("the group, opened together: %s", body)
	}

	// a remote control (?remote=1) reads the session without being one of its viewers
	call(h, "POST", "/api/users", `{"username":"Cris","name":"Cris","password":"pass2-longer"}`, ana)
	_, body, _ = callApp(h, "POST", "/api/auth/token", `{"username":"cris","password":"pass2-longer","device":"Phone"}`, "null", "", "")
	cris := field(t, body, "token").(string)
	viewer := func() bool {
		_, body, _ := call(h, "GET", "/api/sessions", "", ana)
		return strings.Contains(body, `"Cris"`)
	}
	for _, path := range []string{"/api/sessions/1/status?remote=1", "/api/sessions/1/group?after=0&remote=1"} {
		if code, body := as(cris, "GET", path, ""); code != 200 {
			t.Fatalf("%s: %d %s", path, code, body)
		}
	}
	if viewer() {
		t.Error("a remote control is listed among the viewers")
	}
	as(cris, "GET", "/api/sessions/1/status", "")
	if !viewer() {
		t.Error("the status without ?remote=1 counts as watching")
	}
}

// Someone else's session with the control kept to whoever opened it: an administrator watching is a viewer like the
// others, and after a restart, when nobody is known to have opened the disc, whoever turns watching together on is.
func TestKeepingTheControl(t *testing.T) {
	s := newAuthServer(t, config.Config{PlayerPort: "8081"})
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s.catalog = app.NewCatalog(sessDiscs{})
	s.library = app.NewLibrary(db.Library(), sessMeta{}, db.UserDiscs(), sessCovers{}, s.catalog, nil)
	state := &sessState{}
	restart := func() {
		s.sessions = app.NewPlayerSessions(func() int { return 1 }, func(int) *app.Playback {
			return app.NewPlayback(sessPlayer{}, state, db.UserDiscs(), sessCovers{}, sessVideo{}, s.catalog, s.library)
		})
	}
	restart()
	h := s.Handler()
	_, _, ana := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "") // the administrator
	call(h, "POST", "/api/users", `{"username":"Bia","name":"Bia","password":"pass1-longer"}`, ana)
	_, _, bia := call(h, "POST", "/api/auth/login", `{"username":"bia","password":"pass1-longer"}`, "")

	keep := func(when string) {
		t.Helper()
		if code, body, _ := call(h, "PUT", "/api/sessions/1/together", `{"on":true}`, bia); code != 200 {
			t.Fatalf("%s, Bia turning it on: %d %s", when, code, body)
		}
		if code, body, _ := call(h, "PUT", "/api/sessions/1/control", `{"everyone":false}`, bia); code != 200 {
			t.Fatalf("%s, Bia keeping the control: %d %s", when, code, body)
		}
		_, body, _ := call(h, "GET", "/api/sessions/1/group", "", ana)
		for _, may := range []string{"can_control", "can_set_control", "can_switch"} {
			if field(t, body, may) != false {
				t.Errorf("%s, Ana %s: %s", when, may, body)
			}
		}
		for _, c := range [][3]string{{"POST", "command", `{"action":"nav","value":"up"}`}, {"POST", "command", `{"action":"chapter_next"}`},
			{"PUT", "control", `{"everyone":true}`}, {"PUT", "together", `{"on":false}`}} {
			if code, body, _ := call(h, c[0], "/api/sessions/1/"+c[1], c[2], ana); code != 403 {
				t.Errorf("%s, Ana's %s %s: %d %s", when, c[1], c[2], code, body)
			}
		}
	}
	if code, body, _ := call(h, "POST", "/api/play/d1", "{}", bia); code != 200 {
		t.Fatalf("Bia playing: %d %s", code, body)
	}
	keep("at first")
	restart()
	h = s.Handler()
	keep("after a restart")
	if code, body, _ := call(h, "POST", "/api/sessions/1/stop", "", ana); code != 200 {
		t.Errorf("an administrator still closes a disc: %d %s", code, body)
	}
}
