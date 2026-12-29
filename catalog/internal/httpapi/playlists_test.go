package httpapi

import (
	"fmt"
	"strings"
	"testing"

	"streamiso/internal/app"
	"streamiso/internal/config"
)

func TestPlaylistsAPI(t *testing.T) {
	s, db := newAuthServerDB(t, config.Config{PlayerPort: "8081"})
	s.catalog = app.NewCatalog(sessDiscs{})
	s.library = app.NewLibrary(db.Library(), sessMeta{}, db.UserDiscs(), sessCovers{}, s.catalog, nil)
	s.sessions = app.NewPlayerSessions(func() int { return 2 }, func(int) *app.Playback {
		return app.NewPlayback(sessPlayer{}, &sessState{}, db.UserDiscs(), sessCovers{}, sessVideo{}, s.catalog, s.library)
	})
	s.UsePlaylists(app.NewPlaylists(db, s.catalog, s.library))
	h := s.Handler()
	_, _, ana := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")
	call(h, "POST", "/api/users", `{"username":"Bia","name":"Bia","password":"pass1-longer"}`, ana)
	_, _, bia := call(h, "POST", "/api/auth/login", `{"username":"bia","password":"pass1-longer"}`, "")

	if code, body, _ := call(h, "GET", "/api/playlists", "", ana); code != 200 || len(field(t, body, "playlists").([]any)) != 0 {
		t.Fatalf("none yet: %d %s", code, body)
	}
	code, body, _ := call(h, "POST", "/api/playlists", `{"name":"Films","items":[{"disc":"d1"}]}`, ana)
	if code != 201 || field(t, body, "count") != float64(1) || field(t, body, "items", "0", "disc_title") != "Heat" {
		t.Fatalf("created: %d %s", code, body)
	}
	id := fmt.Sprint(field(t, body, "id"))
	if code, body, _ := call(h, "POST", "/api/playlists", `{"name":""}`, ana); code != 400 || !strings.Contains(body, "playlist_name_missing") {
		t.Errorf("no name: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/playlists/"+id+"/items", `{"disc":"d1"}`, ana); code != 200 ||
		field(t, body, "count") != float64(2) {
		t.Errorf("an item added: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/playlists/"+id+"/items", `{"disc":"nope"}`, ana); code != 400 || !strings.Contains(body, "no_such_disc") {
		t.Errorf("an unknown disc: %d %s", code, body)
	}
	if code, body, _ := call(h, "PUT", "/api/playlists/"+id, `{"name":"Heat twice"}`, ana); code != 200 || field(t, body, "name") != "Heat twice" {
		t.Errorf("renamed: %d %s", code, body)
	}
	// Bia does not see Ana's
	for _, c := range [][3]string{{"GET", "/api/playlists/" + id, ""}, {"PUT", "/api/playlists/" + id, `{"name":"x"}`},
		{"POST", "/api/playlists/" + id + "/items", `{"disc":"d1"}`}, {"POST", "/api/playlists/" + id + "/play", "{}"},
		{"DELETE", "/api/playlists/" + id, ""}, {"GET", "/api/playlists/x", ""}} {
		if code, body, _ := call(h, c[0], c[1], c[2], bia); code != 404 || !strings.Contains(body, "no_such_playlist") {
			t.Errorf("Bia %s %s: %d %s", c[0], c[1], code, body)
		}
	}
	// played from its second item
	if code, body, _ := call(h, "POST", "/api/playlists/"+id+"/play", `{"from":1}`, ana); code != 200 ||
		field(t, body, "session") != "1" || field(t, body, "playlist", "pos") != float64(1) || field(t, body, "playlist", "count") != float64(1) {
		t.Errorf("played: %d %s", code, body)
	}
	if code, body, _ := call(h, "POST", "/api/playlists/"+id+"/play", `{"from":5}`, ana); code != 400 || !strings.Contains(body, "no_such_item") {
		t.Errorf("from past the end: %d %s", code, body)
	}
	if code, body, _ := call(h, "DELETE", "/api/playlists/"+id, "", ana); code != 200 {
		t.Errorf("deleted: %d %s", code, body)
	}
	if code, _, _ := call(h, "GET", "/api/playlists/"+id, "", ana); code != 404 {
		t.Errorf("deleted, still there: %d", code)
	}
}
