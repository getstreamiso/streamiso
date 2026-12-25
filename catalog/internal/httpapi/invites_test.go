package httpapi

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"streamiso/internal/config"
)

func TestInvites(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "account.html"), []byte("the account pages"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := authServer(t, config.Config{StaticDir: dir})
	if code, _, _ := call(h, "GET", "/invite/x", "", ""); code != 302 {
		t.Errorf("an invitation's page before the setup answered %d, want a redirect to /setup", code)
	}
	_, _, admin := call(h, "POST", "/api/setup", `{"name":"Ana","password":"secret"}`, "")

	if code, _, _ := call(h, "POST", "/api/invites", `{"name":"ana"}`, admin); code != 409 {
		t.Errorf("an invitation for a name taken answered %d, want 409", code)
	}
	code, body, _ := call(h, "POST", "/api/invites", `{"name":"Bia","can_edit":true,"kinds":["cd"]}`, admin)
	if code != 200 {
		t.Fatalf("invite Bia: %d %s", code, body)
	}
	token, _ := field(t, body, "token").(string)
	if token == "" || field(t, body, "path") != "/invite/"+token || field(t, body, "by") != "Ana" {
		t.Fatalf("the invitation: %s", body)
	}
	_, open, _ := call(h, "POST", "/api/invites", `{}`, admin)
	openToken, _ := field(t, open, "token").(string)

	if code, body, _ := call(h, "GET", "/api/invites", "", admin); code != 200 || strings.Contains(body, token) ||
		field(t, body, "invites", "1", "name") != "Bia" {
		t.Errorf("the list (newest first, with no tokens): %d %s", code, body)
	}
	r := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/invite/"+token, nil)
	req.Host = "192.168.0.10:8080"
	h.ServeHTTP(r, req)
	if r.Code != 200 || r.Header().Get("Referrer-Policy") != "no-referrer" || r.Body.String() != "the account pages" {
		t.Errorf("the invitation's page: %d %q", r.Code, r.Header().Get("Referrer-Policy"))
	}

	// the guest sees the invitation, and makes the account with its name, whatever they send
	if code, body, _ := call(h, "GET", "/api/invite/"+token, "", ""); code != 200 || field(t, body, "name") != "Bia" ||
		field(t, body, "can_edit") != true || field(t, body, "id") != nil {
		t.Errorf("the guest's view: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/invite/"+token, `{"name":"Eve","password":"x"}`, ""); code != 400 ||
		!strings.Contains(body, "bad_password") {
		t.Errorf("a short password: %d %s", code, body)
	}
	code, body, bia := call(h, "POST", "/api/invite/"+token, `{"name":"Eve","password":"pass1","lang":"pt-BR"}`, "")
	if code != 200 || bia == "" || field(t, body, "name") != "Bia" || field(t, body, "lang") != "pt-BR" ||
		field(t, body, "admin") != false || field(t, body, "kinds", "0") != "cd" {
		t.Fatalf("Bia's sign-up: %d %s", code, body)
	}
	if code, body, _ := call(h, "GET", "/api/me", "", bia); code != 200 || field(t, body, "name") != "Bia" {
		t.Errorf("Bia logged in: %d %s", code, body)
	}
	for _, path := range []string{"/api/invite/" + token, "/api/invite/forged"} {
		if code, body, _ := call(h, "GET", path, "", ""); code != 404 || !strings.Contains(body, "invalid_invite") {
			t.Errorf("GET %s, spent or made up: %d %s", path, code, body)
		}
	}
	if code, _, _ := call(h, "POST", "/api/invite/"+token, `{"password":"pass1"}`, ""); code != 404 {
		t.Errorf("a spent invitation answered %d", code)
	}
	if code, _, _ := call(h, "GET", "/api/invites", "", bia); code != 403 {
		t.Errorf("Bia listing the invitations answered %d, want 403", code)
	}

	// an invitation with no name: the guest picks one, but not one taken
	if code, body, _ := call(h, "POST", "/api/invite/"+openToken, `{"name":"bia","password":"pass2"}`, ""); code != 409 {
		t.Errorf("a guest taking Bia's name: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/invite/"+openToken, `{"name":"Caio","password":"pass2"}`, ""); code != 200 ||
		field(t, body, "name") != "Caio" || field(t, body, "kinds", "2") != "cd" {
		t.Errorf("Caio's sign-up: %d %s", code, body)
	}

	// an invitation removed no longer works
	_, body, _ = call(h, "POST", "/api/invites", `{}`, admin)
	id := field(t, body, "id").(float64)
	gone := field(t, body, "token").(string)
	if code, _, _ := call(h, "DELETE", "/api/invites/"+strconv.FormatInt(int64(id), 10), "", admin); code != 200 {
		t.Errorf("removing the invitation answered %d", code)
	}
	if code, _, _ := call(h, "GET", "/api/invite/"+gone, "", ""); code != 404 {
		t.Errorf("a removed invitation answered %d", code)
	}
	if code, _, _ := call(h, "DELETE", "/api/invites/9999", "", admin); code != 404 {
		t.Errorf("removing no invitation answered %d", code)
	}
}
