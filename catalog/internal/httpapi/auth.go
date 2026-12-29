package httpapi

// Who is calling. A browser logs in (POST /api/auth/login) and is then known by a session cookie, HttpOnly
// and SameSite=Strict, so another website's page can neither read it nor send it. An app logs in with
// POST /api/auth/token (or Quick Connect, without a password: see app/quickconnect.go) and keeps the token
// it gets, which it sends as "Authorization: Bearer"; an
// administrator's API key (for scripts) is sent the same way. Each login is a device the user can see and end.
//
// Covers and the plain video's files are fetched by <img> and <video>, which send no header: an app adds the
// media token it gets with the library (?t=, a day long) to their URLs; a browser's own pages send the cookie.
//
// Everything else needs a user, except: the login and setup pages and their API, the static files, /healthz and
// /api/info. While there is no account at all, every page leads to /setup.

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"streamiso/internal/app"
	"streamiso/internal/compat"
	"streamiso/internal/config"
	"streamiso/internal/domain"
)

const sessionCookie = "streamiso_session"

type userKey struct{}
type sessionKey struct{}

// userOf is the user a handler wrapped by need runs for.
func userOf(r *http.Request) *domain.User {
	u, _ := r.Context().Value(userKey{}).(*domain.User)
	return u
}

// sessionOf is the login a handler wrapped by need runs for (nil for a media token).
func sessionOf(r *http.Request) *domain.Session {
	ss, _ := r.Context().Value(sessionKey{}).(*domain.Session)
	return ss
}

// bearerToken is the token of an "Authorization: Bearer" header, or "".
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// currentToken is the token the caller logged in with: its bearer token, or the cookie of a page of this server.
func currentToken(r *http.Request) string {
	if t := bearerToken(r); t != "" {
		return t
	}
	if c, err := r.Cookie(sessionCookie); err == nil && !foreign(r) {
		return c.Value
	}
	return ""
}

// whoIs is the caller and its login: an app's or a key's bearer token, else the cookie of a page of this
// server (never of another origin, see origin.go); nils for nobody.
func (s *Server) whoIs(r *http.Request) (*domain.User, *domain.Session) {
	if t := bearerToken(r); t != "" {
		return s.accounts.Who(t, true, clientAddr(r))
	}
	if c, err := r.Cookie(sessionCookie); err == nil && !foreign(r) {
		return s.accounts.Who(c.Value, false, clientAddr(r))
	}
	return nil, nil
}

// need runs a handler for a user who may: 401 without one (setup_required while there is no account), 403 when
// may says no.
func (s *Server) need(may func(*domain.User) bool, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ss := s.whoIs(r)
		if u == nil {
			s.unknown(w)
			return
		}
		if may != nil && !may(u) {
			jsonError(w, 403, "not_allowed", "Your account may not do this")
			return
		}
		ctx := context.WithValue(context.WithValue(r.Context(), userKey{}, u), sessionKey{}, ss)
		h(w, r.WithContext(ctx))
	}
}

// unknown answers a call with no user: 401, setup_required while there is no account.
func (s *Server) unknown(w http.ResponseWriter) {
	if s.accounts.SetupNeeded() {
		jsonError(w, 401, "setup_required", "StreamISO is not set up yet: open it in a browser")
	} else {
		jsonError(w, 401, "login_required", "Log in first")
	}
}

// needMedia runs a handler of covers and plain video for a logged-in caller, or one whose URL holds a media
// token (?t=).
func (s *Server) needMedia(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, _ := s.whoIs(r)
		if u == nil {
			if t := r.URL.Query().Get("t"); t != "" {
				u = s.accounts.MediaUser(t)
			}
		}
		if u == nil {
			s.unknown(w)
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
	}
}

func anyone(*domain.User) bool          { return true }
func editor(u *domain.User) bool        { return u.MayEdit() }
func administrator(u *domain.User) bool { return u.Admin }

