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
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"ana","name":"Ana","password":"secret-longer"}`, "")

	if code, _, _ := call(h, "POST", "/api/invites", `{"username":"ANA"}`, admin); code != 409 {
		t.Errorf("an invitation for a username taken answered %d, want 409", code)
	}
	if code, body, _ := call(h, "POST", "/api/invites", `{"username":"bia souza"}`, admin); code != 400 ||
		!strings.Contains(body, "bad_username") {
		t.Errorf("an invitation for a username with a space: %d %s", code, body)
	}
	code, body, _ := call(h, "POST", "/api/invites", `{"username":"bia","name":"Bia","can_edit":true,"kids":true,"all_libraries":false}`, admin)
	if code != 200 {
		t.Fatalf("invite Bia: %d %s", code, body)
	}
	token, _ := field(t, body, "token").(string)
	if token == "" || field(t, body, "path") != "/invite/"+token || field(t, body, "by") != "Ana" {
		t.Fatalf("the invitation: %s", body)
	}
	if strings.Contains(body, `"url"`) {
		t.Errorf("a whole link with no address to share: %s", body)
	}
	if code, body, _ := call(h, "PUT", "/api/settings", `{"public_url":" https://Movies.example.com/ "}`, admin); code != 200 {
		t.Fatalf("the address to share: %d %s", code, body)
	}
	_, open, _ := call(h, "POST", "/api/invites", `{}`, admin)
	if u, _ := field(t, open, "url").(string); u != "https://Movies.example.com"+field(t, open, "path").(string) {
		t.Errorf("the whole link: %s", open)
	}
	// its name is one the server answers by
	for host, want := range map[string]int{"movies.example.com": 200, "other.example.com": 403} {
		w, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/api/setup", nil)
		req.Host = host
		if h.ServeHTTP(w, req); w.Code != want {
			t.Errorf("a request for %s answered %d, want %d", host, w.Code, want)
		}
	}
	openToken, _ := field(t, open, "token").(string)

	if code, body, _ := call(h, "GET", "/api/invites", "", admin); code != 200 || strings.Contains(body, token) ||
		field(t, body, "invites", "1", "username") != "bia" {
		t.Errorf("the list (newest first, with no tokens): %d %s", code, body)
	}
	r := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/invite/"+token, nil)
	req.Host = "192.168.0.10:8080"
	h.ServeHTTP(r, req)
	if r.Code != 200 || r.Header().Get("Referrer-Policy") != "no-referrer" || r.Body.String() != "the account pages" {
		t.Errorf("the invitation's page: %d %q", r.Code, r.Header().Get("Referrer-Policy"))
	}

	// the guest sees the invitation, and makes the account with its username, whatever they send, and a name
	if code, body, _ := call(h, "GET", "/api/invite/"+token, "", ""); code != 200 || field(t, body, "username") != "bia" ||
		field(t, body, "kids") != true || field(t, body, "id") != nil {
		t.Errorf("the guest's view: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/invite/"+token, `{"password":"x"}`, ""); code != 400 ||
		!strings.Contains(body, "bad_password") {
		t.Errorf("a short password: %d %s", code, body)
	}
	code, body, bia := call(h, "POST", "/api/invite/"+token, `{"username":"eve","name":"Bia Souza","password":"pass1-longer","lang":"pt-BR"}`, "")
	if code != 200 || bia == "" || field(t, body, "username") != "bia" || field(t, body, "name") != "Bia Souza" ||
		field(t, body, "lang") != "pt-BR" || field(t, body, "admin") != false || field(t, body, "kids") != true ||
		field(t, body, "all_libraries") != false || field(t, body, "can_edit") != true {
		t.Fatalf("Bia's sign-up: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/auth/login", `{"username":"BIA","password":"pass1-longer"}`, ""); code != 200 ||
		field(t, body, "name") != "Bia Souza" {
		t.Errorf("Bia's login with her username: %d %s", code, body)
	}
	for _, path := range []string{"/api/invite/" + token, "/api/invite/forged"} {
		if code, body, _ := call(h, "GET", path, "", ""); code != 404 || !strings.Contains(body, "invalid_invite") {
			t.Errorf("GET %s, spent or made up: %d %s", path, code, body)
		}
	}
	if code, _, _ := call(h, "POST", "/api/invite/"+token, `{"password":"pass1-longer"}`, ""); code != 404 {
		t.Errorf("a spent invitation answered %d", code)
	}
	if code, _, _ := call(h, "GET", "/api/invites", "", bia); code != 403 {
		t.Errorf("Bia listing the invitations answered %d, want 403", code)
	}

	// an invitation with no username: the guest picks one, but not one taken; with no name, the username shows
	if code, body, _ := call(h, "POST", "/api/invite/"+openToken, `{"username":"Bia","password":"pass2-longer"}`, ""); code != 409 {
		t.Errorf("a guest taking Bia's username: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/invite/"+openToken, `{"username":"Caio","password":"pass2-longer"}`, ""); code != 200 ||
		field(t, body, "username") != "caio" || field(t, body, "name") != "caio" || field(t, body, "all_libraries") != true {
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

// An account's username is a code apart from the name shown; its access is every library or some, by id.
func TestUsernamesAndLibraries(t *testing.T) {
	srv := newAuthServer(t, config.Config{})
	h := srv.Handler()
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"ana","name":"Ana Lima","password":"secret-longer"}`, "")
	call(h, "PUT", "/api/settings", `{"libraries":[{"name":"Filmes","kind":"video","folders":["/media/f"]},{"name":"Infantil","kind":"video","folders":["/media/i"]}]}`, admin)
	_, body, _ := call(h, "GET", "/api/settings", "", admin)
	filmes, _ := field(t, body, "settings", "libraries", "0", "id").(string)
	infantil, _ := field(t, body, "settings", "libraries", "1", "id").(string)
	if len(filmes) != 8 || len(infantil) != 8 || filmes == infantil {
		t.Fatalf("the libraries' ids: %q %q", filmes, infantil)
	}
	// renaming a library keeps its id
	call(h, "PUT", "/api/settings", `{"libraries":[{"id":"`+filmes+`","name":"Cinema","kind":"video","folders":["/media/f"]},{"id":"`+infantil+`","name":"Infantil","kind":"video","folders":["/media/i"]}]}`, admin)
	if _, body, _ := call(h, "GET", "/api/settings", "", admin); field(t, body, "settings", "libraries", "0", "id") != filmes {
		t.Errorf("a library renamed got a new id: %s", body)
	}

	for _, bad := range []string{"bia souza", "bia!", "bé"} {
		if code, body, _ := call(h, "POST", "/api/users", `{"username":"`+bad+`","password":"pass1-longer"}`, admin); code != 400 ||
			!strings.Contains(body, "bad_username") {
			t.Errorf("username %q: %d %s", bad, code, body)
		}
	}
	code, body, _ := call(h, "POST", "/api/users", `{"username":"Bia","name":"Bia","password":"pass1-longer","all_libraries":false,"libraries":["`+infantil+`","nothere1"],"kids":true}`, admin)
	if code != 200 || field(t, body, "username") != "bia" || field(t, body, "all_libraries") != false ||
		field(t, body, "libraries", "0") != infantil || field(t, body, "libraries", "1") != nil || field(t, body, "kids") != true {
		t.Fatalf("create Bia: %d %s", code, body)
	}
	if code, _, _ := call(h, "POST", "/api/users", `{"username":"BIA","password":"pass1-longer"}`, admin); code != 409 {
		t.Errorf("a second bia answered %d", code)
	}
	if code, _, _ := call(h, "POST", "/api/auth/login", `{"username":"Bia Lima","password":"pass1-longer"}`, ""); code != 401 {
		t.Errorf("a login by a name shown answered %d", code)
	}
	_, _, bia := call(h, "POST", "/api/auth/login", `{"username":"bia","password":"pass1-longer"}`, "")
	if code, body, _ := call(h, "PUT", "/api/me", `{"name":"Bia Lima"}`, bia); code != 200 || field(t, body, "name") != "Bia Lima" ||
		field(t, body, "username") != "bia" {
		t.Errorf("Bia's name shown: %d %s", code, body)
	}
	// an administrator is never a Kids account
	id := strconv.FormatInt(int64(field(t, body, "id").(float64)), 10)
	if code, body, _ := call(h, "PUT", "/api/users/"+id, `{"admin":true}`, admin); code != 200 || field(t, body, "kids") != false {
		t.Errorf("Bia made an administrator: %d %s", code, body)
	}
}
