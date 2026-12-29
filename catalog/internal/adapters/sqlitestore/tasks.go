package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"streamiso/internal/domain"
)

// TaskState reads a task's triggers (custom: false when the defaults apply) and last run (nil: never ran).
func (s *Store) TaskState(id string) (triggers []domain.TaskTrigger, custom bool, last *domain.TaskRun, err error) {
	var trig sql.NullString
	var details string
	var run domain.TaskRun
	err = s.db.QueryRow("SELECT triggers, last_start, last_end, last_result, last_details, last_error FROM tasks WHERE id = ?", id).
		Scan(&trig, &run.Start, &run.End, &run.Result, &details, &run.Error)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil, nil
	}
	if err != nil {
		return nil, false, nil, err
	}
	if trig.Valid {
		if json.Unmarshal([]byte(trig.String), &triggers) == nil {
			custom = true
		}
	}
	if details != "" {
		_ = json.Unmarshal([]byte(details), &run.Details)
	}
	if run.Start > 0 {
		last = &run
	}
	return triggers, custom, last, nil
}

// SaveTaskTriggers keeps a task's triggers; nil goes back to its defaults.
func (s *Store) SaveTaskTriggers(id string, triggers []domain.TaskTrigger) error {
	var value any
	if triggers != nil {
		data, err := json.Marshal(triggers)
		if err != nil {
			return err
		}
		value = string(data)
	}
	_, err := s.db.Exec(`INSERT INTO tasks (id, triggers) VALUES (?, ?)
		ON CONFLICT (id) DO UPDATE SET triggers = excluded.triggers`, id, value)
	return err
}

// SaveTaskRun keeps a task's last run.
func (s *Store) SaveTaskRun(id string, run domain.TaskRun) error {
	details := ""
	if len(run.Details) > 0 {
		data, err := json.Marshal(run.Details)
		if err != nil {
			return err
		}
		details = string(data)
	}
	_, err := s.db.Exec(`INSERT INTO tasks (id, last_start, last_end, last_result, last_details, last_error) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET last_start = excluded.last_start, last_end = excluded.last_end,
		last_result = excluded.last_result, last_details = excluded.last_details, last_error = excluded.last_error`,
		id, run.Start, run.End, run.Result, details, run.Error)
	return err
}

// backupPrefix starts the name of each backup of the database.
const backupPrefix = "streamiso-"

// Backup copies the database, whole and consistent, into a new file in dir (made if missing), and keeps the
// newest keep backups there. It returns the new file's name.
func (s *Store) Backup(ctx context.Context, dir string, keep int) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	_ = os.Chmod(dir, 0o700) // one made before; the copies hold what the database does
	stamp := backupPrefix + time.Now().Format("20060102-150405")
	name := stamp + ".db"
	for i := 2; ; i++ { // two in the same second (the copy a restore makes first)
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			break
		}
		name = fmt.Sprintf("%s-%d.db", stamp, i)
	}
	path := filepath.Join(dir, name)
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	_ = os.Chmod(path, 0o600)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return name, err
	}
	var old []string
	for _, e := range entries {
		if n := e.Name(); !e.IsDir() && strings.HasPrefix(n, backupPrefix) && strings.HasSuffix(n, ".db") {
			old = append(old, n)
		}
	}
	sort.Strings(old) // by date, as the names hold it
	for len(old) > keep {
		if err := os.Remove(filepath.Join(dir, old[0])); err != nil {
			return name, fmt.Errorf("removing an old backup: %w", err)
		}
		old = old[1:]
	}
	return name, nil
}

// Optimize refreshes the statistics the queries are planned with and compacts the file, giving back the space
// of what was deleted. It returns the bytes given back.
func (s *Store) Optimize(ctx context.Context) (int64, error) {
	size := func() int64 {
		var pages, pageSize int64
		_ = s.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages)
		_ = s.db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize)
		return pages * pageSize
	}
	before := size()
	if _, err := s.db.ExecContext(ctx, "ANALYZE"); err != nil {
		return 0, err
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM"); err != nil {
		return 0, err
	}
	return max(before-size(), 0), nil
}
