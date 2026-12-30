package fsstore

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"streamiso/internal/config"
)

func TestMetadataWrittenAtOnce(t *testing.T) {
	dir := t.TempDir()
	m := New(config.Config{MetaDir: dir}).Metadata()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := m.Store("d1", map[string]any{"title": "Heat"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := m.Read("d1"); got["title"] != "Heat" {
		t.Errorf("read back %v", got)
	}
	if list, _ := os.ReadDir(dir); len(list) != 1 {
		t.Errorf("files left behind: %v", list)
	}
}

func TestCustomCoverReplacesTheOther(t *testing.T) {
	dir := t.TempDir()
	c := New(config.Config{CustomCoverDir: dir}).Covers()
	for _, ext := range []string{".jpg", ".png"} {
		if err := c.SaveCustom("fp", ext, []byte(ext)); err != nil {
			t.Fatal(err)
		}
		if got := c.Custom("fp"); got != filepath.Join(dir, "fp"+ext) {
			t.Errorf("the cover is %q after saving a %s", got, ext)
		}
	}
	if list, _ := os.ReadDir(dir); len(list) != 1 {
		t.Errorf("files left behind: %v", list)
	}
}

func TestMetaFilesAreReadAgainOnlyWhenTheyChange(t *testing.T) {
	m := New(config.Config{MetaDir: t.TempDir()}).Metadata()
	if err := m.Store("a", map[string]any{"title": "One", "people": []any{map[string]any{"name": "Ana"}}}); err != nil {
		t.Fatal(err)
	}
	first := m.Read("a")
	first["title"] = "changed by who read it"
	first["people"].([]any)[0].(map[string]any)["name"] = "changed too"
	if again := m.Read("a"); again["title"] != "One" || again["people"].([]any)[0].(map[string]any)["name"] != "Ana" {
		t.Errorf("a reader changed what is kept: %v", again)
	}
	if err := m.Store("a", map[string]any{"title": "Two"}); err != nil {
		t.Fatal(err)
	}
	if got := m.Read("a")["title"]; got != "Two" {
		t.Errorf("after a new file: %v", got)
	}
	if err := os.Remove(m.path("a")); err != nil {
		t.Fatal(err)
	}
	if got := m.Read("a"); len(got) != 0 {
		t.Errorf("after the file went: %v", got)
	}
}

func BenchmarkMetaRead(b *testing.B) {
	m := New(config.Config{MetaDir: b.TempDir()}).Metadata()
	people := []any{}
	for i := range 20 {
		people = append(people, map[string]any{"id": i, "name": "Somebody", "role": "Someone else", "photo": "/a/path.jpg"})
	}
	_ = m.Store("a", map[string]any{"title": "One", "overview": strings.Repeat("words ", 80), "people": people})
	for b.Loop() {
		m.Read("a")
	}
}
