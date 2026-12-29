package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"streamiso/internal/config"
)

// fakeJellyfin answers as a Jellyfin server does, for the users it is given ({name: {password, id, admin}}).
type fakeJellyfin struct {
	mu      sync.Mutex
	users   map[string]fakeJellyfinUser
	logins  int // sessions opened
	logouts int // and closed again
}

type fakeJellyfinUser struct {
	password, id string
	admin        bool
}

func (f *fakeJellyfin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.HasPrefix(r.Header.Get("Authorization"), `MediaBrowser Client="StreamISO"`) {
		http.Error(w, "no client", 400)
		return
	}
	switch r.URL.Path {
	case "/System/Info/Public":
		json.NewEncoder(w).Encode(map[string]any{"ServerName": "Home", "Version": "10.10.7", "Id": "abc"})
	case "/Users/AuthenticateByName":
		var body struct{ Username, Pw string }
		json.NewDecoder(r.Body).Decode(&body)
		for name, u := range f.users {
			if strings.EqualFold(name, body.Username) && u.password == body.Pw {
				f.logins++
				json.NewEncoder(w).Encode(map[string]any{"AccessToken": "tok", "User": map[string]any{
					"Id": u.id, "Name": name, "Policy": map[string]any{"IsAdministrator": u.admin}}})
				return
			}
		}
		http.Error(w, "Error processing request.", 401)
	case "/Sessions/Logout":
		if strings.Contains(r.Header.Get("Authorization"), `Token="tok"`) {
			f.logouts++
		}
		w.WriteHeader(204)
	default:
		http.NotFound(w, r)
	}
}

func TestJellyfinLogin(t *testing.T) {
	jf := &fakeJellyfin{users: map[string]fakeJellyfinUser{
		"Carla": {"jf-pass", "id-carla", true},
		"Davi":  {"jf-davi", "id-davi", false},
		"Ana":   {"other", "id-ana", false}, // the same name as StreamISO's administrator
	}}
	srv := httptest.NewServer(jf)
	defer srv.Close()
	h := authServer(t, config.Config{})
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")

	// off by default
	if code, _, _ := call(h, "POST", "/api/auth/login", `{"username":"Carla","name":"Carla","password":"jf-pass"}`, ""); code != 401 {
		t.Errorf("a Jellyfin login before it is allowed answered %d", code)
	}

	// the settings: the address is checked, and needed
	if code, body, _ := call(h, "PUT", "/api/settings", `{"jellyfin_login":true}`, admin); code != 400 || !strings.Contains(body, "jellyfin_login") {
		t.Errorf("Jellyfin login without an address: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/settings/jellyfin/test", `{"url":"`+srv.URL+`/"}`, admin); code != 200 || !strings.Contains(body, `"name":"Home"`) {
		t.Errorf("testing the address: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/settings/jellyfin/test", `{"url":"http://127.0.0.1:1"}`, admin); code != 502 || !strings.Contains(body, "jellyfin_unreachable") {
		t.Errorf("testing an address with nothing there: %d %s", code, body)
	}
	if code, body, _ := call(h, "PUT", "/api/settings", `{"jellyfin_url":"`+srv.URL+`","jellyfin_login":true,"jellyfin_admins":true}`, admin); code != 200 {
		t.Fatalf("turning Jellyfin login on: %d %s", code, body)
	}
	if body := mustGet(t, h, "/api/info", ""); field(t, body, "jellyfin_login") != true {
		t.Errorf("/api/info does not say Jellyfin's users may log in: %s", body)
	}

	// Carla, a Jellyfin administrator, logs in: an account is made for her, an administrator here too
	code, body, carla := call(h, "POST", "/api/auth/login", `{"username":"carla","name":"carla","password":"jf-pass"}`, "")
	if code != 200 || field(t, body, "name") != "Carla" || field(t, body, "jellyfin") != true || field(t, body, "admin") != true {
		t.Fatalf("Carla's first Jellyfin login: %d %s", code, body)
	}
	if jf.logins != 1 || jf.logouts != 1 {
		t.Errorf("Jellyfin sessions opened %d, closed %d: each must be closed", jf.logins, jf.logouts)
	}
	if code, _, _ := call(h, "POST", "/api/auth/login", `{"username":"Carla","name":"Carla","password":"wrong"}`, ""); code != 401 {
		t.Errorf("Carla with a wrong password answered %d", code)
	}
	// her password is Jellyfin's
	if code, body, _ := call(h, "POST", "/api/me/password", `{"current":"jf-pass","new":"newpass-longer"}`, carla); code != 409 || !strings.Contains(body, "jellyfin_account") {
		t.Errorf("Carla changing her password here: %d %s", code, body)
	}

	// the same account next time, also as an app; and no longer an administrator once Jellyfin says so
	jf.users["Carla"] = fakeJellyfinUser{"jf-pass", "id-carla", false}
	code, body, _ = callApp(h, "POST", "/api/auth/token", `{"username":"Carla","name":"Carla","password":"jf-pass","device":"TV"}`, "null", "", "")
	if code != 200 || field(t, body, "user", "admin") != false {
		t.Errorf("Carla's app login after Jellyfin took her rights: %d %s", code, body)
	}
	list := mustGet(t, h, "/api/users", admin)
	if strings.Count(list, `"name":"Carla"`) != 1 {
		t.Errorf("Carla has more than one account: %s", list)
	}

	// Davi, not an administrator in Jellyfin, is not one here
	if code, body, _ := call(h, "POST", "/api/auth/login", `{"username":"Davi","name":"Davi","password":"jf-davi"}`, ""); code != 200 || field(t, body, "admin") != false {
		t.Errorf("Davi's first login: %d %s", code, body)
	}

	// StreamISO's own account keeps its name: Jellyfin's Ana cannot log in as it
	if code, _, _ := call(h, "POST", "/api/auth/login", `{"username":"Ana","name":"Ana","password":"other"}`, ""); code != 401 {
		t.Errorf("Jellyfin's Ana logged in as StreamISO's Ana: %d", code)
	}
	if code, _, _ := call(h, "POST", "/api/auth/login", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, ""); code != 200 {
		t.Errorf("StreamISO's Ana with her own password answered %d", code)
	}

	// an administrator cannot give a Jellyfin account a password here
	carlaID := ""
	var users struct {
		Users []struct {
			ID   int64
			Name string
		}
	}
	json.Unmarshal([]byte(list), &users)
	for _, u := range users.Users {
		if u.Name == "Carla" {
			carlaID = strconv.FormatInt(u.ID, 10)
		}
	}
	if code, body, _ := call(h, "PUT", "/api/users/"+carlaID, `{"password":"newpass-longer"}`, admin); code != 409 || !strings.Contains(body, "jellyfin_account") {
		t.Errorf("giving Carla a password: %d %s", code, body)
	}

	// once turned off, Jellyfin's users cannot log in
	call(h, "PUT", "/api/settings", `{"jellyfin_login":false}`, admin)
	if code, _, _ := call(h, "POST", "/api/auth/login", `{"username":"Carla","name":"Carla","password":"jf-pass"}`, ""); code != 401 {
		t.Errorf("Carla's login with Jellyfin login off answered %d", code)
	}

	// a server that does not answer
	call(h, "PUT", "/api/settings", `{"jellyfin_url":"http://127.0.0.1:1","jellyfin_login":true}`, admin)
	if code, body, _ := call(h, "POST", "/api/auth/login", `{"username":"Davi","name":"Davi","password":"jf-davi"}`, ""); code != 502 || !strings.Contains(body, "jellyfin_unreachable") {
		t.Errorf("Jellyfin away: %d %s", code, body)
	}
}
