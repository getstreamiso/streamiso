package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"streamiso/internal/config"
)

// Each page of the library has its own address, which serves the library's page (a bookmark opens it).
func TestLibraryAddresses(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("the library"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newAuthServer(t, config.Config{StaticDir: dir}).Handler()
	paths := []string{"/all", "/favorites", "/library/Filmes", "/library/S%C3%A9ries", "/disc/a101541fb350", "/genre/Drama", "/person/1158", "/artist/Queen", "/artist/Sim%C3%A3o%20%26%20Garfunkel", "/decade/1990s", "/collections", "/collection/tmdb%3A1241", "/library/Filmes?q=heat", "/playlists", "/playlist/3"}
	for _, p := range paths {
		if code, _, _ := call(h, "GET", p, "", ""); code != 302 {
			t.Errorf("%s before the setup: %d", p, code)
		}
	}
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")
	for _, p := range paths {
		if code, body, _ := call(h, "GET", p, "", admin); code != 200 || body != "the library" {
			t.Errorf("%s: %d %q", p, code, body)
		}
	}
	r := httptestGet(h, "/disc/a101541fb350")
	if loc := r.Header().Get("Location"); !strings.HasPrefix(loc, "/login?next=%2Fdisc%2Fa101541fb350") {
		t.Errorf("logged out, a disc's address goes to %q", loc)
	}
}

func httptestGet(h http.Handler, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	r.Host = "192.168.0.10:8080"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
