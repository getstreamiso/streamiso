package httpapi

// Watching together (app/syncplay.go): a session's group (who watches, who may control it, its chat), its chat
// messages and reactions, and who may control it.

import (
	"net/http"
	"sort"
	"strconv"

	"streamiso/internal/app"
	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// mayControl answers 403 not_in_control (or 404) and false when the user may not control the session.
func (s *Server) mayControl(w http.ResponseWriter, r *http.Request) bool {
	return s.allowed(w, r, s.sessions.MayControl)
}

func (s *Server) allowed(w http.ResponseWriter, r *http.Request, may func(string, *domain.User) (bool, error)) bool {
	ok, err := may(sessionID(r), userOf(r))
	if err != nil {
		answerError(w, err)
		return false
	}
	if !ok {
		answerError(w, app.NotInControl())
		return false
	}
	return true
}

func chatView(m app.ChatMessage) map[string]any {
	out := map[string]any{"id": m.ID, "user": map[string]any{"id": m.UserID, "name": m.UserName}, "at": m.At.Unix(),
		"text": nil, "reaction": nil}
	if m.Reaction != "" {
		out["reaction"] = m.Reaction
	} else {
		out["text"] = m.Text
	}
	return out
}

// handleGroup is a session as GET /api/sessions/<id> gives it, with who may control it, whether the caller may,
// and the messages after ?after=<id>. Asking for it counts as watching the session, unless ?remote=1.
func (s *Server) handleGroup(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	sid, u := sessionID(r), userOf(r)
	g, err := s.sessions.Group(sid, u, after)
	if err != nil {
		answerError(w, err)
		return
	}
	if !remoteControl(r) {
		s.sessions.Watching(sid, u, sessionOf(r))
	}
	ps, err := s.sessions.Get(sid)
	if err != nil {
		answerError(w, err)
		return
	}
	out := s.playerSessionView(ps)
	users := make([]any, 0, len(g.Control.Users))
	ids := make([]int64, 0, len(g.Control.Users))
	for id := range g.Control.Users {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		users = append(users, map[string]any{"id": id, "name": g.Control.Users[id]})
	}
	list := make([]any, 0, len(g.Messages))
	for _, m := range g.Messages {
		list = append(list, chatView(m))
	}
	out["together"] = g.On
	out["control"] = map[string]any{"everyone": g.Control.Everyone, "users": users}
	out["can_control"] = g.MayControl
	out["can_set_control"] = g.Opener
	out["can_switch"] = g.Owner
	out["messages"] = list
	out["last"] = g.Last
	out["reactions"] = app.Reactions
	writeJSON(w, 200, out)
}

// handleChat sends {"text"} or {"reaction"} to a session's chat, and answers the message.
func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	text, _ := payload["text"].(string)
	reaction, _ := payload["reaction"].(string)
	m, err := s.sessions.Say(sessionID(r), userOf(r), text, reaction)
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, chatView(m))
}

// handleTogether turns watching together on or off: {"on": bool}. Answers like handleGroup.
func (s *Server) handleTogether(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	if err := s.sessions.SetTogether(sessionID(r), userOf(r), compat.Truthy(payload["on"])); err != nil {
		answerError(w, err)
		return
	}
	s.handleGroup(w, r)
}

// handleControl sets who may control a session: {"everyone": bool, "users": [ids]}.
func (s *Server) handleControl(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	var users []int64
	list, _ := payload["users"].([]any)
	for _, v := range list {
		if id, ok := compat.ToFloat(v); ok && compat.IsInt(v) && id > 0 {
			users = append(users, int64(id))
		}
	}
	if err := s.sessions.SetControl(sessionID(r), userOf(r), compat.Truthy(payload["everyone"]), users); err != nil {
		answerError(w, err)
		return
	}
	s.handleGroup(w, r)
}
