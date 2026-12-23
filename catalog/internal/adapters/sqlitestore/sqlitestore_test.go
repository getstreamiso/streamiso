package sqlitestore

import (
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

func files(t *testing.T) Files {
	dir := t.TempDir()
	return Files{
		DB:      filepath.Join(dir, "streamiso.db"),
		Library: filepath.Join(dir, "library.json"),
		Resume:  filepath.Join(dir, "resume.json"),
	}
}

func open(t *testing.T, f Files) *Store {
	t.Helper()
	s, err := Open(f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// The JSON as the catalog writes it, to compare records without caring how Go holds the numbers.
func asJSON(v any) string { return string(compat.MarshalJSON(v, "")) }

func TestImportsTheOldFilesOnce(t *testing.T) {
	f := files(t)
	write(t, f.Library, `{"fp1": {"title": "Matrix", "year": 1999, "watched": true}, "fp2": {"season": 2, "disc": 1}}`)
	write(t, f.Resume, `{"fp1": {"time": 1234, "length": 8160.5, "title": 1, "updated": 1790000000.25}}`)

	s := open(t, f)
	lib := s.Library().Load()
	if got, want := asJSON(lib["fp1"]), `{"title":"Matrix","watched":true,"year":1999}`; got != want {
		t.Errorf("fp1 = %s, want %s", got, want)
	}
	if got, want := asJSON(lib["fp2"]), `{"disc":1,"season":2}`; got != want {
		t.Errorf("fp2 = %s, want %s", got, want)
	}
	// Numbers keep how they were written: 8160.5 stays a fraction, 1234 an integer.
	if got, want := rawResume(t, s, "fp1"), `{"length":8160.5,"time":1234,"title":1,"updated":1790000000.25}`; got != want {
		t.Errorf("resume fp1 = %s, want %s", got, want)
	}

	for _, p := range []string{f.Library, f.Resume} {
		if exists(p) || !exists(p+".migrated") {
			t.Errorf("%s was not renamed to .migrated", p)
		}
	}

	// A library.json that appears again later (restored by hand) is not imported over the database.
	write(t, f.Library, `{"fp9": {"title": "Other"}}`)
	s.Close()
	s2 := open(t, f)
	if _, ok := s2.Library().Load()["fp9"]; ok {
		t.Error("library.json was imported a second time")
	}
}

func TestNoOldFiles(t *testing.T) {
	f := files(t)
	s := open(t, f)
	if n := len(s.Library().Load()); n != 0 {
		t.Errorf("library has %d records, want none", n)
	}
	if got := rawResume(t, s, "fp1"); got != "" {
		t.Errorf("resume has %s, want nothing", got)
	}
}

// rawResume is a position kept before there were accounts, or "".
func rawResume(t *testing.T, s *Store, fp string) string {
	t.Helper()
	var data string
	if err := s.db.QueryRow("SELECT data FROM resume WHERE fp = ?", fp).Scan(&data); err != nil {
		return ""
	}
	return data
}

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

// The first account takes the watched marks (out of the edits) and the positions kept before accounts; the
// next ones start with nothing.
func TestFirstUserTakesTheOldData(t *testing.T) {
	f := files(t)
	write(t, f.Library, `{"fp1": {"title": "Matrix", "watched": true}, "fp2": {"watched": true}}`)
	write(t, f.Resume, `{"fp3": {"time": 1234}}`)
	s := open(t, f)
	admin := addUser(t, s, "Ana", true)
	other := addUser(t, s, "Bia", false)

	if got, want := asJSON(s.Library().Load()), `{"fp1":{"title":"Matrix"}}`; got != want {
		t.Errorf("edits = %s, want %s", got, want)
	}
	ud := s.UserDiscs()
	if got := ud.Watched(admin.ID); !got["fp1"] || !got["fp2"] || len(got) != 2 {
		t.Errorf("admin watched %v, want fp1 and fp2", got)
	}
	if got := asJSON(ud.Resume(admin.ID, "fp3")); got != `{"time":1234}` {
		t.Errorf("admin resume fp3 = %s", got)
	}
	if len(ud.Watched(other.ID)) != 0 || ud.Resume(other.ID, "fp3") != nil {
		t.Error("the second account got the old data too")
	}
	if rawResume(t, s, "fp3") != "" {
		t.Error("the old position stayed in the resume table")
	}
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

func TestBrokenFileIsLeftAlone(t *testing.T) {
	f := files(t)
	write(t, f.Library, `{"fp1": {"title": "half`)
	s := open(t, f)
	if n := len(s.Library().Load()); n != 0 {
		t.Errorf("library has %d records, want none", n)
	}
	if !exists(f.Library) || exists(f.Library+".migrated") {
		t.Error("a library.json that is not JSON was renamed")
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

func TestDropSeriesEdits(t *testing.T) {
	f := files(t)
	write(t, f.Library, `{"fp1": {"series": "Show"}, "fp2": {"series": "Show", "season": 2}, "fp3": {"title": "Film"}}`)
	s := open(t, f)
	if err := s.DropSeriesEdits(); err != nil {
		t.Fatal(err)
	}
	if got, want := asJSON(s.Library().Load()), `{"fp2":{"season":2},"fp3":{"title":"Film"}}`; got != want {
		t.Errorf("edits = %s, want %s", got, want)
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
