package httpapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"streamiso/internal/config"
)

func TestBackups(t *testing.T) {
	data := t.TempDir()
	s, db := newAuthServerDB(t, config.Config{DataDir: data, DBFile: filepath.Join(data, "streamiso.db")})
	dir := filepath.Join(data, "backups")
	restarted := make(chan struct{}, 1)
	s.UseBackups(dir, func(ctx context.Context) (string, error) { return db.Backup(ctx, dir, 8) },
		func() { restarted <- struct{}{} })
	h := s.Handler()
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"ana","name":"Ana","password":"secret-longer"}`, "")
	name, err := db.Backup(context.Background(), dir, 8)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)

	code, body, _ := call(h, "GET", "/api/backups", "", admin)
	var out struct {
		Backups []struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
		} `json:"backups"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	if code != 200 || len(out.Backups) != 1 || out.Backups[0].Name != name || out.Backups[0].Size == 0 {
		t.Fatalf("%d %s", code, body)
	}
	for _, p := range []string{"/api/backups/notes.txt", "/api/backups/..%2Fstreamiso.db", "/api/backups/streamiso-x.db"} {
		if code, _, _ := call(h, "GET", p, "", admin); code != 404 {
			t.Errorf("%s: %d", p, code)
		}
	}
	code, file, _ := call(h, "GET", "/api/backups/"+name, "", admin)
	if code != 200 || !strings.HasPrefix(file, "SQLite format 3") {
		t.Errorf("download: %d", code)
	}

	// a file that is no database is refused, and nothing restarts
	if code, body, _ := call(h, "POST", "/api/backups/restore", "hello", admin); code != 400 || !strings.Contains(body, "not_a_backup") {
		t.Errorf("junk upload: %d %s", code, body)
	}

	code, body, _ = call(h, "POST", "/api/backups/"+name+"/restore", "", admin)
	if code != 202 || !strings.Contains(body, `"restarting":true`) {
		t.Fatalf("restore: %d %s", code, body)
	}
	<-restarted
	if _, err := os.Stat(filepath.Join(data, "streamiso.db.restore")); err != nil {
		t.Error("nothing staged")
	}
	if code, _, _ := call(h, "POST", "/api/backups/"+name+"/restore", "", admin); code != 409 {
		t.Errorf("a second restore: %d", code)
	}
	_, body, _ = call(h, "GET", "/api/backups", "", admin)
	if strings.Count(body, `"name"`) != 2 || !strings.Contains(body, `"restoring":true`) {
		t.Errorf("no copy before the restore: %s", body)
	}
	if code, _, _ := call(h, "DELETE", "/api/backups/"+name, "", admin); code != 200 {
		t.Errorf("delete: %d", code)
	}
}
