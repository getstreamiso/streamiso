package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"streamiso/internal/config"
)

func guarded(cfg config.Config, method, target, origin string, header map[string]string) (*httptest.ResponseRecorder, bool) {
	s := &Server{cfg: cfg, settings: fixedSettings()}
	r := httptest.NewRequest(method, target, nil)
	r.Host = "192.168.0.10:8080"
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	return w, s.guard(w, r)
}

func TestHostAllowed(t *testing.T) {
	allowed := []string{"streamiso.example.com"}
	cases := []struct {
		host string
		ok   bool
	}{
		{"192.168.0.10:8080", true},
		{"192.168.0.10", true},
		{"[fe80::1]:8080", true},
		{"localhost:8080", true},
		{"nas:8080", true},                    // a machine on the network
		{"catalog:8080", true},                // the compose service, behind a proxy
		{"tv-server.local:8080", true},        // mDNS
		{"server.home.arpa", true},            // home network
		{"server.tail1234.ts.net:8080", true}, // Tailscale MagicDNS
		{"", true},                            // HTTP/1.0 without Host
		{"STREAMISO.example.com.:8080", true}, // in ALLOWED_HOSTS, any case, final dot
		{"rebind.evil.example:8080", false},   // DNS rebinding: a website's own name
		{"example.com", false},
		{"localhost.evil.example", false},
	}
	for _, c := range cases {
		if got := hostAllowed(c.host, allowed); got != c.ok {
			t.Errorf("hostAllowed(%q) = %v, want %v", c.host, got, c.ok)
		}
	}
}

func TestCheckHostRefusesUnknownNames(t *testing.T) {
	s := &Server{cfg: config.Config{}, settings: fixedSettings()}
	r := httptest.NewRequest("GET", "/api/player", nil)
	r.Host = "rebind.evil.example:8080"
	w := httptest.NewRecorder()
	if s.checkHost(w, r) || w.Code != http.StatusForbidden {
		t.Fatalf("checkHost let a public name through (status %d)", w.Code)
	}
}

func TestGuard(t *testing.T) {
	closed := config.Config{}
	bearer := map[string]string{"Authorization": "Bearer some-token"}
	cases := []struct {
		name    string
		cfg     config.Config
		method  string
		target  string
		origin  string
		header  map[string]string
		allowed bool
		cors    string // Access-Control-Allow-Origin expected ("" for none)
	}{
		{"no origin (native app, curl)", closed, "POST", "/api/stop", "", nil, true, ""},
		{"same origin", closed, "POST", "/api/stop", "http://192.168.0.10:8080", nil, true, ""},
		{"same origin through a proxy", closed, "POST", "/api/stop", "https://player.example",
			map[string]string{"X-Forwarded-Host": "player.example"}, true, ""},
		{"other website", closed, "POST", "/api/stop", "https://evil.example", nil, false, "https://evil.example"},
		{"other port of the same host", closed, "POST", "/api/stop", "http://192.168.0.10:8081", nil, false, "http://192.168.0.10:8081"},
		{"TV app without a token", closed, "GET", "/api/player", "null", nil, false, "null"},
		{"TV app with a token (checked later)", closed, "GET", "/api/player", "null", bearer, true, "null"},
		{"TV app logging in", closed, "POST", "/api/auth/token", "null", nil, true, "null"},
		{"TV app finding the server", closed, "GET", "/api/info", "null", nil, true, "null"},
		{"the browser login is not for other origins", closed, "POST", "/api/auth/login", "null", nil, false, "null"},
		{"preflight is answered", closed, "OPTIONS", "/api/discs", "null", nil, true, "null"},
		{"pages outside /api/ are not checked", closed, "GET", "/player", "https://evil.example", nil, true, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, ok := guarded(c.cfg, c.method, c.target, c.origin, c.header)
			if ok != c.allowed {
				t.Fatalf("allowed = %v, want %v (status %d, %s)", ok, c.allowed, w.Code, w.Body.String())
			}
			if !ok && w.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", w.Code)
			}
			if got := w.Header().Get("Access-Control-Allow-Origin"); got != c.cors {
				t.Fatalf("Access-Control-Allow-Origin = %q, want %q", got, c.cors)
			}
		})
	}
}
