package httpapi

import (
	"net/http"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// The settings screen: administrators only.

func settingsView(s domain.Settings) map[string]any {
	return map[string]any{
		"settings": s,
		"choices":  map[string]any{"h264_profile": domain.H264Profiles, "deinterlace": domain.DeinterlaceModes},
	}
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, settingsView(s.settings.Get()))
}

// handleSettingsUpdate changes the settings the body names; the others stay.
func (s *Server) handleSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	if payload == nil {
		jsonError(w, 400, "invalid_json", "Invalid JSON")
		return
	}
	cur, err := s.settings.Update(compat.MarshalJSON(payload, ""))
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, settingsView(cur))
}

// handleJellyfinTest checks a Jellyfin server's address before it is saved: {"url"} gives {"name", "version"}.
func (s *Server) handleJellyfinTest(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	name, version, err := s.accounts.TestJellyfin(str(payload, "url"))
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"name": name, "version": version})
}
