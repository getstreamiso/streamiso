package sqlitestore

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

func files(t *testing.T) string { return filepath.Join(t.TempDir(), "streamiso.db") }

func open(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// The JSON as the catalog writes it, to compare records without caring how Go holds the numbers.
func asJSON(v any) string { return string(compat.MarshalJSON(v, "")) }

// testHash is "secret", hashed once: a hash takes a while on purpose.
var testHash = sync.OnceValue(func() string { return domain.HashPassword("secret") })

func addUser(t *testing.T, s *Store, name string, admin bool) *domain.User {
	t.Helper()
	u := &domain.User{Username: strings.ToLower(name), Name: name, Admin: admin, AllLibraries: true, Created: 1}
	if err := s.CreateUser(u, testHash()); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestUsersAndSessions(t *testing.T) {
	s := open(t, files(t))
	ana := addUser(t, s, "Ana", true)
	if u, hash, _ := s.UserByUsername("ANA"); u == nil || u.ID != ana.ID || u.Name != "Ana" || !domain.PasswordMatches("secret", hash) {
		t.Fatalf("UserByUsername(ANA) = %v: usernames are found in any case, with their password", u)
	}
	if err := s.CreateUser(&domain.User{Username: "ANA", Name: "Another"}, "x"); err == nil {
		t.Error("a second Ana (another case) was let in")
	}
	web := &domain.Session{UserID: ana.ID, Kind: domain.SessionWeb, Agent: "Firefox", Created: 1000, Seen: 1000}
	if err := s.CreateSession("h1", web); err != nil || web.ID == 0 {
		t.Fatalf("CreateSession: %v (id %d)", err, web.ID)
	}
	tv := &domain.Session{UserID: ana.ID, Kind: domain.SessionApp, Name: "TV", Created: 1000, Seen: 1100}
	key := &domain.Session{UserID: ana.ID, Kind: domain.SessionKey, Name: "backup", Created: 1000, Seen: 1000}
	_ = s.CreateSession("h2", tv)
	_ = s.CreateSession("h3", key)
	if ss, u, _ := s.SessionByToken("h1"); u == nil || u.Name != "Ana" || ss.ID != web.ID || ss.Agent != "Firefox" {
		t.Errorf("SessionByToken(h1) = %v, %v, want Ana's browser", ss, u)
	}
	if err := s.TouchSession(web.ID, 2000, "10.0.0.2"); err != nil {
		t.Fatal(err)
	}
	if ss, _ := s.SessionByID(web.ID); ss == nil || ss.Seen != 2000 || ss.Addr != "10.0.0.2" {
		t.Errorf("after TouchSession: %+v", ss)
	}
	if list, _ := s.ListSessions(ana.ID, false); len(list) != 2 || list[0].ID != web.ID || list[1].ID != tv.ID {
		t.Errorf("ListSessions(logins) = %+v, want the browser (used last) then the TV", list)
	}
	if list, _ := s.ListSessions(0, true); len(list) != 1 || list[0].Name != "backup" {
		t.Errorf("ListSessions(keys) = %+v, want the backup key", list)
	}
	if err := s.DeleteUserSessions(ana.ID, "h1"); err != nil {
		t.Fatal(err)
	}
	if ss, _, _ := s.SessionByToken("h2"); ss != nil {
		t.Error("DeleteUserSessions left the TV logged in")
	}
	if ss, _, _ := s.SessionByToken("h1"); ss == nil {
		t.Error("DeleteUserSessions ended the session it was told to keep")
	}
	if ss, _, _ := s.SessionByToken("h3"); ss == nil {
		t.Error("DeleteUserSessions deleted an API key")
	}

	bia := addUser(t, s, "Bia", false)
	_ = s.CreateSession("h4", &domain.Session{UserID: bia.ID, Kind: domain.SessionWeb, Created: 1000, Seen: 1000})
	_ = s.UserDiscs().SetWatched(bia.ID, "fp1", true)
	if err := s.DeleteUser(bia.ID); err != nil {
		t.Fatal(err)
	}
	if ss, _, _ := s.SessionByToken("h4"); ss != nil {
		t.Error("a deleted user's session still let in")
	}
	if len(s.UserDiscs().Watched(bia.ID)) != 0 {
		t.Error("a deleted user's discs stayed")
	}
}

func TestSecretIsMadeOnce(t *testing.T) {
	f := files(t)
	s := open(t, f)
	a, err := s.Secret("media", func() []byte { return []byte("first") })
	if err != nil || string(a) != "first" {
		t.Fatalf("Secret = %q, %v", a, err)
	}
	s.Close()
	s = open(t, f)
	if b, _ := s.Secret("media", func() []byte { return []byte("second") }); string(b) != "first" {
		t.Errorf("after reopening, Secret = %q, want the first one", b)
	}
}

func TestSaveReplacesTheEdits(t *testing.T) {
	f := files(t)
	s := open(t, f)
	l := s.Library()
	l.Lock()
	lib := l.Load()
	lib["a"] = map[string]any{"title": "A"}
	lib["b"] = map[string]any{"title": "B"}
	if err := l.Save(lib); err != nil {
		t.Fatal(err)
	}
	delete(lib, "a")
	if err := l.Save(lib); err != nil {
		t.Fatal(err)
	}
	l.Unlock()

	s.Close()
	got := open(t, f).Library().Load()
	if want := map[string]any{"b": map[string]any{"title": "B"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("after reopening: %v, want %v", got, want)
	}
}

func TestResumeSurvivesReopening(t *testing.T) {
	f := files(t)
	s := open(t, f)
	uid := addUser(t, s, "Ana", true).ID
	r := s.UserDiscs()
	r.SetResume(uid, "a", map[string]any{"time": int64(10)})
	r.SetResume(uid, "b", map[string]any{"time": int64(20)})
	r.SetResume(uid, "a", map[string]any{"time": int64(30)}) // replaces
	r.SetResume(uid, "b", nil)                               // forgets
	r.SetResume(uid, "missing", nil)                         // nothing to forget
	_ = r.SetWatched(uid, "b", true)                         // a watched mark stays when the position goes

	s.Close()
	r = open(t, f).UserDiscs()
	if got := asJSON(r.Resume(uid, "a")); got != `{"time":30}` {
		t.Errorf("a after reopening: %s, want time 30", got)
	}
	if r.Resume(uid, "b") != nil || !r.Watched(uid)["b"] {
		t.Error("b after reopening: want no position, but watched")
	}
}

func TestFavoritesSurviveReopening(t *testing.T) {
	f := files(t)
	s := open(t, f)
	uid := addUser(t, s, "Ana", true).ID
	other := addUser(t, s, "Bia", false).ID
	r := s.UserDiscs()
	_ = r.SetWatched(uid, "a", true)
	_ = r.SetFavorite(uid, "a", true) // a favorite keeps the watched mark
	_ = r.SetFavorite(uid, "b", true)
	_ = r.SetFavorite(uid, "b", false)

	s.Close()
	r = open(t, f).UserDiscs()
	if got := r.Favorites(uid); !reflect.DeepEqual(got, map[string]bool{"a": true}) {
		t.Errorf("favorites after reopening: %v, want only a", got)
	}
	if !r.Watched(uid)["a"] {
		t.Error("a: the watched mark went with the favorite")
	}
	if len(r.Favorites(other)) != 0 {
		t.Error("another user sees the favorites")
	}
}

func TestRefusesANewerSchema(t *testing.T) {
	f := files(t)
	s := open(t, f)
	if _, err := s.db.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s2, err := Open(f); err == nil {
		s2.Close()
		t.Fatal("a database from a newer StreamISO was opened")
	}
}

func TestSettingsSurviveReopening(t *testing.T) {
	path := files(t)
	s := open(t, path)
	def := domain.DefaultSettings()
	got := def
	if saved, err := s.LoadSettings(&got); err != nil || saved {
		t.Fatalf("a new database has settings: %v %v", saved, err)
	}
	want := def
	want.TMDBKey, want.StreamFPS, want.AllowedHosts = "abc", 25, []string{"movies.example.com"}
	if err := s.SaveSettings(want); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = open(t, path)
	// a setting stored by hand with the wrong type keeps its default; one this version does not know is skipped
	if _, err := s.db.Exec(`INSERT OR REPLACE INTO settings (key, value) VALUES ('stream_bitrate', '"fast"'), ('future', '1')`); err != nil {
		t.Fatal(err)
	}
	got = def
	if saved, err := s.LoadSettings(&got); err != nil || !saved {
		t.Fatalf("after reopening: %v %v", saved, err)
	}
	if got.TMDBKey != "abc" || got.StreamFPS != 25 || got.StreamBitrate != def.StreamBitrate ||
		len(got.AllowedHosts) != 1 || got.AllowedHosts[0] != "movies.example.com" {
		t.Errorf("got %+v", got)
	}
}

// The frames a second stored as every disc's rate do not become a limit; one set since stays.
func TestMigrationDropsTheFixedRate(t *testing.T) {
	path := files(t)
	s := open(t, path)
	want := domain.DefaultSettings()
	want.StreamFPS, want.StreamBitrate = 30, 5000
	if err := s.SaveSettings(want); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("PRAGMA user_version = 15"); err != nil {
		t.Fatal(err)
	}
	s.Close()

	for _, fps := range []int{0, 25} { // 25: set after the migration
		s = open(t, path)
		got := domain.DefaultSettings()
		if _, err := s.LoadSettings(&got); err != nil || got.StreamFPS != fps || got.StreamBitrate != 5000 {
			t.Errorf("got %d frames a second, %d kbit/s: %v", got.StreamFPS, got.StreamBitrate, err)
		}
		got.StreamFPS = 25
		if err := s.SaveSettings(got); err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
}

// A database of schema 2 keeps its sessions, as browsers' sessions, when the sessions table is rebuilt.
func TestMigrationKeepsSessions(t *testing.T) {
	f := files(t)
	db, err := sql.Open("sqlite", "file:"+f)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations[:2] {
		if _, err := db.Exec(m); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(`PRAGMA user_version = 2;
		INSERT INTO users (id, name, password, created) VALUES (7, 'Ana', 'x', 1);
		INSERT INTO sessions (token, user_id, device, created, seen) VALUES ('h1', 7, 'Firefox', 10, 20);`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	s := open(t, f)
	ss, u, err := s.SessionByToken("h1")
	if err != nil || u == nil || u.ID != 7 || ss.Kind != domain.SessionWeb || ss.Agent != "Firefox" || ss.Seen != 20 || ss.ID == 0 {
		t.Fatalf("after the migration: %+v, %v, %v", ss, u, err)
	}
}

func TestJellyfinUsers(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	u := &domain.User{Username: "carla", Name: "Carla", AllLibraries: true, JellyfinID: "id-carla", Created: 1}
	if err := s.CreateUser(u, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := s.UserByJellyfinID("id-carla"); err != nil || got == nil || got.ID != u.ID || got.JellyfinID != "id-carla" {
		t.Errorf("UserByJellyfinID: %+v, %v", got, err)
	}
	if got, _ := s.UserByJellyfinID(""); got != nil {
		t.Errorf("an empty id found %+v", got)
	}
	other := &domain.User{Username: "other", Name: "Other", AllLibraries: true, JellyfinID: "id-carla", Created: 1}
	if err := s.CreateUser(other, ""); err == nil {
		t.Error("two accounts linked to one Jellyfin user")
	}
	for _, name := range []string{"Ana", "Bia"} { // StreamISO's own accounts share the empty id
		if err := s.CreateUser(&domain.User{Username: strings.ToLower(name), Name: name, AllLibraries: true, Created: 1}, "x"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPlayed(t *testing.T) {
	f := files(t)
	s := open(t, f)
	uid := addUser(t, s, "Ana", true).ID
	r := s.UserDiscs()
	r.SetResume(uid, "a", map[string]any{"time": int64(10)})
	_ = r.SetWatched(uid, "b", true)
	r.SetResume(uid, "a", nil) // forgetting the position keeps when it was played
	_ = r.SetWatched(uid, "c", true)
	_ = r.SetWatched(uid, "c", false) // unmarked: never played
	s.Close()
	got := open(t, f).UserDiscs().Played(uid)
	if len(got) != 2 || got["a"] == 0 || got["b"] <= got["a"] {
		t.Errorf("played %v: want a, then b", got)
	}
}

func TestActivity(t *testing.T) {
	s := open(t, files(t))
	for i, k := range []string{"login", "play", "login", "edit"} {
		a := &domain.Activity{At: int64(100 + i), UserID: int64(1 + i%2), User: "ana", Kind: k}
		if err := s.AddActivity(a); err != nil || a.ID == 0 {
			t.Fatal(err)
		}
	}
	all, more, err := s.Activity(domain.ActivityFilter{Limit: 3})
	if err != nil || len(all) != 3 || !more || all[0].Kind != "edit" {
		t.Fatalf("%v %v %v", all, more, err)
	}
	rest, more, _ := s.Activity(domain.ActivityFilter{Before: all[2].ID})
	if len(rest) != 1 || more || rest[0].At != 100 {
		t.Errorf("older: %v %v", rest, more)
	}
	if got, _, _ := s.Activity(domain.ActivityFilter{Kind: "login", UserID: 1}); len(got) != 2 {
		t.Errorf("filtered: %v", got)
	}
	if n, err := s.DeleteActivityBefore(102); n != 2 || err != nil {
		t.Errorf("deleted %d %v", n, err)
	}
	if got, _, _ := s.Activity(domain.ActivityFilter{}); len(got) != 2 {
		t.Errorf("left: %v", got)
	}
}
