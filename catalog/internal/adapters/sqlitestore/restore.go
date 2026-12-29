package sqlitestore

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"streamiso/internal/domain"
)

// A restore cannot replace the database while this process has it open: the backup waits next to it, as
// <db>.restore, the server starts again, and ApplyRestore puts it in place before Open. The activity log's line
// for it waits as <db>.restore.json, written into the restored database once it is open.

// ErrNotBackup is a file that is not a StreamISO database (or a damaged one); ErrNewerBackup one from a newer
// StreamISO, which this one cannot read.
var (
	ErrNotBackup   = errors.New("not a StreamISO database, or a damaged one")
	ErrNewerBackup = errors.New("a database from a newer StreamISO")
)

// CheckBackup tells whether the file at path can be restored: an SQLite database whose pages are whole, with
// the accounts' table, at a schema this StreamISO knows (an older one is brought up to date on Open).
func CheckBackup(path string) error {
	head := make([]byte, 16)
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	_, err = io.ReadFull(f, head)
	f.Close()
	if err != nil || string(head) != "SQLite format 3\x00" {
		return ErrNotBackup
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	var check string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&check); err != nil || check != "ok" {
		return ErrNotBackup
	}
	var version, users int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version < 1 {
		return ErrNotBackup
	}
	if version > len(migrations) {
		return ErrNewerBackup
	}
	if err := db.QueryRow("SELECT count(*) FROM users").Scan(&users); err != nil {
		return ErrNotBackup
	}
	return nil
}

func restoreFile(dbFile string) string { return dbFile + ".restore" }
func restoreLine(dbFile string) string { return dbFile + ".restore.json" }

// StageRestore copies the backup at src next to the database at dbFile, to replace it on the next start, with
// the activity log's line that tells who restored it.
func StageRestore(dbFile, src string, line domain.Activity) error {
	if err := CheckBackup(src); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	part := restoreFile(dbFile) + ".part"
	out, err := os.Create(part)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		var b []byte
		b, _ = json.Marshal(line)
		err = os.WriteFile(restoreLine(dbFile), b, 0o644)
	}
	if err == nil {
		err = os.Rename(part, restoreFile(dbFile))
	}
	if err != nil {
		_ = os.Remove(part)
		_ = os.Remove(restoreLine(dbFile))
	}
	return err
}

// ApplyRestore puts a staged backup in place of the database at dbFile (before Open), and tells whether there
// was one.
func ApplyRestore(dbFile string) (bool, error) {
	src := restoreFile(dbFile)
	if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	// the old database's journal belongs to it, not to the backup
	for _, ext := range []string{"-journal", "-wal", "-shm"} {
		if err := os.Remove(dbFile + ext); err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	if err := os.Rename(src, dbFile); err != nil {
		return false, fmt.Errorf("restoring the backup: %w", err)
	}
	return true, nil
}

// ForgetLogins ends every login, API key and invitation of a database just restored: the ones ended since the backup
// was made would work again. The media tokens go too, with their secret.
func (s *Store) ForgetLogins() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{"DELETE FROM sessions", "DELETE FROM invites", "DELETE FROM secrets WHERE name = 'media'"} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RecordRestore writes, into the restored database, the activity log's line StageRestore kept.
func (s *Store) RecordRestore(dbFile string) error {
	b, err := os.ReadFile(restoreLine(dbFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_ = os.Remove(restoreLine(dbFile))
	var a domain.Activity
	if err := json.Unmarshal(b, &a); err != nil || !strings.HasPrefix(a.Kind, "backup") {
		return nil
	}
	a.ID, a.At = 0, time.Now().Unix()
	return s.AddActivity(&a)
}
