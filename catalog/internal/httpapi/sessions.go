package httpapi

// Player sessions (app/sessions.go): /api/sessions lists them, and /api/sessions/<id>/... plays, stops, sends
// commands and reads the state of one. POST /api/play/<disc> plays a disc in the session it picks.

import (
	"net/http"
	"slices"

	"streamiso/internal/app"
	"streamiso/internal/domain"
)

// sessionID is the session a route names.
func sessionID(r *http.Request) string { return r.PathValue("sid") }

// player is the playback of the session the route names; nil after answering 404 no_such_session.
func (s *Server) player(w http.ResponseWriter, r *http.Request) *app.Playback {
	p, err := s.sessions.Playback(sessionID(r))
	if err != nil {
		answerError(w, err)
		return nil
	}
	return p
}

// seen runs a handler of a session unless it plays a disc the user may not see (another library's, or one not
// for a Kids account): that session answers as if there were none.
func (s *Server) seen(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := s.player(w, r)
		if p == nil {
			return
		}
		if d := p.Playing(); d != nil && !s.library.Visible(userOf(r), d) {
			answerError(w, app.NoSuchSession())
			return
		}
		h(w, r)
	}
}

func (s *Server) playerSessionView(ps *app.PlayerSession) map[string]any {
	out := map[string]any{"id": ps.ID, "disc": nil, "opened_by": nil, "viewers": []any{}, "together": ps.Together, "busy": ps.Disc != nil}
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

// listed tells whether the list of sessions shows one to a user: whoever opened its disc, and everyone while watching
// together is on. One nobody is known to have opened (after a restart) shows to who watches it.
func listed(ps *app.PlayerSession, u *domain.User) bool {
	if ps.Disc == nil || ps.Together {
		return true
	}
	if ps.OpenedBy != nil {
		return ps.OpenedBy.UserID == u.ID
	}
	return slices.ContainsFunc(ps.Viewers, func(v app.Viewer) bool { return v.UserID == u.ID })
}

// handleSessions lists the sessions: {"sessions": [...]}. One that is not for the user (listed), or plays a disc they
// may not see, is only "busy". ?all=1 lists what everyone plays to an administrator, for the dashboard.
func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	list, u := s.sessions.List(), userOf(r)
	all := u.Admin && r.URL.Query().Get("all") == "1"
	out := make([]any, len(list))
	for i := range list {
		if d := list[i].Disc; d != nil && (!s.library.Visible(u, d) || !all && !listed(&list[i], u)) {
			out[i] = map[string]any{"id": list[i].ID, "disc": nil, "opened_by": nil, "viewers": []any{}, "together": false, "busy": true}
			continue
		}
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
	out["player"] = s.playerInfo(p, ps.ID, r)
	writeJSON(w, 200, out)
}
