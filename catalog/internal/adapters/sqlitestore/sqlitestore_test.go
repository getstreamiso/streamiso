package sqlitestore

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"streamiso/internal/compat"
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
	if got, want := asJSON(s.Resume().Get("fp1")), `{"length":8160.5,"time":1234,"title":1,"updated":1790000000.25}`; got != want {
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
	if n := len(s.Resume().All()); n != 0 {
		t.Errorf("resume has %d records, want none", n)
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
	r := s.Resume()
	r.Set("a", map[string]any{"time": int64(10)})
	r.Set("b", map[string]any{"time": int64(20)})
	r.Set("a", map[string]any{"time": int64(30)}) // replaces
	r.Set("b", nil)                               // forgets
	r.Set("missing", nil)                         // nothing to forget

	s.Close()
	got := open(t, f).Resume().All()
	if len(got) != 1 || asJSON(got["a"]) != `{"time":30}` {
		t.Errorf("after reopening: %s, want only a at 30", asJSON(got))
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
