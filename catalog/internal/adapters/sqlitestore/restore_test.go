package sqlitestore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"streamiso/internal/domain"
)

func TestRestore(t *testing.T) {
	dbFile := files(t)
	s := open(t, dbFile)
	addUser(t, s, "ana", true)
	dir := filepath.Join(t.TempDir(), "backups")
	name, err := s.Backup(context.Background(), dir, 3)
	if err != nil {
		t.Fatal(err)
	}
	addUser(t, s, "bia", false) // after the backup: the restore forgets her

	junk := filepath.Join(t.TempDir(), "junk.db")
	_ = os.WriteFile(junk, []byte("not a database at all, just text"), 0o644)
	if err := CheckBackup(junk); !errors.Is(err, ErrNotBackup) {
		t.Errorf("junk: %v", err)
	}
	newer := filepath.Join(t.TempDir(), "newer.db")
	n := open(t, newer)
	if _, err := n.db.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	n.Close()
	if err := CheckBackup(newer); !errors.Is(err, ErrNewerBackup) {
		t.Errorf("newer: %v", err)
	}
	if err := StageRestore(dbFile, junk, domain.Activity{}); err == nil {
		t.Error("staged junk")
	}

	line := domain.Activity{Kind: domain.ActivityBackupRestored, UserID: 1, User: "Ana", Detail: name}
	if err := StageRestore(dbFile, filepath.Join(dir, name), line); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if ok, err := ApplyRestore(dbFile); !ok || err != nil {
		t.Fatalf("apply: %v %v", ok, err)
	}
	if ok, _ := ApplyRestore(dbFile); ok {
		t.Error("applied twice")
	}
	r := open(t, dbFile)
	if u, _, _ := r.UserByUsername("bia"); u != nil {
		t.Error("bia is still there")
	}
	if u, _, _ := r.UserByUsername("ana"); u == nil {
		t.Error("ana is gone")
	}
	if err := r.RecordRestore(dbFile); err != nil {
		t.Fatal(err)
	}
	lines, _, _ := r.Activity(domain.ActivityFilter{Limit: 10})
	if len(lines) != 1 || lines[0].Kind != domain.ActivityBackupRestored || lines[0].Detail != name || lines[0].User != "Ana" {
		t.Errorf("the log: %+v", lines)
	}
	if _, err := os.Stat(dbFile + ".restore.json"); !errors.Is(err, os.ErrNotExist) {
		t.Error("the line was kept")
	}
}