// page serves one of the pages to a user who is logged in, else leads to the login (or the setup).
func (s *Server) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.accounts.SetupNeeded() {
			http.Redirect(w, r, "/setup", http.StatusFound)
			return
		}
		if u, _ := s.whoIs(r); u == nil {
			http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
			return
		}
		serveFile(w, r, s.staticFile(name), -1, "")
	}
}

// accountPage serves the login and setup pages: /setup only while there is no account, /login only after.
func (s *Server) accountPage(setup bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if needed := s.accounts.SetupNeeded(); needed != setup {
			to := "/login"
			if needed {
				to = "/setup"
			}
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		serveFile(w, r, s.staticFile("account.html"), -1, "")
	}
}

// ---------------------------------------------------------------------------------- sessions

func userView(u *domain.User) map[string]any {
	return map[string]any{"id": u.ID, "username": u.Username, "name": u.Name, "admin": u.Admin, "can_edit": u.MayEdit(),
		"all_libraries": u.Admin || u.AllLibraries, "libraries": anyList(u.Libraries), "kids": u.Kids, "lang": u.Lang,
		"created": u.Created, "jellyfin": u.JellyfinID != "", "avatar": avatarURL(u.Avatar), "quality": u.Quality}
}

func anyList(list []string) []any {
	out := make([]any, len(list))
	for i, x := range list {
		out[i] = x
	}
	return out
}

// secure: the browser reached the server over HTTPS (itself, or a reverse proxy that says so).
func secure(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func setSession(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: secure(r),
		SameSite: http.SameSiteStrictMode, MaxAge: int(app.SessionIdle / time.Second)})
}

func clearSession(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: secure(r),
		SameSite: http.SameSiteStrictMode, MaxAge: -1})
}

// clientAddr is the caller's address, for the login throttle.
func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// client is who logs in, for the list of devices: name is what an app calls its device.
func client(r *http.Request, name string) app.Client {
	return app.Client{Agent: r.UserAgent(), Addr: clientAddr(r), Name: name}
}

func str(payload map[string]any, key string) string {
	if payload == nil {
		return ""
	}
	s, _ := payload[key].(string)
	return s
}

// strPtr is a string field, or nil when the payload does not have it.
func strPtr(payload map[string]any, key string) *string {
	if s, ok := payload[key].(string); ok {
		return &s
	}
	return nil
}

func (s *Server) handleSetupInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"needed": s.accounts.SetupNeeded()})
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	u, token, err := s.accounts.Setup(str(payload, "username"), str(payload, "name"), str(payload, "password"), str(payload, "lang"), client(r, ""))
	if err != nil {
		answerError(w, err)
		return
	}
	setSession(w, r, token)
	writeJSON(w, 200, userView(u))
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	u, token, err := s.accounts.Login(str(payload, "username"), str(payload, "password"), domain.SessionWeb, client(r, ""))
	if err != nil {
		answerError(w, err)
		return
	}
	setSession(w, r, token)
	writeJSON(w, 200, userView(u))
}

// handleToken logs an app in: {"name", "password", "device"} gives the token it keeps and sends as
// "Authorization: Bearer", and a first media token.
func (s *Server) handleToken(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	u, token, err := s.accounts.Login(str(payload, "username"), str(payload, "password"), domain.SessionApp,
		client(r, str(payload, "device")))
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"token": token, "user": userView(u), "media_token": s.accounts.MediaToken(u.ID)})
}

// handleQuickConnect gives an app a Quick Connect code to show: {"device"} gives {"code", "secret", "expires"}.
func (s *Server) handleQuickConnect(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	q, err := s.accounts.StartQuickConnect(client(r, str(payload, "device")))
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"code": q.Code, "secret": q.Secret, "expires": q.Expires})
}

// handleQuickConnectPoll tells an app whether its code was used: {"authorized": false}, or true with what
// POST /api/auth/token gives.
func (s *Server) handleQuickConnectPoll(w http.ResponseWriter, r *http.Request) {
	a, err := s.accounts.PollQuickConnect(r.PathValue("secret"))
	if err != nil {
		answerError(w, err)
		return
	}
	if a.User == nil {
		writeJSON(w, 200, map[string]any{"authorized": false})
		return
	}
	writeJSON(w, 200, map[string]any{"authorized": true, "token": a.Token, "user": userView(a.User),
		"media_token": s.accounts.MediaToken(a.User.ID)})
}

