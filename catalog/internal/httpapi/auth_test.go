package httpapi

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/app"
	"streamiso/internal/config"
	"streamiso/internal/domain"
)

func authServer(t *testing.T, cfg config.Config) http.Handler {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlitestore.Open(filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	settings, err := app.NewSettings(db, &playerFile{}, domain.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	return (&Server{cfg: cfg, accounts: app.NewAccounts(db), settings: settings}).Handler()
}

// call sends a request as a page of the server would (same origin), with the cookie if given; it gives the
// status, the body and the session cookie set, if any.
func call(h http.Handler, method, path, body, cookie string) (int, string, string) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "192.168.0.10:8080"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://192.168.0.10:8080")
	}
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	set := ""
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie {
			set = c.Value
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				panic("the session cookie must be HttpOnly and SameSite=Strict")
			}
		}
	}
	return w.Code, w.Body.String(), set
}

func TestSetupThenLogin(t *testing.T) {
	h := authServer(t, config.Config{APIKey: "k"})

	if code, body, _ := call(h, "GET", "/api/me", "", ""); code != 401 || !strings.Contains(body, "setup_required") {
		t.Fatalf("before setup /api/me: %d %s", code, body)
	}
	if code, _, _ := call(h, "GET", "/", "", ""); code != 302 {
		t.Errorf("before setup / answered %d, want a redirect to /setup", code)
	}

	code, body, admin := call(h, "POST", "/api/setup", `{"name":"Ana","password":"secret","lang":"pt-BR"}`, "")
	if code != 200 || admin == "" || !strings.Contains(body, `"admin":true`) || !strings.Contains(body, `"lang":"pt-BR"`) {
		t.Fatalf("setup: %d %s", code, body)
	}
	if code, _, _ := call(h, "POST", "/api/setup", `{"name":"Eve","password":"secret"}`, ""); code != 409 {
		t.Errorf("a second setup answered %d, want 409", code)
	}

	if code, body, _ := call(h, "GET", "/api/me", "", admin); code != 200 || !strings.Contains(body, `"name":"Ana"`) {
		t.Errorf("/api/me with the setup's session: %d %s", code, body)
	}
	if code, body, _ := call(h, "GET", "/api/me", "", ""); code != 401 || !strings.Contains(body, "login_required") {
		t.Errorf("/api/me without a session: %d %s", code, body)
	}
	if code, _, _ := call(h, "GET", "/api/me", "", "forged"); code != 401 {
		t.Errorf("/api/me with a made-up session answered %d", code)
	}

	// an ordinary user may not manage the accounts
	if code, body, _ := call(h, "POST", "/api/users", `{"name":"Bia","password":"pass1"}`, admin); code != 200 {
		t.Fatalf("create Bia: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/auth/login", `{"name":"bia","password":"wrong"}`, ""); code != 401 || !strings.Contains(body, "wrong_login") {
		t.Errorf("a wrong password: %d %s", code, body)
	}
	code, _, bia := call(h, "POST", "/api/auth/login", `{"name":"bia","password":"pass1"}`, "")
	if code != 200 || bia == "" {
		t.Fatalf("Bia's login answered %d", code)
	}
	if code, _, _ := call(h, "GET", "/api/users", "", bia); code != 403 {
		t.Errorf("Bia listing the users answered %d, want 403", code)
	}

	// logging out ends the session
	call(h, "POST", "/api/auth/logout", "{}", bia)
	if code, _, _ := call(h, "GET", "/api/me", "", bia); code != 401 {
		t.Errorf("after logging out, the session still answered %d", code)
	}

	// the API key acts as the first administrator (the TV apps)
	r := httptest.NewRequest("GET", "/api/me", nil)
	r.Host = "192.168.0.10:8080"
	r.Header.Set(keyHeader, "k")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Ana"`) {
		t.Errorf("/api/me with the API key: %d %s", w.Code, w.Body.String())
	}
}

func TestLoginThrottle(t *testing.T) {
	h := authServer(t, config.Config{})
	call(h, "POST", "/api/setup", `{"name":"Ana","password":"secret"}`, "")
	for i := 0; i < maxFailuresForTest; i++ {
		call(h, "POST", "/api/auth/login", `{"name":"Ana","password":"nope"}`, "")
	}
	if code, body, _ := call(h, "POST", "/api/auth/login", `{"name":"Ana","password":"secret"}`, ""); code != 429 {
		t.Errorf("after %d wrong passwords, the right one answered %d %s, want 429", maxFailuresForTest, code, body)
	}
}

const maxFailuresForTest = 5 // app.maxFailures
