package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"streamiso/internal/adapters/diskspace"
	"streamiso/internal/config"
	"streamiso/internal/logbook"
)

// dashboardProblems is how many of the recent warnings and errors the dashboard lists.
const dashboardProblems = 20

// UseDashboard gives the dashboard the log's last lines and when the server started.
func (s *Server) UseDashboard(book *logbook.Book, started time.Time) {
	s.logbook, s.started = book, started
}

// handleDashboard is the server's state for the settings' dashboard (administrators): the version and how long
// it runs, the discs, the libraries' folders that cannot be read, the database and its backups, the disks' room
// and the recent problems of the log. The sessions, the tasks, the activity and the statistics have their own
// routes.
func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"version": config.Version, "started": s.started.Unix(),
		"uptime": int64(time.Since(s.started).Seconds())}

	counts := map[string]int{"dvd": 0, "bluray": 0, "cd": 0}
	if s.catalog != nil {
		for _, d := range s.catalog.Current() {
			switch {
			case d.Kind == "cd":
				counts["cd"]++
			case d.Format == "bluray":
				counts["bluray"]++
			default:
				counts["dvd"]++
			}
		}
	}
	out["discs"] = counts

	set := s.settings.Get()
	missing := []string{}
	for _, l := range set.Libraries {
		for _, f := range l.Folders {
			if st, err := os.Stat(f); err != nil || !st.IsDir() {
				missing = append(missing, f)
			}
		}
	}
	out["libraries"] = len(set.Libraries)
	out["missing_folders"] = missing

	var dbBytes int64
	for _, f := range []string{s.cfg.DBFile, s.cfg.DBFile + "-wal"} {
		if st, err := os.Stat(f); err == nil {
			dbBytes += st.Size()
		}
	}
	out["db_bytes"] = dbBytes
	backups := map[string]any{"count": 0, "latest": nil, "file": ""}
	if s.cfg.DataDir != "" {
		entries, _ := os.ReadDir(filepath.Join(s.cfg.DataDir, "backups"))
		var latest time.Time
		n := 0
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".db") {
				continue
			}
			n++
			if info, err := e.Info(); err == nil && info.ModTime().After(latest) {
				latest = info.ModTime()
				backups["file"] = e.Name()
			}
		}
		backups["count"] = n
		if n > 0 {
			backups["latest"] = latest.Unix()
		}
	}
	out["backups"] = backups
	out["disk"] = map[string]any{"data": diskspace.Of(s.cfg.DataDir), "media": diskspace.Of(s.cfg.MediaRoot)}

	problems := []logbook.Line{}
	total := 0
	if s.logbook != nil {
		problems = s.logbook.Lines(logbook.Warning)
		total = len(problems)
		if len(problems) > dashboardProblems {
			problems = problems[:dashboardProblems]
		}
	}
	out["problems"] = problems
	out["problems_total"] = total
	writeJSON(w, 200, out)
}
