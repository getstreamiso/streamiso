//go:build linux

package fswatch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatcher(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "Films"), 0o755); err != nil {
		t.Fatal(err)
	}
	calls := make(chan struct{}, 10)
	w, err := New(func() { calls <- struct{}{} }, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	w.Set([]string{root})

	write := func(p string) {
		t.Helper()
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	called := func(what string) {
		t.Helper()
		select {
		case <-calls:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: no call", what)
		}
	}
	quiet := func(what string) {
		t.Helper()
		select {
		case <-calls:
			t.Fatalf("%s: a call", what)
		case <-time.After(400 * time.Millisecond):
		}
	}

	// a file in a folder below, several at once: one call
	write(filepath.Join(root, "Films", "a.iso"))
	write(filepath.Join(root, "Films", "b.iso"))
	called("files written")
	quiet("one call for both")

	// a folder made, then a file in it: the new folder is watched too
	sub := filepath.Join(root, "Films", "Season 1")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	called("folder made")
	write(filepath.Join(sub, "d1.iso"))
	called("file in the new folder")

	// a folder moved in from elsewhere, with what it holds: watched
	moved := filepath.Join(other, "Extras")
	_ = os.Mkdir(moved, 0o755)
	write(filepath.Join(moved, "e.iso"))
	if err := os.Rename(moved, filepath.Join(root, "Extras")); err != nil {
		t.Fatal(err)
	}
	called("folder moved in")
	write(filepath.Join(root, "Extras", "f.iso"))
	called("file in the moved folder")

	// deleted
	if err := os.Remove(filepath.Join(root, "Films", "a.iso")); err != nil {
		t.Fatal(err)
	}
	called("file deleted")

	// a hidden file (a copy in progress) is not a change
	write(filepath.Join(root, "Films", ".b.iso.partial"))
	quiet("hidden file")

	// folders no longer set are not watched
	w.Set([]string{other})
	quiet("set again")
	write(filepath.Join(root, "Films", "c.iso"))
	quiet("a folder no longer watched")
	write(filepath.Join(other, "g.iso"))
	called("the new folder")
}

func TestBelow(t *testing.T) {
	if !below("/media/Films/x", []string{"/media/Films"}) || !below("/media/Films", []string{"/media/Films/"}) ||
		below("/media/Filmsx", []string{"/media/Films"}) {
		t.Error("below")
	}
}
