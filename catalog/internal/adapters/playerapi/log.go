package playerapi

import (
	"encoding/json"
	"fmt"

	"streamiso/internal/logbook"
)

// Log is the player's last log lines, newest first (GET /api/log, with the admin's session), for the settings'
// Logs. A player of any session answers it; the HLS of the player's own address (no session's number) does too.
func (h *HLS) Log() ([]logbook.Line, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.password() == "" {
		return nil, fmt.Errorf("no admin password for the player yet")
	}
	status, data, err := h.call("GET", "/api/log", nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("the player answered %d (an older player has no log to give)", status)
	}
	raw, _ := json.Marshal(data["lines"])
	lines := []logbook.Line{}
	if err := json.Unmarshal(raw, &lines); err != nil {
		return nil, err
	}
	return lines, nil
}
