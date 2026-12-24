package httpapi

// Player sessions (app/sessions.go): /api/sessions lists them, and /api/sessions/<id>/... plays, stops, sends
// commands and reads the state of one. The routes of before (/api/play/<disc>, /api/stop, /api/player...) are
// the same handlers, for the session "main".

import (
	"net/http"

	"streamiso/internal/app"
)

// sessionID is the session a route names, "main" for the routes of before.
func sessionID(r *http.Request) string {
	if id := r.PathValue("sid"); id != "" {
		return id
	}
	return app.MainSession
}

// player is the playback of the session the route names; nil after answering 404 no_such_session.
func (s *Server) player(w http.ResponseWriter, r *http.Request) *app.Playback {
	p, err := s.sessions.Playback(sessionID(r))
	if err != nil {
		answerError(w, err)
		return nil
	}
	return p
}

func (s *Server) playerSessionView(ps *app.PlayerSession) map[string]any {
	out := map[string]any{"id": ps.ID, "disc": nil, "opened_by": nil, "viewers": []any{}}
	if d := ps.Disc; d != nil {
		out["disc"] = map[string]any{"id": d.ID, "title": s.library.ShownTitle(d), "kind": d.Kind}
	}
	if o := ps.OpenedBy; o != nil {
		out["opened_by"] = map[string]any{"user": map[string]any{"id": o.UserID, "name": o.UserName}, "at": o.At.Unix()}
	}
	viewers := make([]any, 0, len(ps.Viewers))
	for _, v := range ps.Viewers {
		view := map[string]any{"user": map[string]any{"id": v.UserID, "name": v.UserName}, "device": nil,
			"since": v.Since.Unix()}
		if v.Device.ID != 0 {
			view["device"] = map[string]any{"id": v.Device.ID, "kind": v.Device.Kind, "name": v.Device.Name,
				"agent": v.Device.Agent}
		}
		viewers = append(viewers, view)
	}
	out["viewers"] = viewers
	return out
}

// handleSessions lists the sessions: {"sessions": [...]}.
func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	list := s.sessions.List()
	out := make([]any, len(list))
	for i := range list {
		out[i] = s.playerSessionView(&list[i])
	}
	writeJSON(w, 200, map[string]any{"sessions": out})
}

// handleSession is one session, with what GET /api/player gives in "player".
func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	ps, err := s.sessions.Get(sessionID(r))
	if err != nil {
		answerError(w, err)
		return
	}
	p, _ := s.sessions.Playback(ps.ID)
	out := s.playerSessionView(ps)
	out["player"] = s.playerInfo(p, r)
	writeJSON(w, 200, out)
}
