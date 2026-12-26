package httpapi

import (
	"net/http"
	"strconv"

	"streamiso/internal/app"
	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// UsePlaylists gives the API the users' playlists (without them, /api/playlists answers 404).
func (s *Server) UsePlaylists(p *app.Playlists) { s.playlists = p }

// playlistID is the playlist the route names; false (answered) when there is none to name.
func (s *Server) playlistID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if err != nil || id <= 0 || s.playlists == nil {
		answerError(w, &app.Failure{Status: 404, Code: "no_such_playlist", Msg: "There is no such playlist"})
		return 0, false
	}
	return id, true
}

func (s *Server) handlePlaylists(w http.ResponseWriter, r *http.Request) {
	if s.playlists == nil {
		writeJSON(w, 200, map[string]any{"playlists": []any{}})
		return
	}
	list, err := s.playlists.List(userOf(r))
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"playlists": list})
}

func (s *Server) handlePlaylist(w http.ResponseWriter, r *http.Request) {
	id, ok := s.playlistID(w, r)
	if !ok {
		return
	}
	out, err := s.playlists.Get(userOf(r), id)
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) handlePlaylistCreate(w http.ResponseWriter, r *http.Request) {
	if s.playlists == nil {
		answerError(w, &app.Failure{Status: 404, Code: "no_such_playlist", Msg: "There is no such playlist"})
		return
	}
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	out, err := s.playlists.Create(userOf(r), payload)
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 201, out)
}

// handlePlaylistChange is PUT (rename, items replaced), DELETE and POST .../items (one item added).
func (s *Server) handlePlaylistChange(w http.ResponseWriter, r *http.Request) {
	id, ok := s.playlistID(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodDelete {
		if err := s.playlists.Delete(userOf(r), id); err != nil {
			answerError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	var out map[string]any
	var err error
	if r.Method == http.MethodPost {
		out, err = s.playlists.Add(userOf(r), id, payload)
	} else {
		out, err = s.playlists.Update(userOf(r), id, payload)
	}
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, out)
}

// handlePlaylistPlay plays a playlist ({"from": n}: from its item n, from 0) in the session the login gets, as
// POST /api/play/<disc> does; {"together": true} turns watching together on.
func (s *Server) handlePlaylistPlay(w http.ResponseWriter, r *http.Request) {
	id, ok := s.playlistID(w, r)
	if !ok {
		return
	}
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	from := int64(0)
	if payload != nil && payload["from"] != nil {
		if from, ok = wholeNumber(payload["from"]); !ok {
			answerError(w, &app.Failure{Status: 400, Code: "no_such_item", Msg: "The playlist has no such item"})
			return
		}
	}
	q, err := s.playlists.Queue(userOf(r), id, int(from))
	if err != nil {
		answerError(w, err)
		return
	}
	out, err := s.sessions.PlayQueue(q, userOf(r), sessionOf(r))
	if err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityPlay, nil, "playlist")
	if payload != nil && compat.Truthy(payload["together"]) {
		sid, _ := out["session"].(string)
		if err := s.sessions.SetTogether(sid, userOf(r), true); err != nil {
			answerError(w, err)
			return
		}
		out["together"] = true
	}
	writeJSON(w, 200, out)
}
