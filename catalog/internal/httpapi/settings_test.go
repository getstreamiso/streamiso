package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"streamiso/internal/app"
	"streamiso/internal/config"
	"streamiso/internal/domain"
)

// memSettings keeps the settings in memory (ports.SettingsStore).
type memSettings struct {
	saved *domain.Settings
}

func (m *memSettings) LoadSettings(into *domain.Settings) (bool, error) {
	if m.saved == nil {
		return false, nil
	}
	*into = *m.saved
	return true, nil
}

func (m *memSettings) SaveSettings(s domain.Settings) error {
	m.saved = &s
	return nil
}

// playerFile is the player's copy of the settings (ports.PlayerSettings).
type playerFile struct {
	mu   sync.Mutex
	last map[string]any
}

func (p *playerFile) WriteSettings(v map[string]any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.last = v
	return nil
}

// fixedSettings are the defaults, with these host names allowed.
func fixedSettings(hosts ...string) *app.Settings {
	s := domain.DefaultSettings()
	s.AllowedHosts = hosts
	settings, err := app.NewSettings(&memSettings{}, &playerFile{}, s)
	if err != nil {
		panic(err)
	}
	return settings
}

func TestSettingsRoutes(t *testing.T) {
	h := authServer(t, config.Config{})
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")
	if code, _, _ := call(h, "POST", "/api/users", `{"username":"Bia","name":"Bia","password":"secret-longer"}`, admin); code != 200 {
		t.Fatalf("a user: %d", code)
	}
	_, _, bia := call(h, "POST", "/api/auth/login", `{"username":"Bia","name":"Bia","password":"secret-longer"}`, "")

	code, body, _ := call(h, "GET", "/api/settings", "", admin)
	if code != 200 || !strings.Contains(body, `"stream_resolution":"1024x576"`) || !strings.Contains(body, `"choices"`) {
		t.Fatalf("GET /api/settings: %d %s", code, body)
	}
	if !strings.Contains(body, `"encoder":{"gpu":"","in_use":""}`) {
		t.Errorf("a player that says nothing of its encoder: %s", body)
	}
	if code, _, _ := call(h, "GET", "/api/settings", "", bia); code != 403 {
		t.Errorf("a user who is not an administrator read the settings: %d", code)
	}
	if code, _, _ := call(h, "PUT", "/api/settings", `{"stream_fps":25}`, bia); code != 403 {
		t.Errorf("a user who is not an administrator changed the settings: %d", code)
	}

	code, body, _ = call(h, "PUT", "/api/settings", `{"tmdb_language":"pt-br","stream_fps":25,"allowed_hosts":["Movies.Example.com"]}`, admin)
	var got struct{ Settings domain.Settings }
	if code != 200 || json.Unmarshal([]byte(body), &got) != nil {
		t.Fatalf("PUT /api/settings: %d %s", code, body)
	}
	if s := got.Settings; s.TMDBLanguage != "pt-BR" || s.StreamFPS != 25 || s.StreamBitrate != 4000 ||
		len(s.AllowedHosts) != 1 || s.AllowedHosts[0] != "movies.example.com" {
		t.Errorf("after PUT: %+v", s)
	}

	// the new name is let in at once
	r, _, _ := callHost(h, "movies.example.com", "/api/settings", admin)
	if r != 200 {
		t.Errorf("a name just allowed answered %d", r)
	}

	code, body, _ = call(h, "PUT", "/api/settings", `{"stream_fps":500}`, admin)
	if code != 400 || !strings.Contains(body, `"out_of_range"`) || !strings.Contains(body, `"field":"stream_fps"`) {
		t.Errorf("a bad value: %d %s", code, body)
	}
	code, body, _ = call(h, "PUT", "/api/settings", `{"deinterlace":"magic"}`, admin)
	if code != 400 || !strings.Contains(body, `"bad_setting"`) {
		t.Errorf("a bad choice: %d %s", code, body)
	}
	code, body, _ = call(h, "PUT", "/api/settings", `{"stream_fps":"fast"}`, admin)
	if code != 400 || !strings.Contains(body, `"invalid_json"`) {
		t.Errorf("a value of the wrong type: %d %s", code, body)
	}
	if _, body, _ := call(h, "GET", "/api/settings", "", admin); !strings.Contains(body, `"stream_fps":25`) {
		t.Errorf("a refused change was kept: %s", body)
	}
}

func TestSettingsStartFromInitial(t *testing.T) {
	store, player := &memSettings{}, &playerFile{}
	initial := domain.DefaultSettings()
	initial.StreamFPS, initial.Deinterlace, initial.DVDAudioLanguage = 25, "bad", "PT"
	s, err := app.NewSettings(store, player, initial)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Get()
	if got.StreamFPS != 25 || got.Deinterlace != "yadif" || got.DVDAudioLanguage != "pt" {
		t.Errorf("from the first settings, a bad value keeping its default: %+v", got)
	}
	if player.last["encoder"] != "auto" {
		t.Errorf("the encoder handed to the player: %v", player.last["encoder"])
	}
	if store.saved == nil || player.last["fps"] != 25 || player.last["audio_language"] != "pt" {
		t.Errorf("not stored, or not handed to the player: %v %v", store.saved, player.last)
	}

	// the next start reads what was stored, not the first settings
	initial.StreamFPS = 60
	if s, _ = app.NewSettings(store, player, initial); s.Get().StreamFPS != 25 {
		t.Errorf("the next start took the first settings: %d", s.Get().StreamFPS)
	}
}

// callHost is a GET for path by the server name host, with the session cookie.
func callHost(h http.Handler, host, path, cookie string) (int, string, string) {
	r := httptest.NewRequest("GET", path, nil)
	r.Host = host
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, w.Body.String(), ""
}
