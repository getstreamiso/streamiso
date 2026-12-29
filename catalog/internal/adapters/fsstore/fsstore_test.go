package fsstore

import (
	"os"
	"path/filepath"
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
