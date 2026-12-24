package httpapi

// Who is calling. A browser logs in (POST /api/auth/login) and is then known by a session cookie, HttpOnly
// and SameSite=Strict, so another website's page can neither read it nor send it. Until the TV apps log in
// themselves, a call that carries API_KEY acts as the first administrator.
//
// Everything needs a user, except: the login and setup pages and their API, the static files, /healthz, the
// covers and the plain video's files (fetched by <img> and <video>, which send no key; a short token in their
// URLs will cover them). While there is no account at all, every page leads to /setup.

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
	"streamiso/internal/domain"
)

const sessionCookie = "streamiso_session"

type userKey struct{}

// userOf is the user a handler wrapped by need runs for.
func userOf(r *http.Request) *domain.User {
	u, _ := r.Context().Value(userKey{}).(*domain.User)
	return u
}

// whoIs is the caller: the session's user, the API key's, or nil.
func (s *Server) whoIs(r *http.Request) *domain.User {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if u := s.accounts.SessionUser(c.Value); u != nil {
			return u
		}
	}
	if s.keyOK(r) {
		return s.accounts.AppUser()
	}
	return nil
}

// need runs a handler for a user who may: 401 without one (setup_required while there is no account), 403 when
// may says no.
func (s *Server) need(may func(*domain.User) bool, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := s.whoIs(r)
		if u == nil {
			if s.accounts.SetupNeeded() {
				jsonError(w, 401, "setup_required", "StreamISO is not set up yet: open it in a browser")
			} else {
				jsonError(w, 401, "login_required", "Log in first")
			}
			return
		}
		if may != nil && !may(u) {
			jsonError(w, 403, "not_allowed", "Your account may not do this")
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
		if s.whoIs(r) == nil {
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
	kinds := make([]any, len(u.Kinds))
	for i, k := range u.Kinds {
		kinds[i] = k
	}
	return map[string]any{"id": u.ID, "name": u.Name, "admin": u.Admin, "can_edit": u.MayEdit(), "kinds": kinds,
		"lang": u.Lang, "created": u.Created}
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

func device(r *http.Request) string { return r.UserAgent() }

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
	out := map[string]any{"needed": s.accounts.SetupNeeded()}
	if out["needed"] == true {
		out["folders"] = s.mediaFolders()
	}
	writeJSON(w, 200, out)
}

// mediaFolders are the media folders the container sees, with the number of discs of each kind found in each.
func (s *Server) mediaFolders() []any {
	type folder struct {
		path   string
		counts map[string]int
	}
	var list []*folder
	byPath := map[string]*folder{}
	for _, p := range []string{s.cfg.DVDDir, s.cfg.BlurayDir, s.cfg.CDDir} {
		if p != "" && byPath[p] == nil {
			byPath[p] = &folder{path: p, counts: map[string]int{}}
			list = append(list, byPath[p])
		}
	}
	for _, d := range s.catalog.Get(false).Values() {
		var best *folder // the longest folder that holds the image
		for _, f := range list {
			if strings.HasPrefix(d.Path, strings.TrimSuffix(f.path, "/")+"/") && (best == nil || len(f.path) > len(best.path)) {
				best = f
			}
		}
		if best != nil {
			best.counts[domain.AccessKind(d)]++
		}
	}
	out := make([]any, 0, len(list))
	for _, f := range list {
		out = append(out, map[string]any{"path": f.path, "dvd": f.counts[domain.KindDVD],
			"bluray": f.counts[domain.KindBluray], "cd": f.counts[domain.KindCD]})
	}
	return out
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	u, token, err := s.accounts.Setup(str(payload, "name"), str(payload, "password"), str(payload, "lang"), device(r))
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
	u, token, err := s.accounts.Login(str(payload, "name"), str(payload, "password"), device(r), clientAddr(r))
	if err != nil {
		answerError(w, err)
		return
	}
	setSession(w, r, token)
	writeJSON(w, 200, userView(u))
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.accounts.Logout(c.Value)
	}
	clearSession(w, r)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// ---------------------------------------------------------------------------------- one's own account

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, userView(userOf(r)))
}

func (s *Server) handleMePut(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	u, err := s.accounts.UpdateProfile(userOf(r), strPtr(payload, "name"), strPtr(payload, "lang"))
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
	keep := ""
	if c, err := r.Cookie(sessionCookie); err == nil {
		keep = c.Value
	}
	if err := s.accounts.ChangePassword(userOf(r), str(payload, "current"), str(payload, "new"), keep); err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// ---------------------------------------------------------------------------------- the administrator's

func userChange(payload map[string]any) app.UserChange {
	var c app.UserChange
	c.Name = strPtr(payload, "name")
	c.Password = strPtr(payload, "password")
	if b, ok := payload["admin"].(bool); ok {
		c.Admin = &b
	}
	if b, ok := payload["can_edit"].(bool); ok {
		c.CanEdit = &b
	}
	if list, ok := payload["kinds"].([]any); ok {
		kinds := []string{}
		for _, k := range list {
			kinds = append(kinds, compat.Str(k))
		}
		c.Kinds = &kinds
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
	writeJSON(w, 200, userView(u))
}

func (s *Server) handleUserDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.accounts.Delete(userOf(r), pathID(r)); err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
