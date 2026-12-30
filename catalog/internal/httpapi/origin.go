package httpapi

import (
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"streamiso/internal/domain"
)

// Which pages may use the API, before asking who the user is (auth.go). A browser's session is its cookie, and
// a page of another origin must not act with it: the cookie is SameSite=Strict, which keeps other websites out,
// but not the other ports of this same host (the player's own page, at the same address). So the cookie counts
// only for the server's own pages, and every other page must log in itself.
//
// A browser names the page behind every request it sends across origins (and every POST) in the Origin
// header. A request to /api/ is let through when:
//   - it has no Origin: not a browser page (the Android app's own calls, curl), or a same-origin GET;
//   - its Origin is this server, as the browser reached it (the catalog's own pages);
//   - it carries a token in "Authorization: Bearer" (an app's login or an API key; auth.go checks it). This is
//     how the TV apps call it: they run from a packaged page and send the origin "null", which any website can
//     send too, from a sandboxed frame, so the origin alone proves nothing;
//   - it is how an app logs in or finds the server (POST /api/auth/token, GET /api/info, and Quick Connect:
//     POST /api/quickconnect, GET /api/quickconnect/{secret}).
//
// Every other origin gets the CORS headers, without credentials, so an app can read the answers (and why it
// was refused); only a token lets it do anything. Images (<img>) and the plain video (<video>) send no Origin;
// they carry a media token in their URL instead (auth.go).
//
// The Origin check trusts the Host header, and DNS rebinding defeats that: a website makes its own name resolve
// to this server's address, so its pages become "same origin" with the catalog, and could read the player's
// password. hostAllowed refuses every request whose Host is a public name the settings do not list.

// Names that a website cannot make its own: the domains of home networks, mDNS and Tailscale's MagicDNS.
var localSuffixes = []string{".localhost", ".local", ".lan", ".home", ".internal", ".home.arpa", ".ts.net"}

// hostAllowed: the request names this server by an IP address, localhost, a name without dots (a machine on the
// network, or the compose service), a home-network name, or one of the server names in the settings
// (the address to share has one too).
func hostAllowed(host string, allowed []string) bool {
	name := HostName(host)
	if name == "" || name == "localhost" || !strings.Contains(name, ".") || net.ParseIP(name) != nil {
		return true
	}
	for _, s := range localSuffixes {
		if strings.HasSuffix(name, s) {
			return true
		}
	}
	return slices.Contains(allowed, name)
}

// HostName is a Host header without its port, in lower case and without a final dot ("[::1]:8080" gives "::1").
func HostName(host string) string { return domain.HostName(host) }

// checkHost answers 403 to a request for a name the server does not know (see hostAllowed). false means it did.
func (s *Server) checkHost(w http.ResponseWriter, r *http.Request) bool {
	settings := s.settings.Get()
	if hostAllowed(r.Host, settings.Hosts()) {
		return true
	}
	log.Printf("Refused a request for host %q: add it to the server names in the settings if this server is reached by that name", HostName(r.Host))
	jsonErrorParams(w, http.StatusForbidden, "unknown_host", "This server is not reached by the name "+HostName(r.Host)+
		": an administrator can add it to the server names in the settings", map[string]any{"host": HostName(r.Host)})
	return false
}

// sameOrigin: the page's origin is this server, by the address the browser used (Host, or the Host a reverse
// proxy was asked for).
func sameOrigin(origin string, r *http.Request) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Host)
	for _, h := range []string{r.Host, r.Header.Get("X-Forwarded-Host")} {
		if h = strings.ToLower(strings.TrimSpace(strings.Split(h, ",")[0])); h != "" && h == host {
			return true
		}
	}
	return false
}

// foreign: the request comes from a page of another origin, which may not use the browser's cookie.
func foreign(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	return origin != "" && !sameOrigin(origin, r)
}

// openToApps are the calls an app makes before it has a token.
func openToApps(r *http.Request) bool {
	switch r.Method {
	case http.MethodPost:
		return r.URL.Path == "/api/auth/token" || r.URL.Path == "/api/quickconnect"
	case http.MethodGet:
		return r.URL.Path == "/api/info" || strings.HasPrefix(r.URL.Path, "/api/quickconnect/")
	}
	return false
}

// guard checks a request to /api/ (see above) and sets the CORS headers. false means it was answered already
// (403).
func (s *Server) guard(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return true
	}
	if !foreign(r) {
		return true
	}
	// A preflight carries no token (only the name of its header), so it is always answered.
	w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
	w.Header().Add("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
	w.Header().Set("Access-Control-Max-Age", "600")
	if r.Method == http.MethodOptions || openToApps(r) || bearerToken(r) != "" {
		return true
	}
	jsonError(w, http.StatusForbidden, "foreign_origin",
		"Other websites and apps must log in: send the token of POST /api/auth/token as \"Authorization: Bearer\"")
	return false
}
