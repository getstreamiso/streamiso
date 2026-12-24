package httpapi

import (
	"crypto/subtle"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Which pages may use the API, before asking who the user is (auth.go). The session cookie is SameSite=Strict,
// so another website's page cannot use a user's session; this check also keeps it from using the API key's
// user, and answers it plainly. Without it, a page anywhere on the internet, opened on the same network, could
// start or stop discs, edit the library or read the player's password from /api/player.
//
// A browser names the page behind every request it sends across origins (and every POST) in the Origin
// header. A request to /api/ is let through when:
//   - it has no Origin: not a browser page (the Android app's own calls, curl), or a same-origin GET;
//   - its Origin is this server, as the browser reached it (the catalog's own pages);
//   - it carries API_KEY, in the X-StreamISO-Key header or the "key" query parameter (for sendBeacon, which
//     cannot set headers). This is how the TV apps call it: they run from a packaged page and send the origin
//     "null", which any website can send too, from a sandboxed frame, so the origin alone proves nothing.
//
// Images (<img>) and the plain video (<video>) are fetched without an Origin, so they keep working anywhere.
//
// The Origin check trusts the Host header, and DNS rebinding defeats that: a website makes its own name resolve
// to this server's address, so its pages become "same origin" with the catalog, and could read the player's
// password. hostAllowed refuses every request whose Host is a public name that ALLOWED_HOSTS does not list.

const keyHeader = "X-StreamISO-Key"

// Names that a website cannot make its own: the domains of home networks, mDNS and Tailscale's MagicDNS.
var localSuffixes = []string{".localhost", ".local", ".lan", ".home", ".internal", ".home.arpa", ".ts.net"}

// hostAllowed: the request names this server by an IP address, localhost, a name without dots (a machine on the
// network, or the compose service), a home-network name, or one of the names in ALLOWED_HOSTS.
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
func HostName(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.TrimSuffix(strings.Trim(host, "[]"), ".")
}

// checkHost answers 403 to a request for a name the server does not know (see hostAllowed). false means it did.
func (s *Server) checkHost(w http.ResponseWriter, r *http.Request) bool {
	if hostAllowed(r.Host, s.cfg.AllowedHosts) {
		return true
	}
	log.Printf("Refused a request for host %q: add it to ALLOWED_HOSTS in .env if this server is reached by that name", HostName(r.Host))
	jsonErrorParams(w, http.StatusForbidden, "unknown_host", "This server is not reached by the name "+HostName(r.Host)+
		": add it to ALLOWED_HOSTS in the server's .env", map[string]any{"host": HostName(r.Host)})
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

func (s *Server) keyOK(r *http.Request) bool {
	if s.cfg.APIKey == "" {
		return false
	}
	key := r.Header.Get(keyHeader)
	if key == "" {
		key = r.URL.Query().Get("key")
	}
	return subtle.ConstantTimeCompare([]byte(key), []byte(s.cfg.APIKey)) == 1
}

// guard checks a request to /api/ (see above) and sets the CORS headers. false means it was answered already
// (403).
func (s *Server) guard(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return true
	}
	origin := r.Header.Get("Origin")
	if origin == "" || sameOrigin(origin, r) {
		return true
	}
	// With an API key, every origin gets the CORS headers, so an app can read why it was refused; only the key
	// lets it do anything. A preflight carries no key (only the name of its header), so it is always answered.
	if s.cfg.APIKey != "" {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Add("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, "+keyHeader)
		w.Header().Set("Access-Control-Max-Age", "600")
	}
	if r.Method == http.MethodOptions {
		return true // answered by the router, with the CORS headers or without them
	}
	if s.keyOK(r) {
		return true
	}
	code, msg := "foreign_origin", "This server does not accept calls from other websites or apps (set API_KEY in its .env for the TV apps)"
	if s.cfg.APIKey != "" {
		code, msg = "bad_api_key", "Missing or wrong API key (API_KEY in the server's .env)"
	}
	jsonError(w, http.StatusForbidden, code, msg)
	return false
}
