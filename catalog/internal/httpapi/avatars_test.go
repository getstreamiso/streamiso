package httpapi

import (
	"path/filepath"
	"strings"
	"testing"

	"streamiso/internal/adapters/fsstore"
	"streamiso/internal/adapters/jellyfin"
	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/app"
	"streamiso/internal/config"
	"streamiso/internal/domain"
)

func TestAvatarRoutes(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlitestore.Open(filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	settings, err := app.NewSettings(db, &playerFile{}, domain.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	accounts := app.NewAccounts(db)
	accounts.UseJellyfin(jellyfin.New(), settings.Get)
	covers := fsstore.New(config.Config{CoverDir: dir}).Covers()
	if err := db.ReplaceAvatars("tv:456", []domain.Avatar{{ID: "tvdb-1", Name: "Homer Simpson", Title: "The Simpsons"},
		{ID: "tvdb-2", Name: "No picture", Title: "The Simpsons", Order: 1}}); err != nil {
		t.Fatal(err)
	}
	if err := covers.SaveArt("avatar-tvdb-1", "image", []byte("\xff\xd8\xff a picture")); err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: config.Config{}, accounts: accounts, settings: settings}
	s.UseAvatars(app.NewAvatars(db, nil, func() bool { return true }, nil, nil, covers, nil))
	h := s.Handler()

	_, _, admin := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")
	if code, _, _ := call(h, "GET", "/api/avatars", "", ""); code != 401 {
		t.Errorf("the gallery without a login: %d", code)
	}
	code, body, _ := call(h, "GET", "/api/avatars", "", admin)
	if code != 200 || !strings.Contains(body, `"id":"tvdb-1"`) || !strings.Contains(body, `"image":"/api/avatars/tvdb-1/image"`) ||
		strings.Contains(body, "tvdb-2") {
		t.Fatalf("gallery: %d %s", code, body) // one with no picture is left out
	}
	if code, body, _ := call(h, "GET", "/api/avatars/tvdb-1/image", "", admin); code != 200 || !strings.Contains(body, "a picture") {
		t.Errorf("picture: %d %s", code, body)
	}
	if code, _, _ := call(h, "GET", "/api/avatars/..%2Fs.db/image", "", admin); code != 404 {
		t.Errorf("a bad id: %d", code)
	}
	if code, body, _ := call(h, "PUT", "/api/me/avatar", `{"avatar":"tvdb-2"}`, admin); code != 404 || !strings.Contains(body, "unknown_avatar") {
		t.Errorf("one with no picture: %d %s", code, body)
	}
	if code, body, _ := call(h, "PUT", "/api/me/avatar", `{"avatar":7}`, admin); code != 400 {
		t.Errorf("not an id: %d %s", code, body)
	}
	if code, body, _ := call(h, "PUT", "/api/me/avatar", `{"avatar":"tvdb-1"}`, admin); code != 200 || !strings.Contains(body, `"avatar":"/api/avatars/tvdb-1/image"`) {
		t.Fatalf("choose: %d %s", code, body)
	}
	if code, body, _ := call(h, "GET", "/api/me", "", admin); code != 200 || !strings.Contains(body, `"avatar":"/api/avatars/tvdb-1/image"`) {
		t.Errorf("me: %d %s", code, body)
	}
	if code, body, _ := call(h, "PUT", "/api/me/avatar", `{"avatar":""}`, admin); code != 200 || !strings.Contains(body, `"avatar":null`) {
		t.Errorf("none: %d %s", code, body)
	}
}
