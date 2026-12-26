package sqlitestore

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"streamiso/internal/domain"
)

func TestTasks(t *testing.T) {
	s := open(t, files(t))
	if tr, custom, last, err := s.TaskState("backup"); err != nil || tr != nil || custom || last != nil {
		t.Fatalf("never seen: %v %v %v %v", tr, custom, last, err)
	}
	if err := s.SaveTaskRun("backup", domain.TaskRun{Start: 10, End: 12, Result: domain.TaskOK, Details: map[string]any{"file": "x.db"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTaskTriggers("backup", []domain.TaskTrigger{}); err != nil { // by hand only
		t.Fatal(err)
	}
	tr, custom, last, err := s.TaskState("backup")
	if err != nil || !custom || len(tr) != 0 || last == nil || last.End != 12 || last.Details["file"] != "x.db" {
		t.Fatalf("kept: %v %v %+v %v", tr, custom, last, err)
	}
	if err := s.SaveTaskTriggers("backup", nil); err != nil { // its own again; the last run stays
		t.Fatal(err)
	}
	if _, custom, last, _ := s.TaskState("backup"); custom || last == nil {
		t.Errorf("back to its own: %v %v", custom, last)
	}
}

func TestBackupAndOptimize(t *testing.T) {
	s := open(t, files(t))
	addUser(t, s, "ana", true)
	dir := filepath.Join(t.TempDir(), "backups")
	var names []string
	for i := 0; i < 3; i++ {
		name, err := s.Backup(context.Background(), dir, 2)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
		time.Sleep(1100 * time.Millisecond) // the names hold the second
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 2 || left[0].Name() != names[1] || left[1].Name() != names[2] {
		t.Fatalf("kept %v of %v", left, names)
	}
	copy := open(t, filepath.Join(dir, names[2]))
	if u, _, _ := copy.UserByUsername("ana"); u == nil {
		t.Error("the backup has no user")
	}
	if _, err := s.Optimize(context.Background()); err != nil {
		t.Fatal(err)
	}
}
