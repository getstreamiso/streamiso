package sqlitestore

import (
	"path/filepath"
	"reflect"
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
	u := &domain.User{Name: name, Admin: admin, Kinds: domain.AllKinds, Created: 1}
	if err := s.CreateUser(u, testHash()); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestUsersAndSessions(t *testing.T) {
	s := open(t, files(t))
	ana := addUser(t, s, "Ana", true)
	if u, hash, _ := s.UserByName("ana"); u == nil || u.ID != ana.ID || !domain.PasswordMatches("secret", hash) {
		t.Fatalf("UserByName(ana) = %v: names are found in any case, with their password", u)
	}
	if err := s.CreateUser(&domain.User{Name: "ANA"}, "x"); err == nil {
		t.Error("a second Ana (another case) was let in")
	}
	if err := s.CreateSession("h1", ana.ID, "Firefox", 1000); err != nil {
		t.Fatal(err)
	}
	if u, _ := s.SessionUser("h1", 2000, 500); u == nil || u.Name != "Ana" {
		t.Errorf("SessionUser(h1) = %v, want Ana", u)
	}
	if u, _ := s.SessionUser("h1", 9000, 5000); u != nil {
		t.Error("a session unused for too long still let in")
	}
	if u, _ := s.SessionUser("h1", 2000, 0); u != nil {
		t.Error("an expired session was not deleted")
	}

	bia := addUser(t, s, "Bia", false)
	_ = s.CreateSession("h2", bia.ID, "", 1000)
	_ = s.UserDiscs().SetWatched(bia.ID, "fp1", true)
	if err := s.DeleteUser(bia.ID); err != nil {
		t.Fatal(err)
	}
	if u, _ := s.SessionUser("h2", 1000, 0); u != nil {
		t.Error("a deleted user's session still let in")
	}
	if len(s.UserDiscs().Watched(bia.ID)) != 0 {
		t.Error("a deleted user's discs stayed")
	}
	if first, _ := s.FirstAdmin(); first == nil || first.ID != ana.ID {
		t.Errorf("FirstAdmin = %v, want Ana", first)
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