// quickConnectCode is the {"code"} typed, its digits only: "123 456", "123-456".
func quickConnectCode(payload map[string]any) string {
	return strings.Map(func(c rune) rune {
		if c >= '0' && c <= '9' {
			return c
		}
		return -1
	}, str(payload, "code"))
}

// handleQuickConnectDevice tells what the app showing {"code"} is, before it is let in: {"name", "agent", "address"}.
func (s *Server) handleQuickConnectDevice(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	c, err := s.accounts.QuickConnectDevice(userOf(r), quickConnectCode(payload))
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"name": c.Name, "agent": c.Agent, "address": c.Addr})
}

// handleQuickConnectAuthorize lets in the app showing {"code"}, as the caller; gives {"device"}, its name.
func (s *Server) handleQuickConnectAuthorize(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	device, err := s.accounts.AuthorizeQuickConnect(userOf(r), quickConnectCode(payload))
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"device": device})
}

// handleLogout ends the caller's login: the app's token, or the browser's cookie.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.accounts.Logout(currentToken(r))
	clearSession(w, r)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// handleInfo is what an app needs to know before it logs in (and whether Jellyfin's users may). It is open to
// every origin.
func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	set := s.settings.Get()
	writeJSON(w, 200, map[string]any{"product": "StreamISO", "version": config.Version,
		"id": s.accounts.ServerID(), "name": set.ServerName,
		"setup_needed": s.accounts.SetupNeeded(), "jellyfin_login": set.JellyfinLogin && set.JellyfinURL != ""})
}

// ---------------------------------------------------------------------------------- one's own account

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	out := userView(userOf(r))
	out["media_token"] = s.accounts.MediaToken(userOf(r).ID)
	writeJSON(w, 200, out)
}

func (s *Server) handleMePut(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	u, err := s.accounts.UpdateProfile(userOf(r), strPtr(payload, "name"), strPtr(payload, "lang"))
	if err == nil {
		if q := strPtr(payload, "quality"); q != nil {
			u, err = s.accounts.SetQuality(u, *q)
		}
	}
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, userView(u))
}

func (s *Server) handleMePassword(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	if err := s.accounts.ChangePassword(userOf(r), str(payload, "current"), str(payload, "new"), currentToken(r)); err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// ---------------------------------------------------------------------------------- the administrator's

func userChange(payload map[string]any) app.UserChange {
	var c app.UserChange
	c.Username = strPtr(payload, "username")
	c.Name = strPtr(payload, "name")
	c.Password = strPtr(payload, "password")
	if b, ok := payload["admin"].(bool); ok {
		c.Admin = &b
	}
	if b, ok := payload["can_edit"].(bool); ok {
		c.CanEdit = &b
	}
	if b, ok := payload["all_libraries"].(bool); ok {
		c.AllLibraries = &b
	}
	if b, ok := payload["kids"].(bool); ok {
		c.Kids = &b
	}
	if list, ok := payload["libraries"].([]any); ok {
		ids := []string{}
		for _, x := range list {
			ids = append(ids, compat.StrOr(x, ""))
		}
		c.Libraries = &ids
	}
	return c
}

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) {
	list, err := s.accounts.List()
	if err != nil {
		panic(err)
	}
	out := make([]any, len(list))
	for i := range list {
		out[i] = userView(&list[i])
	}
	writeJSON(w, 200, map[string]any{"users": out})
}

func (s *Server) handleUserCreate(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	if payload == nil {
		jsonError(w, 400, "invalid_json", "Invalid JSON")
		return
	}
	u, err := s.accounts.Create(userChange(payload))
	if err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityUserCreated, nil, u.Name)
	writeJSON(w, 200, userView(u))
}

func pathID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	return id
}

