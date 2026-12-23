// Package sqlitestore keeps the user's data in DATA_DIR/streamiso.db, an SQLite database: the edits of each disc
// and where each disc was left. It implements ports.Library and ports.Resume.
//
// The schema grows by numbered migrations (PRAGMA user_version counts the ones applied). The first one imports
// the files the catalog used before, library.json and resume.json, and renames them *.migrated, as a backup.
//
// Each disc's record is kept as JSON with its numbers as written (compat.DecodeJSON), so the API answers what it
// answered when the records lived in library.json.
package sqlitestore

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"

	_ "modernc.org/sqlite" // the "sqlite" driver, in pure Go: the catalog builds without cgo

	"streamiso/internal/compat"
)

type Store struct {
	db *sql.DB

	libMu sync.Mutex

	resumeMu    sync.Mutex
	resumeCache map[string]any
}

// Files names the database and the older files the first migration imports.
type Files struct {
	DB, Library, Resume string
}

// Open opens (or creates) the database and brings its schema up to date.
func Open(f Files) (*Store, error) {
	// The rollback journal rather than WAL: WAL needs shared memory, which a folder shared from Windows or
	// macOS into the container (Docker Desktop) does not always give. One connection: only this process uses
	// the file, and the writes are small.
	db, err := sql.Open("sqlite", "file:"+f.DB+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(FULL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", f.DB, err)
	}
	s := &Store{db: db}
	if err := s.migrate(f); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", f.DB, err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ---------------------------------------------------------------------------------- migrations

// A migration runs in the transaction that records it, so a failed one leaves the database as it was.
type migration func(tx *sql.Tx, f Files) (after func(), err error)

var migrations = []migration{
	// 1: the edits and the resume positions, imported from library.json and resume.json
	func(tx *sql.Tx, f Files) (func(), error) {
		if _, err := tx.Exec(`
			CREATE TABLE disc_edits (fp TEXT PRIMARY KEY, data TEXT NOT NULL) STRICT;
			CREATE TABLE resume (fp TEXT PRIMARY KEY, data TEXT NOT NULL) STRICT;`); err != nil {
			return nil, err
		}
		var imported []string
		for _, src := range []struct{ file, table string }{{f.Library, "disc_edits"}, {f.Resume, "resume"}} {
			n, ok, err := importFile(tx, src.file, src.table)
			if err != nil {
				return nil, err
			}
			if ok {
				log.Printf("Imported %d records from %s into the database", n, src.file)
				imported = append(imported, src.file)
			}
		}
		return func() {
			for _, file := range imported {
				if err := os.Rename(file, file+".migrated"); err != nil {
					log.Printf("WARNING: Could not rename %s (it is in the database now, and is no longer read): %v", file, err)
				}
			}
		}, nil
	},
}

func (s *Store) migrate(f Files) error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("the database is from a newer StreamISO (schema %d, this one knows %d)", version, len(migrations))
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		after, err := migrations[i](tx, f)
		if err == nil {
			_, err = tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1))
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if after != nil {
			after()
		}
	}
	return nil
}

// importFile copies a JSON object file ({fp: record}) into a table. ok is false when there is no such file. A file
// that is not a JSON object is left as it is, with a warning: the catalog read it as empty before, too.
func importFile(tx *sql.Tx, file, table string) (n int, ok bool, err error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	v, err := compat.DecodeJSON(data)
	m, isObject := v.(map[string]any)
	if err != nil || !isObject {
		log.Printf("WARNING: %s is not a JSON object; it was not imported, and stays as it is", file)
		return 0, false, nil
	}
	if err := insertAll(tx, table, m); err != nil {
		return 0, false, err
	}
	return len(m), true, nil
}

func insertAll(tx *sql.Tx, table string, m map[string]any) error {
	stmt, err := tx.Prepare("INSERT INTO " + table + " (fp, data) VALUES (?, ?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for fp, rec := range m {
		if _, err := stmt.Exec(fp, string(compat.MarshalJSON(rec, ""))); err != nil {
			return err
		}
	}
	return nil
}

