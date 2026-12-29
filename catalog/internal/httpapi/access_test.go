package httpapi

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/config"
	"streamiso/internal/domain"
)

// An administrator who no longer is one, or whose password another one changed, leaves no key or invitation behind.
func TestLostRightsEndKeysAndInvites(t *testing.T) {
	for _, change := range []string{`{"admin":false}`, `{"password":"a-new-one"}`} {
		h := authServer(t, config.Config{})
		_, _, ana := call(h, "POST", "/api/setup", `{"username":"Ana","password":"secret-longer"}`, "")
		call(h, "POST", "/api/users", `{"username":"bia","password":"pass1-longer","admin":true}`, ana)
		_, _, bia := call(h, "POST", "/api/auth/login", `{"username":"bia","password":"pass1-longer"}`, "")
		_, body, _ := call(h, "POST", "/api/keys", `{"name":"script"}`, bia)
		key, _ := field(t, body, "token").(string)
		if code, body, _ := call(h, "POST", "/api/invites", `{}`, bia); code != 200 {
			t.Fatalf("inviting: %d %s", code, body)
		}
		if code, body, _ := call(h, "PUT", "/api/users/2", change, ana); code != 200 {
			t.Fatalf("%s: %d %s", change, code, body)
		}
		if code, _, _ := callApp(h, "GET", "/api/me", "", "", key, ""); code != 401 {
			t.Errorf("%s: the key answered %d", change, code)
		}
		if body := mustGet(t, h, "/api/invites", ana); strings.Contains(body, `"id"`) {
			t.Errorf("%s: the invitation is still there: %s", change, body)
		}
	}
}

func TestPagesAreNotFramed(t *testing.T) {
	h := authServer(t, config.Config{})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://192.168.0.10/login", nil))
	if p := w.Header().Get("Content-Security-Policy"); !strings.Contains(p, "frame-ancestors 'self'") || w.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Errorf("the headers of a page: %v", w.Header())
	}
}

func TestStreamPassword(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: config.Config{PlayerInfoDir: dir}}
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(dir, "secrets.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"viewer":"0123456789abcdef","admin":"fedcba9876543210"}`)
	if p := s.streamPassword("1"); p != "0123456789abcdef" {
		t.Errorf("an older player gets %q", p)
	}
	write(`{"viewer":"0123456789abcdef","admin":"fedcba9876543210","viewer_tokens":true}`)
	p := strings.Split(s.streamPassword("2"), ".")
	if len(p) != 4 || p[0] != "v1" || p[1] != "2" {
		t.Fatalf("the token: %v", p)
	}
	lapses, _ := strconv.ParseInt(p[2], 10, 64)
	if left := time.Until(time.Unix(lapses, 0)); left < 11*time.Hour || left > 13*time.Hour {
		t.Errorf("it lapses in %v", left)
	}
	if strings.Join(p, ".") != domain.StreamToken("fedcba9876543210", "2", lapses) {
		t.Errorf("signed with something else: %v", p)
	}
}

// The logins of a backup end when it is restored.
func TestForgetLogins(t *testing.T) {
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	u := &domain.User{Name: "Ana", Username: "ana", Admin: true}
	if err := db.CreateUser(u, "x"); err != nil {
		t.Fatal(err)
	}
	old, _ := db.Secret("media", func() []byte { return []byte("old") })
	if err := db.CreateSession("h", &domain.Session{UserID: u.ID, Kind: domain.SessionKey}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateInvite("i", &domain.Invite{By: u.ID, Expires: time.Now().Unix() + 1000}); err != nil {
		t.Fatal(err)
	}
	if err := db.ForgetLogins(); err != nil {
		t.Fatal(err)
	}
	if ss, _, _ := db.SessionByToken("h"); ss != nil {
		t.Error("the key still works")
	}
	if inv, _ := db.InviteByToken("i", time.Now().Unix()); inv != nil {
		t.Error("the invitation still works")
	}
	if now, _ := db.Secret("media", func() []byte { return []byte("new") }); string(old) == string(now) {
		t.Error("the media tokens still work")
	}
	if n, _ := db.CountUsers(); n != 1 {
		t.Errorf("%d accounts", n)
	}
}