func (s *Server) handleUserUpdate(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	if payload == nil {
		jsonError(w, 400, "invalid_json", "Invalid JSON")
		return
	}
	u, err := s.accounts.Update(userOf(r), pathID(r), userChange(payload))
	if err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityUserChanged, nil, u.Name)
	writeJSON(w, 200, userView(u))
}

func (s *Server) handleUserDelete(w http.ResponseWriter, r *http.Request) {
	name := s.accounts.UserName(pathID(r))
	if err := s.accounts.Delete(userOf(r), pathID(r)); err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityUserDeleted, nil, name)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// ---------------------------------------------------------------------------------- devices and API keys

func (s *Server) sessionView(ss *domain.Session, current *domain.Session, names map[int64]string) map[string]any {
	out := map[string]any{"id": ss.ID, "kind": ss.Kind, "name": ss.Name, "agent": ss.Agent, "addr": ss.Addr,
		"created": ss.Created, "seen": ss.Seen, "current": current != nil && current.ID == ss.ID}
	if ss.Kind != domain.SessionKey {
		out["quality"] = ss.Quality
	}
	if names != nil {
		out["user"] = map[string]any{"id": ss.UserID, "name": names[ss.UserID]}
	}
	return out
}

// listSessions answers {"devices"} or {"keys"}: one user's, or with all, everyone's, with their user.
func (s *Server) listSessions(w http.ResponseWriter, r *http.Request, all, keys bool) {
	uid := userOf(r).ID
	var names map[int64]string
	if all {
		uid = 0
		users, err := s.accounts.List()
		if err != nil {
			panic(err)
		}
		names = map[int64]string{}
		for _, u := range users {
			names[u.ID] = u.Name
		}
	}
	list, err := s.accounts.Sessions(uid, keys)
	if err != nil {
		panic(err)
	}
	out := make([]any, len(list))
	for i := range list {
		out[i] = s.sessionView(&list[i], sessionOf(r), names)
	}
	field := "devices"
	if keys {
		field = "keys"
	}
	writeJSON(w, 200, map[string]any{field: out})
}

func (s *Server) handleMyDevices(w http.ResponseWriter, r *http.Request) {
	s.listSessions(w, r, false, false)
}
func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	s.listSessions(w, r, true, false)
}
func (s *Server) handleKeys(w http.ResponseWriter, r *http.Request) { s.listSessions(w, r, true, true) }

func (s *Server) revoke(w http.ResponseWriter, r *http.Request, keys bool) {
	id, _ := strconv.ParseInt(r.PathValue("did"), 10, 64)
	if err := s.accounts.Revoke(userOf(r), id, keys); err != nil {
		answerError(w, err)
		return
	}
	if keys {
		s.record(r, domain.ActivityKeyDeleted, nil, "")
	} else {
		s.record(r, domain.ActivityDeviceRemoved, nil, "")
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleDeviceDelete(w http.ResponseWriter, r *http.Request) { s.revoke(w, r, false) }

// handleDeviceQuality sets the quality a device asks for: {"quality": "720"}, "" for its user's.
func (s *Server) handleDeviceQuality(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	q := strPtr(payload, "quality")
	if q == nil {
		jsonError(w, 400, "bad_quality", "No such quality")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("did"), 10, 64)
	ss, err := s.accounts.SetDeviceQuality(userOf(r), id, *q)
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, s.sessionView(ss, sessionOf(r), nil))
}
func (s *Server) handleKeyDelete(w http.ResponseWriter, r *http.Request) { s.revoke(w, r, true) }

// handleKeyCreate makes an API key: {"name"} gives the key, and its token, shown only this once.
func (s *Server) handleKeyCreate(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	ss, token, err := s.accounts.CreateKey(userOf(r), str(payload, "name"))
	if err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityKeyCreated, nil, ss.Name)
	writeJSON(w, 200, map[string]any{"key": s.sessionView(ss, nil, map[int64]string{ss.UserID: userOf(r).Name}), "token": token})
}
