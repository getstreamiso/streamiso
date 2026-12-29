package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"streamiso/internal/adapters/jellyfin"
	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/app"
	"streamiso/internal/config"
	"streamiso/internal/domain"
)

func authServer(t *testing.T, cfg config.Config) http.Handler {
	t.Helper()
	return newAuthServer(t, cfg).Handler()
}

func newAuthServer(t *testing.T, cfg config.Config) *Server {
	t.Helper()
	s, _ := newAuthServerDB(t, cfg)
	return s
}

// newAuthServerDB is newAuthServer, with the store its accounts are in.
func newAuthServerDB(t *testing.T, cfg config.Config) (*Server, *sqlitestore.Store) {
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
	accounts := app.NewAccounts(db)
	accounts.UseJellyfin(jellyfin.New(), settings.Get)
	return &Server{cfg: cfg, accounts: accounts, settings: settings}, db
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
	h := authServer(t, config.Config{})

	if code, body, _ := call(h, "GET", "/api/me", "", ""); code != 401 || !strings.Contains(body, "setup_required") {
		t.Fatalf("before setup /api/me: %d %s", code, body)
	}
	if code, _, _ := call(h, "GET", "/", "", ""); code != 302 {
		t.Errorf("before setup / answered %d, want a redirect to /setup", code)
	}

	code, body, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer","lang":"pt-BR"}`, "")
	if code != 200 || admin == "" || !strings.Contains(body, `"admin":true`) || !strings.Contains(body, `"lang":"pt-BR"`) {
		t.Fatalf("setup: %d %s", code, body)
	}
	if code, _, _ := call(h, "POST", "/api/setup", `{"username":"Eve","name":"Eve","password":"secret-longer"}`, ""); code != 409 {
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
	if code, body, _ := call(h, "POST", "/api/users", `{"username":"Bia","name":"Bia","password":"pass1-longer"}`, admin); code != 200 {
		t.Fatalf("create Bia: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/auth/login", `{"username":"bia","name":"bia","password":"wrong"}`, ""); code != 401 || !strings.Contains(body, "wrong_login") {
		t.Errorf("a wrong password: %d %s", code, body)
	}
	code, _, bia := call(h, "POST", "/api/auth/login", `{"username":"bia","name":"bia","password":"pass1-longer"}`, "")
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
}

func TestLoginThrottle(t *testing.T) {
	h := authServer(t, config.Config{})
	call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")
	for i := 0; i < maxFailuresForTest; i++ {
		call(h, "POST", "/api/auth/login", `{"username":"Ana","name":"Ana","password":"nope"}`, "")
	}
	if code, body, _ := call(h, "POST", "/api/auth/login", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, ""); code != 429 {
		t.Errorf("after %d wrong passwords, the right one answered %d %s, want 429", maxFailuresForTest, code, body)
	}
}

const maxFailuresForTest = 5 // app.maxFailures

// callApp sends a request as an app would: from the origin given ("null" for a TV app), with its bearer token,
// and the cookie if given. It gives the status, the body and the CORS origin allowed.
func callApp(h http.Handler, method, path, body, origin, token, cookie string) (int, string, string) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "192.168.0.10:8080"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, w.Body.String(), w.Header().Get("Access-Control-Allow-Origin")
}

func field(t *testing.T, body string, path ...string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("not JSON: %s", body)
	}
	for _, p := range path {
		switch x := v.(type) {
		case map[string]any:
			v = x[p]
		case []any:
			i, _ := strconv.Atoi(p)
			if i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

func TestAppTokensAndDevices(t *testing.T) {
	h := authServer(t, config.Config{})
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")
	call(h, "POST", "/api/users", `{"username":"Bia","name":"Bia","password":"pass1-longer"}`, admin)

	if code, body, cors := callApp(h, "GET", "/api/info", "", "null", "", ""); code != 200 || cors != "null" || field(t, body, "product") != "StreamISO" {
		t.Errorf("/api/info from a TV app: %d %s (CORS %q)", code, body, cors)
	} else if id, _ := field(t, body, "id").(string); len(id) != 32 || field(t, body, "name") != "StreamISO" {
		t.Errorf("/api/info has no server id or name: %s", body)
	} else if again := mustGet(t, h, "/api/info", ""); field(t, again, "id") != id {
		t.Errorf("the server id changed: %s", again)
	}

	// a TV app logs in, from the origin "null", and keeps its token
	code, body, cors := callApp(h, "POST", "/api/auth/token", `{"username":"bia","name":"bia","password":"pass1-longer","device":"Living room TV"}`, "null", "", "")
	tv, _ := field(t, body, "token").(string)
	if code != 200 || tv == "" || cors != "null" || field(t, body, "media_token") == "" || field(t, body, "user", "name") != "Bia" {
		t.Fatalf("token login: %d %s (CORS %q)", code, body, cors)
	}
	if code, body, _ := callApp(h, "POST", "/api/auth/token", `{"username":"bia","name":"bia","password":"nope"}`, "null", "", ""); code != 401 {
		t.Errorf("token login with a wrong password: %d %s", code, body)
	}
	if code, body, _ := callApp(h, "GET", "/api/me", "", "null", tv, ""); code != 200 || field(t, body, "name") != "Bia" {
		t.Errorf("/api/me with the app's token: %d %s", code, body)
	}
	if code, body, _ := callApp(h, "GET", "/api/me", "", "null", "", ""); code != 403 || !strings.Contains(body, "foreign_origin") {
		t.Errorf("/api/me from a TV app without a token: %d %s", code, body)
	}
	if code, _, _ := callApp(h, "GET", "/api/me", "", "null", "made-up", ""); code != 401 {
		t.Errorf("/api/me with a made-up token answered %d", code)
	}
	if code, _, _ := callApp(h, "GET", "/api/me", "", "", admin, ""); code != 401 {
		t.Errorf("a browser's session sent as a bearer token answered %d, want 401", code)
	}

	// another port of the same host (the player's page) cannot act with the browser's cookie
	if code, _, _ := callApp(h, "POST", "/api/auth/logout", "{}", "http://192.168.0.10:8081", "", admin); code != 403 {
		t.Errorf("the admin's cookie from another port answered %d, want 403", code)
	}
	if code, _, _ := callApp(h, "GET", "/api/users", "", "http://192.168.0.10:8081", "junk", admin); code != 401 {
		t.Errorf("the admin's cookie from another port, with a junk token, answered %d, want 401", code)
	}

	// Bia's devices: the TV and a browser; the admin sees them too, with her name
	_, _, biaWeb := call(h, "POST", "/api/auth/login", `{"username":"Bia","name":"Bia","password":"pass1-longer"}`, "")
	code, body, _ = callApp(h, "GET", "/api/me/devices", "", "null", tv, "")
	if code != 200 || len(field(t, body, "devices").([]any)) != 2 {
		t.Fatalf("Bia's devices: %d %s", code, body)
	}
	var tvID float64
	for _, d := range field(t, body, "devices").([]any) {
		if d := d.(map[string]any); d["name"] == "Living room TV" {
			tvID = d["id"].(float64)
			if d["kind"] != "app" || d["current"] != true {
				t.Errorf("the TV's entry: %v", d)
			}
		}
	}
	if tvID == 0 {
		t.Fatalf("no Living room TV in %s", body)
	}
	code, body, _ = call(h, "GET", "/api/devices", "", admin)
	if code != 200 || !strings.Contains(body, `"name":"Bia"`) || !strings.Contains(body, "Living room TV") {
		t.Errorf("the admin's list of devices: %d %s", code, body)
	}
	if code, _, _ := call(h, "GET", "/api/devices", "", biaWeb); code != 403 {
		t.Errorf("Bia listing everyone's devices answered %d", code)
	}
	adminDevices := field(t, mustGet(t, h, "/api/me/devices", admin), "devices", "0", "id").(float64)
	if code, _, _ := callApp(h, "DELETE", "/api/me/devices/"+strconv.Itoa(int(adminDevices)), "", "null", tv, ""); code != 404 {
		t.Errorf("Bia ending the admin's session answered %d, want 404", code)
	}
	if code, body, _ := call(h, "DELETE", "/api/devices/"+strconv.Itoa(int(tvID)), "", admin); code != 200 {
		t.Fatalf("the admin ending Bia's TV: %d %s", code, body)
	}
	if code, _, _ := callApp(h, "GET", "/api/me", "", "null", tv, ""); code != 401 {
		t.Errorf("the TV's token after it was ended answered %d", code)
	}

	// an app logs out with its token
	_, body, _ = callApp(h, "POST", "/api/auth/token", `{"username":"bia","name":"bia","password":"pass1-longer"}`, "null", "", "")
	phone := field(t, body, "token").(string)
	callApp(h, "POST", "/api/auth/logout", "", "null", phone, "")
	if code, _, _ := callApp(h, "GET", "/api/me", "", "null", phone, ""); code != 401 {
		t.Errorf("after logging out, the app's token answered %d", code)
	}
}

func TestQuickConnect(t *testing.T) {
	h := authServer(t, config.Config{})
	if code, body, _ := callApp(h, "POST", "/api/quickconnect", `{"device":"TV"}`, "null", "", ""); code != 409 || !strings.Contains(body, "setup_required") {
		t.Errorf("Quick Connect before the setup: %d %s", code, body)
	}
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")
	call(h, "POST", "/api/users", `{"username":"Bia","name":"Bia","password":"pass1-longer"}`, admin)
	_, _, bia := call(h, "POST", "/api/auth/login", `{"username":"Bia","name":"Bia","password":"pass1-longer"}`, "")

	// the TV asks for a code, from the origin "null", without a token
	code, body, cors := callApp(h, "POST", "/api/quickconnect", `{"device":"Bedroom TV"}`, "null", "", "")
	qc, _ := field(t, body, "code").(string)
	secret, _ := field(t, body, "secret").(string)
	if code != 200 || len(qc) != 6 || secret == "" || cors != "null" || field(t, body, "expires").(float64) == 0 {
		t.Fatalf("asking for a code: %d %s (CORS %q)", code, body, cors)
	}
	poll := "/api/quickconnect/" + secret
	if code, body, _ := callApp(h, "GET", poll, "", "null", "", ""); code != 200 || field(t, body, "authorized") != false {
		t.Errorf("polling before the code is used: %d %s", code, body)
	}
	if code, body, _ := callApp(h, "GET", "/api/quickconnect/made-up", "", "null", "", ""); code != 404 || !strings.Contains(body, "no_such_request") {
		t.Errorf("polling with a made-up secret: %d %s", code, body)
	}

	// typing it needs a login; a wrong code is refused
	if code, _, _ := call(h, "POST", "/api/quickconnect/authorize", `{"code":"`+qc+`"}`, ""); code != 401 {
		t.Errorf("authorizing without a login answered %d", code)
	}
	wrong := "000000"
	if qc == wrong {
		wrong = "000001"
	}
	if code, body, _ := call(h, "POST", "/api/quickconnect/authorize", `{"code":"`+wrong+`"}`, bia); code != 404 || !strings.Contains(body, "bad_code") {
		t.Errorf("a wrong code: %d %s", code, body)
	}

	// Bia types it (with a space in the middle); the TV is then logged in as her, once
	code, body, _ = call(h, "POST", "/api/quickconnect/authorize", `{"code":"`+qc[:3]+" "+qc[3:]+`"}`, bia)
	if code != 200 || field(t, body, "device") != "Bedroom TV" {
		t.Fatalf("authorizing: %d %s", code, body)
	}
	if code, _, _ := call(h, "POST", "/api/quickconnect/authorize", `{"code":"`+qc+`"}`, admin); code != 404 {
		t.Errorf("a code used twice answered %d", code)
	}
	if body := mustGet(t, h, "/api/me/devices", bia); !strings.Contains(body, "Bedroom TV") {
		t.Errorf("the TV is not among Bia's devices once she typed the code: %s", body)
	}
	code, body, _ = callApp(h, "GET", poll, "", "null", "", "")
	tv, _ := field(t, body, "token").(string)
	if code != 200 || field(t, body, "authorized") != true || tv == "" || field(t, body, "user", "name") != "Bia" ||
		field(t, body, "media_token") == "" {
		t.Fatalf("polling after the code was used: %d %s", code, body)
	}
	if code, body, _ := callApp(h, "GET", "/api/me", "", "null", tv, ""); code != 200 || field(t, body, "name") != "Bia" {
		t.Errorf("/api/me with the Quick Connect token: %d %s", code, body)
	}
	if code, _, _ := callApp(h, "GET", poll, "", "null", "", ""); code != 404 {
		t.Errorf("polling once more answered %d: the token must be given once", code)
	}
	if body := mustGet(t, h, "/api/me/devices", bia); !strings.Contains(body, "Bedroom TV") || !strings.Contains(body, `"kind":"app"`) {
		t.Errorf("Bia's devices after Quick Connect: %s", body)
	}

	// codes cannot be tried one by one: after a few wrong ones, even the right one waits
	_, body, _ = callApp(h, "POST", "/api/quickconnect", `{"device":"Kitchen TV"}`, "null", "", "")
	qc = field(t, body, "code").(string)
	wrong = "999999"
	if qc == wrong {
		wrong = "999998"
	}
	for range 5 {
		call(h, "POST", "/api/quickconnect/authorize", `{"code":"`+wrong+`"}`, bia)
	}
	if code, body, _ := call(h, "POST", "/api/quickconnect/authorize", `{"code":"`+qc+`"}`, bia); code != 429 {
		t.Errorf("after 5 wrong codes: %d %s", code, body)
	}
	if code, _, _ := call(h, "POST", "/api/quickconnect/authorize", `{"code":"`+qc+`"}`, admin); code != 200 {
		t.Errorf("another user typing the code answered %d", code)
	}
}

func mustGet(t *testing.T, h http.Handler, path, cookie string) string {
	t.Helper()
	code, body, _ := call(h, "GET", path, "", cookie)
	if code != 200 {
		t.Fatalf("GET %s: %d %s", path, code, body)
	}
	return body
}

func TestAPIKeys(t *testing.T) {
	h := authServer(t, config.Config{})
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")
	call(h, "POST", "/api/users", `{"username":"Bia","name":"Bia","password":"pass1-longer"}`, admin)
	_, _, bia := call(h, "POST", "/api/auth/login", `{"username":"Bia","name":"Bia","password":"pass1-longer"}`, "")

	if code, _, _ := call(h, "POST", "/api/keys", `{"name":"backup"}`, bia); code != 403 {
		t.Errorf("Bia making a key answered %d", code)
	}
	if code, body, _ := call(h, "POST", "/api/keys", `{"name":"  "}`, admin); code != 400 || !strings.Contains(body, "bad_key_name") {
		t.Errorf("a key without a name: %d %s", code, body)
	}
	code, body, _ := call(h, "POST", "/api/keys", `{"name":"Home Assistant"}`, admin)
	key, _ := field(t, body, "token").(string)
	if code != 200 || key == "" || field(t, body, "key", "kind") != "key" {
		t.Fatalf("making a key: %d %s", code, body)
	}
	id := strconv.Itoa(int(field(t, body, "key", "id").(float64)))
	if code, body, _ := callApp(h, "GET", "/api/me", "", "", key, ""); code != 200 || field(t, body, "name") != "Ana" {
		t.Errorf("/api/me with the key: %d %s", code, body)
	}
	if body := mustGet(t, h, "/api/keys", admin); !strings.Contains(body, "Home Assistant") {
		t.Errorf("the keys: %s", body)
	}
	if body := mustGet(t, h, "/api/me/devices", admin); strings.Contains(body, "Home Assistant") {
		t.Errorf("a key among the devices: %s", body)
	}
	// a new password ends the other logins, not the keys
	if code, body, _ := call(h, "POST", "/api/me/password", `{"current":"secret-longer","new":"secret2-longer"}`, admin); code != 200 {
		t.Fatalf("new password: %d %s", code, body)
	}
	if code, _, _ := callApp(h, "GET", "/api/me", "", "", key, ""); code != 200 {
		t.Errorf("the key after a new password answered %d", code)
	}
	if code, _, _ := call(h, "DELETE", "/api/devices/"+id, "", admin); code != 404 {
		t.Errorf("deleting a key as a device answered %d, want 404", code)
	}
	if code, _, _ := call(h, "DELETE", "/api/keys/"+id, "", admin); code != 200 {
		t.Errorf("deleting the key answered %d", code)
	}
	if code, _, _ := callApp(h, "GET", "/api/me", "", "", key, ""); code != 401 {
		t.Errorf("the deleted key answered %d", code)
	}
}

func TestMediaToken(t *testing.T) {
	s := newAuthServer(t, config.Config{})
	h := s.Handler()
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")
	media := field(t, mustGet(t, h, "/api/me", admin), "media_token").(string)
	// the covers' addresses carry it: they stay the same all through an hour
	if until, _ := strconv.ParseInt(strings.Split(media, ".")[1], 10, 64); until%3600 != 0 || until < time.Now().Unix()+24*3600 {
		t.Errorf("the media token ends at %d", until)
	}
	ok := s.needMedia(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, userOf(r).Name) })
	get := func(target, cookie string) (int, string) {
		r := httptest.NewRequest("GET", target, nil)
		r.Host = "192.168.0.10:8080"
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		}
		w := httptest.NewRecorder()
		ok(w, r)
		return w.Code, w.Body.String()
	}
	if code, body := get("/api/cover/x?t="+url.QueryEscape(media), ""); code != 200 || body != "Ana" {
		t.Errorf("with the media token: %d %s", code, body)
	}
	if code, _ := get("/api/cover/x", ""); code != 401 {
		t.Errorf("without a token: %d", code)
	}
	if code, _ := get("/api/cover/x?t="+url.QueryEscape(media+"x"), ""); code != 401 {
		t.Errorf("with a changed token: %d", code)
	}
	if code, body := get("/api/cover/x", admin); code != 200 || body != "Ana" {
		t.Errorf("with the browser's cookie: %d %s", code, body)
	}
}

