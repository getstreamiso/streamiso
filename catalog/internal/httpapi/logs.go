package httpapi

import (
	"net/http"

	"streamiso/internal/logbook"
)

// UsePlayerLog gives the server how to read the player's last log lines.
func (s *Server) UsePlayerLog(read func() ([]logbook.Line, error)) { s.playerLog = read }

// handleLogs is the last lines of a log, newest first, for the settings' Logs (administrators): ?source=catalog
// (the default) or player, ?min=warning for only the warnings and the errors. Gives {"source", "lines"}.
func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	source, min := r.URL.Query().Get("source"), r.URL.Query().Get("min")
	if source == "" {
		source = "catalog"
	}
	if (source != "catalog" && source != "player") || (min != "" && min != logbook.Warning) {
		jsonError(w, 400, "bad_log", "No such log")
		return
	}
	lines := []logbook.Line{}
	switch {
	case source == "catalog" && s.logbook != nil:
		lines = s.logbook.Lines(min)
	case source == "player" && s.playerLog != nil:
		all, err := s.playerLog()
		if err != nil {
			jsonErrorParams(w, 502, "player_log_unavailable", "The player's log cannot be read: "+err.Error(),
				map[string]any{"reason": err.Error()})
			return
		}
		for _, l := range all {
			if min == "" || l.Level != logbook.Info {
				lines = append(lines, l)
			}
		}
	}
	writeJSON(w, 200, map[string]any{"source": source, "lines": lines})
}