// readAll is a table as {fp: record}. A record that is not valid JSON (written by hand) is skipped.
func (s *Store) readAll(table string) (map[string]any, error) {
	rows, err := s.db.Query("SELECT fp, data FROM " + table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]any{}
	for rows.Next() {
		var fp, data string
		if err := rows.Scan(&fp, &data); err != nil {
			return nil, err
		}
		if v, err := compat.DecodeJSON([]byte(data)); err == nil {
			out[fp] = v
		}
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------------- disc edits

// Library is the ports.Library of this store.
func (s *Store) Library() *Library { return (*Library)(s) }

type Library Store

func (l *Library) Lock()   { l.libMu.Lock() }
func (l *Library) Unlock() { l.libMu.Unlock() }

// Load is every disc's edits, read afresh: the callers change the map they get.
func (l *Library) Load() map[string]any {
	m, err := (*Store)(l).readAll("disc_edits")
	if err != nil {
		log.Printf("WARNING: Could not read the disc edits: %v", err)
		return map[string]any{}
	}
	return m
}

// Save replaces every disc's edits, in one transaction.
func (l *Library) Save(lib map[string]any) error {
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM disc_edits"); err == nil {
		err = insertAll(tx, "disc_edits", lib)
	}
	if err == nil {
		return tx.Commit()
	}
	_ = tx.Rollback()
	return err
}

// DropSeriesEdits removes the old "series" edit field: the title now names the series of a season disc.
func (s *Store) DropSeriesEdits() error {
	l := s.Library()
	l.Lock()
	defer l.Unlock()
	lib := l.Load()
	changed := 0
	for _, v := range lib {
		if rec, ok := v.(map[string]any); ok {
			if _, has := rec["series"]; has {
				delete(rec, "series")
				changed++
			}
		}
	}
	if changed == 0 {
		return nil
	}
	for fp, v := range lib {
		if rec, ok := v.(map[string]any); ok && len(rec) == 0 {
			delete(lib, fp) // an edit that held only a series name
		}
	}
	if err := l.Save(lib); err != nil {
		return err
	}
	log.Printf("Removed the series field from %d edited discs", changed)
	return nil
}

// ---------------------------------------------------------------------------------- resume positions

// Resume is the ports.Resume of this store. The positions are cached: the status poll asks for them every second.
func (s *Store) Resume() *Resume { return (*Resume)(s) }

type Resume Store

func (r *Resume) loadLocked() {
	if r.resumeCache == nil {
		m, err := (*Store)(r).readAll("resume")
		if err != nil {
			log.Printf("WARNING: Could not read the resume positions: %v", err)
			m = map[string]any{}
		}
		r.resumeCache = m
	}
}

// All is a copy of every saved position.
func (r *Resume) All() map[string]any {
	r.resumeMu.Lock()
	defer r.resumeMu.Unlock()
	r.loadLocked()
	return compat.CopyMap(r.resumeCache)
}

func (r *Resume) Get(fp string) map[string]any {
	e, _ := r.All()[fp].(map[string]any)
	return e
}

// Set saves (or with nil forgets) where a disc was left.
func (r *Resume) Set(fp string, entry map[string]any) {
	r.resumeMu.Lock()
	defer r.resumeMu.Unlock()
	r.loadLocked()
	var err error
	if entry == nil {
		if _, ok := r.resumeCache[fp]; !ok {
			return
		}
		delete(r.resumeCache, fp)
		_, err = r.db.Exec("DELETE FROM resume WHERE fp = ?", fp)
	} else {
		r.resumeCache[fp] = entry
		_, err = r.db.Exec("INSERT INTO resume (fp, data) VALUES (?, ?) ON CONFLICT (fp) DO UPDATE SET data = excluded.data",
			fp, string(compat.MarshalJSON(entry, "")))
	}
	if err != nil {
		log.Printf("WARNING: Could not save the resume position: %v", err)
	}
}
