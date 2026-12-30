package playerapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWatched(t *testing.T) {
	status, body := 200, `{"count":0}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/1/api/login":
			w.Write([]byte(`{"token":"t"}`))
		case "/1/api/room/viewers":
			w.WriteHeader(status)
			w.Write([]byte(body))
		}
	}))
	defer srv.Close()
	h := New(t.TempDir(), srv.URL+"/1", func() string { return "x" })
	if on, err := h.Watched(); on || err != nil {
		t.Errorf("nobody: %v %v", on, err)
	}
	body = `{"count":2}`
	if on, err := h.Watched(); !on || err != nil {
		t.Errorf("two viewers: %v %v", on, err)
	}
	status, body = 404, `{"message":"not found"}` // a player without this call
	if _, err := h.Watched(); err == nil {
		t.Error("a player that does not say gave an answer")
	}
	h.active = true // a TV fetches the plain video
	if on, err := h.Watched(); !on || err != nil {
		t.Errorf("the plain video: %v %v", on, err)
	}
}
