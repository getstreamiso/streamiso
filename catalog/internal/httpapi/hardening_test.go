package httpapi

import (
	"compress/gzip"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/config"
)

func TestLoginThrottleAtOnce(t *testing.T) {
	h := authServer(t, config.Config{})
	call(h, "POST", "/api/setup", `{"username":"Ana","password":"secret-longer"}`, "")
	var mu sync.Mutex
	var wg sync.WaitGroup
	codes := map[int]int{}
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _, _ := call(h, "POST", "/api/auth/login", `{"username":"ana","password":"nope"}`, "")
			mu.Lock()
			codes[code]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codes[401] != maxFailuresForTest || codes[429] != 20-maxFailuresForTest {
		t.Errorf("20 wrong passwords at once: %v, want %d checked", codes, maxFailuresForTest)
	}
}

func TestRightPasswordsAreNotCounted(t *testing.T) {
	h := authServer(t, config.Config{})
	call(h, "POST", "/api/setup", `{"username":"Ana","password":"secret-longer"}`, "")
	for i := 0; i <= maxFailuresForTest; i++ {
		if code, body, _ := call(h, "POST", "/api/auth/login", `{"username":"ana","password":"secret-longer"}`, ""); code != 200 {
			t.Fatalf("right password number %d: %d %s", i+1, code, body)
		}
	}
}

func TestChangePasswordThrottle(t *testing.T) {
	h := authServer(t, config.Config{})
	_, _, ana := call(h, "POST", "/api/setup", `{"username":"Ana","password":"secret-longer"}`, "")
	for i := 0; i < maxFailuresForTest; i++ {
		if code, body, _ := call(h, "POST", "/api/me/password", `{"current":"nope","password":"other1-longer"}`, ana); code != 403 {
			t.Fatalf("a wrong current password: %d %s", code, body)
		}
	}
	if code, body, _ := call(h, "POST", "/api/me/password", `{"current":"secret-longer","password":"other1-longer"}`, ana); code != 429 {
		t.Errorf("after too many: %d %s", code, body)
	}
}

func TestRefusedUpdateChangesNothing(t *testing.T) {
	h := authServer(t, config.Config{})
	_, _, ana := call(h, "POST", "/api/setup", `{"username":"Ana","password":"secret-longer"}`, "")
	call(h, "POST", "/api/users", `{"username":"bia","name":"Bia","password":"pass1-longer"}`, ana)
	if code, body, _ := call(h, "PUT", "/api/users/2", `{"name":"Beatriz","admin":true,"password":"x"}`, ana); code != 400 {
		t.Fatalf("a bad password: %d %s", code, body)
	}
	if body := mustGet(t, h, "/api/users", ana); strings.Contains(body, "Beatriz") {
		t.Errorf("the refused change was kept: %s", body)
	}
}

func TestMediaTokenStays(t *testing.T) {
	h := authServer(t, config.Config{})
	_, _, ana := call(h, "POST", "/api/setup", `{"username":"Ana","password":"secret-longer"}`, "")
	expires := func() string {
		return strings.Split(field(t, mustGet(t, h, "/api/me", ana), "media_token").(string), ".")[1]
	}
	if e := expires(); !strings.HasSuffix(e, "00") || e != expires() {
		t.Errorf("the token changes with each answer: %s", e)
	}
}

func TestBigJSON(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip, deflate")
	w := httptest.NewRecorder()
	writeBigJSON(w, r, map[string]any{"a": 1})
	z, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(z); w.Header().Get("Content-Encoding") != "gzip" || strings.TrimSpace(string(b)) != `{"a":1}` {
		t.Errorf("compressed: %s %v", b, w.Header())
	}
	w = httptest.NewRecorder()
	writeBigJSON(w, httptest.NewRequest("GET", "/", nil), map[string]any{"a": 1})
	if w.Header().Get("Content-Encoding") != "" || strings.TrimSpace(w.Body.String()) != `{"a":1}` {
		t.Errorf("not asked for compressed: %s %v", w.Body, w.Header())
	}
}

func TestDatabaseIsPrivate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.db")
	db, err := sqlitestore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	name, err := db.Backup(t.Context(), filepath.Join(dir, "backups"), 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{path, filepath.Join(dir, "backups", name)} {
		if st, err := os.Stat(f); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", f, st.Mode(), err)
		}
	}
}
