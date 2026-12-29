package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"streamiso/internal/app"
	"streamiso/internal/config"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// A player that plays, and notes the seeks and pauses.
type dlnaPlayer struct {
	ports.Player
	mu     sync.Mutex
	seeks  []int64
	pauses int
}

func (p *dlnaPlayer) Playback(bool) (map[string]any, error) {
	return map[string]any{"state": "playing", "time": int64(10)}, nil
}
func (p *dlnaPlayer) SeekTo(s int64) error {
	p.mu.Lock()
	p.seeks = append(p.seeks, s)
	p.mu.Unlock()
	return nil
}
func (p *dlnaPlayer) Pause() error { p.mu.Lock(); p.pauses++; p.mu.Unlock(); return nil }
func (p *dlnaPlayer) Play() error  { return p.Pause() }

// A plain video of three segments, in a folder.
type dlnaVideo struct{ dir string }

func (dlnaVideo) Available() bool              { return true }
func (dlnaVideo) Start() error                 { return nil }
func (dlnaVideo) WaitReady(time.Duration) bool { return true }
func (dlnaVideo) Stop()                        {}
func (v dlnaVideo) File(name string) string {
	p := filepath.Join(v.dir, name)
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

type dlnaCovers struct{ sessCovers }

func (dlnaCovers) Custom(string) string { return "" }

type dlnaDiscs struct{}

func (dlnaDiscs) Scan() *domain.Catalog {
	c := domain.NewCatalog()
	c.Put(&domain.Disc{ID: "d1", FP: "fp1", Kind: "dvd", Title: "Heat", Year: "1995", State: "/media/dvd/Heat.iso", Path: "/media/dvd/Heat.iso"})
	c.Put(&domain.Disc{ID: "d2", FP: "fp2", Kind: "dvd", Title: "Friends S01 D2", State: "/media/dvd/F2.iso", Path: "/media/dvd/F2.iso"})
	c.Put(&domain.Disc{ID: "d3", FP: "fp3", Kind: "dvd", Title: "Friends S01 D1", State: "/media/dvd/F1.iso", Path: "/media/dvd/F1.iso"})
	c.Put(&domain.Disc{ID: "c1", FP: "fp4", Kind: "cd", Title: "Album", State: "cd-s16l:/media/cd/a.bin", Path: "/media/cd/a.bin",
		Tracks: []domain.Span{{Start: 0}}})
	return c
}

func dlnaCall(h http.Handler, method, path, body, from string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "192.168.0.10:8080"
	r.RemoteAddr = from + ":50000"
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func browse(h http.Handler, id string) *httptest.ResponseRecorder {
	return dlnaCall(h, "POST", "/dlna/control/cds", `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Browse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><ObjectID>`+
		id+`</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag><StartingIndex>0</StartingIndex><RequestedCount>0</RequestedCount></u:Browse></s:Body></s:Envelope>`, "192.168.0.20")
}

func TestDLNA(t *testing.T) {
	dir := t.TempDir()
	var playlist strings.Builder
	for i := 0; i < 3; i++ {
		name := fmt.Sprintf("seg%05d.ts", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(fmt.Sprintf("<segment %d>", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		playlist.WriteString("#EXTINF:1.0,\n" + name + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "index.m3u8"), []byte("#EXTM3U\n"+playlist.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	s, db := newAuthServerDB(t, config.Config{PlayerPort: "8081"})
	s.catalog = app.NewCatalog(dlnaDiscs{})
	md := app.NewMetadata(func() app.MetadataConfig { return app.MetadataConfig{} }, nil, nil, sessMeta{}, db.Library(), dlnaCovers{}, s.catalog)
	s.library = app.NewLibrary(db.Library(), sessMeta{}, db.UserDiscs(), dlnaCovers{}, s.catalog, md)
	player := &dlnaPlayer{}
	s.sessions = app.NewPlayerSessions(func() int { return 1 }, func(int) *app.Playback {
		return app.NewPlayback(player, &sessState{}, db.UserDiscs(), dlnaCovers{}, dlnaVideo{dir}, s.catalog, s.library)
	})
	dp := app.NewDLNAPlayer(s.sessions, s.library)
	dp.Linger, dp.Settle = 50*time.Millisecond, time.Millisecond
	s.UseDLNA(dp)
	h := s.Handler()
	_, _, ana := call(h, "POST", "/api/setup", `{"username":"Ana","name":"Ana","password":"secret-longer"}`, "")

	if w := dlnaCall(h, "GET", "/dlna/device.xml", "", "192.168.0.20"); w.Code != 404 {
		t.Errorf("off: %d", w.Code)
	}
	if code, body, _ := call(h, "PUT", "/api/settings", `{"dlna_user":1}`, ana); code != 200 || field(t, body, "settings", "dlna_user") != float64(1) {
		t.Fatalf("on: %d %s", code, body)
	}
	if w := dlnaCall(h, "GET", "/dlna/device.xml", "", "203.0.113.5"); w.Code != 403 {
		t.Errorf("from the internet: %d", w.Code)
	}
	if w := dlnaCall(h, "GET", "/dlna/device.xml", "", "192.168.0.2", "X-Forwarded-For", "203.0.113.5"); w.Code != 403 {
		t.Errorf("through a reverse proxy: %d", w.Code)
	}
	r := httptest.NewRequest("GET", "/dlna/device.xml", nil)
	r.Host, r.RemoteAddr = "nas.local", "192.168.0.20:5000"
	if w := httptest.NewRecorder(); func() int { h.ServeHTTP(w, r); return w.Code }() != 403 {
		t.Errorf("by a name: %d", w.Code)
	}
	if w := dlnaCall(h, "GET", "/dlna/device.xml", "", "192.168.0.20"); w.Code != 200 || !strings.Contains(w.Body.String(), "MediaServer:1") {
		t.Errorf("description: %d %s", w.Code, w.Body.String())
	}
	if w := browse(h, "0"); w.Code != 200 || !strings.Contains(w.Body.String(), "Movies") || !strings.Contains(w.Body.String(), "<TotalMatches>2</TotalMatches>") {
		t.Errorf("root: %d %s", w.Code, w.Body.String())
	}
	w := browse(h, "movies")
	if body := w.Body.String(); w.Code != 200 || !strings.Contains(body, "Heat") || strings.Contains(body, "Album") || strings.Contains(body, "Friends") ||
		!strings.Contains(body, "http://192.168.0.10:8080/dlna/play/d1.ts") {
		t.Errorf("films: %d %s", w.Code, body)
	}
	w = browse(h, "series")
	if body := w.Body.String(); w.Code != 200 || !strings.Contains(body, "Friends") || !strings.Contains(body, "childCount=&#34;2&#34;") {
		t.Errorf("series: %d %s", w.Code, body)
	}
	w = browse(h, "series-friends")
	if body := w.Body.String(); w.Code != 200 || strings.Index(body, "Disc 1") > strings.Index(body, "Disc 2") || !strings.Contains(body, "Disc 1") {
		t.Errorf("a series' discs, in order: %d %s", w.Code, body)
	}
	if w := dlnaCall(h, "GET", "/dlna/play/c1.ts", "", "192.168.0.20"); w.Code != 404 {
		t.Errorf("a CD: %d", w.Code)
	}
	if w := dlnaCall(h, "HEAD", "/dlna/play/d1.ts", "", "192.168.0.20"); w.Code != 200 || len(w.Header()["contentFeatures.dlna.org"]) == 0 ||
		s.sessions.OpenedBy(1) != nil {
		t.Errorf("a HEAD opens nothing: %d %v", w.Code, w.Header())
	}

	// playing: the newest segments but one, then the stream goes on until the renderer goes
	srv := httptest.NewServer(h)
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/dlna/play/d1.ts", nil)
	req.Header.Set("TimeSeekRange.dlna.org", "npt=0:01:05-")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "video/mp2t" || resp.Header.Get("TimeSeekRange.dlna.org") != "npt=0:01:05.000-" {
		t.Errorf("stream: %d %v", resp.StatusCode, resp.Header)
	}
	got := make([]byte, len("<segment 1><segment 2>"))
	if _, err := io.ReadFull(resp.Body, got); err != nil || string(got) != "<segment 1><segment 2>" {
		t.Errorf("segments: %v %q", err, got)
	}
	if err := os.WriteFile(filepath.Join(dir, "seg00003.ts"), []byte("<segment 3>"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "index.m3u8"), []byte("#EXTM3U\n#EXTINF:1.0,\nseg00002.ts\n#EXTINF:1.0,\nseg00003.ts\n"), 0o644)
	got = make([]byte, len("<segment 3>"))
	if _, err := io.ReadFull(resp.Body, got); err != nil || string(got) != "<segment 3>" {
		t.Errorf("the next segment: %v %q", err, got)
	}
	if d := s.sessions.OpenedBy(1); d == nil || d.ID != "d1" {
		t.Errorf("opened for Ana: %v", d)
	}
	player.mu.Lock()
	if len(player.seeks) != 1 || player.seeks[0] != 65 {
		t.Errorf("seeks: %v", player.seeks)
	}
	player.mu.Unlock()
	resp.Body.Close()
	// gone: the session closes a while later
	for i := 0; i < 100 && s.sessions.OpenedBy(1) != nil; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if s.sessions.OpenedBy(1) != nil {
		t.Error("still open after the renderer went")
	}
	if code, body, _ := call(h, "PUT", "/api/settings", `{"dlna_user":-1}`, ana); code != 400 {
		t.Errorf("a bad account: %d %s", code, body)
	}
}

// openingPlayer opens paused, as VLC does, and notes in which order it jumps and plays.
type openingPlayer struct {
	ports.Player
	mu    sync.Mutex
	state string
	did   []string
}

func (p *openingPlayer) do(what, state string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.did, p.state = append(p.did, what), state
	return nil
}
func (p *openingPlayer) Playback(bool) (map[string]any, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return map[string]any{"state": p.state, "time": int64(0)}, nil
}
func (p *openingPlayer) SeekTo(int64) error    { return p.do("seek", "paused") }
func (p *openingPlayer) SetTitle(int64) error  { return p.do("title", "paused") }
func (p *openingPlayer) Title() (int64, error) { return 1, nil }
func (p *openingPlayer) Pause() error          { return p.do("pause", "paused") }
func (p *openingPlayer) Play() error           { return p.do("play", "playing") }

// A renderer opens a few connections at once: the second waits for the disc to start, and does not start it itself.
func TestDLNASecondConnectionWaits(t *testing.T) {
	s, db := newAuthServerDB(t, config.Config{PlayerPort: "8081"})
	s.catalog = app.NewCatalog(dlnaDiscs{})
	md := app.NewMetadata(func() app.MetadataConfig { return app.MetadataConfig{} }, nil, nil, sessMeta{}, db.Library(), dlnaCovers{}, s.catalog)
	s.library = app.NewLibrary(db.Library(), sessMeta{}, db.UserDiscs(), dlnaCovers{}, s.catalog, md)
	player := &openingPlayer{state: "paused"}
	s.sessions = app.NewPlayerSessions(func() int { return 1 }, func(int) *app.Playback {
		return app.NewPlayback(player, &sessState{}, db.UserDiscs(), dlnaCovers{}, dlnaVideo{t.TempDir()}, s.catalog, s.library)
	})
	dp := app.NewDLNAPlayer(s.sessions, s.library)
	dp.Settle = 300 * time.Millisecond
	disc := s.catalog.Get(true).Get("d1")
	u := &domain.User{ID: 1, Name: "Ana", Admin: true, AllLibraries: true}
	begin := time.Now()
	var wg sync.WaitGroup
	for i := range 2 {
		wg.Go(func() {
			time.Sleep(time.Duration(i) * 100 * time.Millisecond) // the second comes while the disc settles
			if _, _, err := dp.Open(disc, u); err != nil {
				t.Error(err)
			}
			if d := time.Since(begin); d < dp.Settle {
				t.Errorf("connection %d went on after %v, before the disc started", i, d)
			}
		})
	}
	wg.Wait()
	plays := 0
	for _, w := range player.did {
		if w == "play" {
			plays++
		}
	}
	if plays != 1 {
		t.Errorf("what the player was told: %v", player.did)
	}
}