func TestQualityChoices(t *testing.T) {
	h := authServer(t, config.Config{})
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"ana","name":"Ana","password":"secret-longer"}`, "")
	if code, body, _ := call(h, "PUT", "/api/me", `{"quality":"720"}`, admin); code != 200 || !strings.Contains(body, `"quality":"720"`) {
		t.Errorf("the user's: %d %s", code, body)
	}
	if code, _, _ := call(h, "PUT", "/api/me", `{"quality":"4k"}`, admin); code != 400 {
		t.Errorf("a made-up quality: %d", code)
	}
	_, body, _ := call(h, "GET", "/api/me/devices", "", admin)
	var out struct {
		Devices []struct {
			ID int64 `json:"id"`
		} `json:"devices"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	if len(out.Devices) != 1 {
		t.Fatalf("devices: %s", body)
	}
	path := "/api/me/devices/" + strconv.FormatInt(out.Devices[0].ID, 10)
	if code, body, _ := call(h, "PUT", path, `{"quality":"360"}`, admin); code != 200 || !strings.Contains(body, `"quality":"360"`) {
		t.Errorf("the device's: %d %s", code, body)
	}
	if _, body, _ := call(h, "GET", "/api/me/devices", "", admin); !strings.Contains(body, `"quality":"360"`) {
		t.Errorf("not kept: %s", body)
	}
	if code, _, _ := call(h, "PUT", "/api/me/devices/999", `{"quality":"360"}`, admin); code != 404 {
		t.Errorf("someone else's: %d", code)
	}
}
