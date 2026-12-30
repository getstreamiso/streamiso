package httpapi

// Invitations: the administrator's list of them, and the page and calls a guest's link opens.

import (
	"net/http"
	"strconv"

	"streamiso/internal/domain"
)

func inviteView(inv *domain.Invite) map[string]any {
	return map[string]any{"id": inv.ID, "username": inv.Username, "name": inv.Name, "admin": inv.Admin,
		"can_edit": inv.Admin || inv.CanEdit, "all_libraries": inv.Admin || inv.AllLibraries, "libraries": anyList(inv.Libraries),
		"kids": inv.Kids, "by": inv.ByName, "created": inv.Created, "expires": inv.Expires}
}

func (s *Server) handleInvites(w http.ResponseWriter, r *http.Request) {
	list, err := s.accounts.Invites()
	if err != nil {
		panic(err)
	}
	out := make([]any, len(list))
	for i := range list {
		out[i] = inviteView(&list[i])
	}
	writeJSON(w, 200, map[string]any{"invites": out})
}

// handleInviteCreate makes an invitation: {"username"?, "name"?, "admin"?, "can_edit"?, "all_libraries"?,
// "libraries"?, "kids"?} gives it, with the token
// and the path of its link (and the whole link, with an address to share in the settings), shown only now.
func (s *Server) handleInviteCreate(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	if payload == nil {
		jsonError(w, 400, "invalid_json", "Invalid JSON")
		return
	}
	inv, token, err := s.accounts.Invite(userOf(r), userChange(payload))
	if err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityInviteCreated, nil, inv.Name)
	out := inviteView(inv)
	out["token"] = token
	out["path"] = "/invite/" + token
	if public := s.settings.Get().PublicURL; public != "" {
		out["url"] = public + "/invite/" + token
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleInviteDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("iid"), 10, 64)
	if err := s.accounts.RevokeInvite(id); err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityInviteDeleted, nil, "")
	writeJSON(w, 200, map[string]any{"ok": true})
}

// handleInviteInfo tells a guest what their link's invitation is, for the sign-up page.
func (s *Server) handleInviteInfo(w http.ResponseWriter, r *http.Request) {
	inv, err := s.accounts.InviteFor(r.PathValue("token"))
	if err != nil {
		answerError(w, err)
		return
	}
	v := inviteView(inv)
	delete(v, "id")
	writeJSON(w, 200, v)
}

// handleInviteAccept makes the invitation's account: {"username", "name", "password", "lang"} logs the browser in
// as it.
func (s *Server) handleInviteAccept(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	u, token, err := s.accounts.AcceptInvite(r.PathValue("token"), str(payload, "username"), str(payload, "name"), str(payload, "password"),
		str(payload, "lang"), client(r, ""))
	if err != nil {
		answerError(w, err)
		return
	}
	setSession(w, r, token)
	writeJSON(w, 200, userView(u))
}

// invitePage is the sign-up a link opens. The token stays out of what the page's requests send as the referrer.
func (s *Server) invitePage(w http.ResponseWriter, r *http.Request) {
	if s.accounts.SetupNeeded() {
		http.Redirect(w, r, "/setup", http.StatusFound)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	serveFile(w, r, s.staticFile("account.html"), -1, "")
}
