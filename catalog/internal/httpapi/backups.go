package httpapi

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/domain"
)

// maxBackupUpload is the largest database a restore from a file takes.
const maxBackupUpload = 4 << 30

// backups are the database's copies in DATA_DIR/backups, which the settings' Backups list, give to download,
// delete and restore.
type backups struct {
	dir     string
	backup  func(ctx context.Context) (string, error) // a copy of the database now, before it is replaced
	restart func()                                    // starts the server again, which puts the backup in place

	mu        sync.Mutex
	restoring bool
}

// UseBackups gives the server the backups' folder, how to make one now and how to start again.
func (s *Server) UseBackups(dir string, backup func(ctx context.Context) (string, error), restart func()) {
	s.backups = &backups{dir: dir, backup: backup, restart: restart}
}

// backupName tells whether name is one of the backups' files (and not a path elsewhere).
func backupName(name string) bool {
	return name == filepath.Base(name) && strings.HasPrefix(name, "streamiso-") && strings.HasSuffix(name, ".db")
}

// handleBackups lists the backups, newest first: {"backups": [{"name", "size", "at"}], "restoring": bool}.
func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request) {
	list := []map[string]any{}
	restoring := false
	if b := s.backups; b != nil {
		entries, _ := os.ReadDir(b.dir)
		for _, e := range entries {
			info, err := e.Info()
			if e.IsDir() || !backupName(e.Name()) || err != nil {
				continue
			}
			list = append(list, map[string]any{"name": e.Name(), "size": info.Size(), "at": info.ModTime().Unix()})
		}
		b.mu.Lock()
		restoring = b.restoring
		b.mu.Unlock()
	}
	sort.Slice(list, func(i, j int) bool { return list[i]["name"].(string) > list[j]["name"].(string) })
	writeJSON(w, 200, map[string]any{"backups": list, "restoring": restoring})
}

// backupPath is the file of the backup the request names, or "" (answered 404).
func (s *Server) backupPath(w http.ResponseWriter, r *http.Request) string {
	name := r.PathValue("name")
	if s.backups != nil && backupName(name) {
		p := filepath.Join(s.backups.dir, name)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	jsonError(w, 404, "no_such_backup", "No such backup")
	return ""
}

func (s *Server) handleBackupFile(w http.ResponseWriter, r *http.Request) {
	p := s.backupPath(w, r)
	if p == "" {
		return
	}
	f, err := os.Open(p)
	if err != nil {
		answerError(w, err)
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(p)+`"`)
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func (s *Server) handleBackupDelete(w http.ResponseWriter, r *http.Request) {
	p := s.backupPath(w, r)
	if p == "" {
		return
	}
	if err := os.Remove(p); err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityBackupDeleted, nil, filepath.Base(p))
	s.handleBackups(w, r)
}

// handleBackupRestore restores one of the backups: the server copies the database as it is now into a new
// backup, then starts again with the chosen one (202 {"restarting": true, "backup": the new backup's name}).
func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	p := s.backupPath(w, r)
	if p == "" {
		return
	}
	s.restore(w, r, p, filepath.Base(p))
}

// handleBackupUpload restores the database the request's body is (a backup downloaded before, or kept from
// another machine).
func (s *Server) handleBackupUpload(w http.ResponseWriter, r *http.Request) {
	if s.backups == nil {
		jsonError(w, 404, "no_such_backup", "No backups here")
		return
	}
	tmp, err := os.CreateTemp(s.cfg.DataDir, "upload-*.db")
	if err != nil {
		answerError(w, err)
		return
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, http.MaxBytesReader(w, r.Body, maxBackupUpload))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			jsonError(w, 413, "backup_too_large", "The file is too large (at most 4 GiB)")
			return
		}
		jsonError(w, 400, "upload_incomplete", "The file did not arrive whole")
		return
	}
	s.restore(w, r, tmp.Name(), "")
}

func (s *Server) restore(w http.ResponseWriter, r *http.Request, src, name string) {
	b := s.backups
	b.mu.Lock()
	if b.restoring {
		b.mu.Unlock()
		jsonError(w, 409, "restoring", "A backup is being restored")
		return
	}
	b.restoring = true
	b.mu.Unlock()
	done := false
	defer func() {
		if !done {
			b.mu.Lock()
			b.restoring = false
			b.mu.Unlock()
		}
	}()

	u, c := userOf(r), client(r, "")
	line := domain.Activity{Kind: domain.ActivityBackupRestored, Detail: name, Addr: c.Addr}
	if u != nil {
		line.UserID, line.User = u.ID, u.Name
		if line.User == "" {
			line.User = u.Username
		}
	}
	err := sqlitestore.StageRestore(s.cfg.DBFile, src, line)
	switch {
	case errors.Is(err, sqlitestore.ErrNotBackup):
		jsonError(w, 400, "not_a_backup", "This is not a StreamISO database, or it is damaged")
		return
	case errors.Is(err, sqlitestore.ErrNewerBackup):
		jsonError(w, 400, "newer_backup", "This database is from a newer StreamISO")
		return
	case err != nil:
		answerError(w, err)
		return
	}
	// the database as it is now, so that the restore can be undone (staged first: making it may remove the
	// oldest backup, which may be the one restored)
	safety, err := b.backup(r.Context())
	if err != nil {
		log.Printf("WARNING: No backup of the database before the restore: %v", err)
	}
	done = true
	log.Printf("Restoring the database from %s: starting again", map[bool]string{true: name, false: "an uploaded file"}[name != ""])
	writeJSON(w, 202, map[string]any{"restarting": true, "backup": safety})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	go func() {
		time.Sleep(300 * time.Millisecond) // the answer leaves first
		b.restart()
	}()
}
