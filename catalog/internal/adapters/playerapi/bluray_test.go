package playerapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"streamiso/internal/ports"
	"testing"
)

func TestParseBluray(t *testing.T) {
	// the longest is an extra with no subtitles; the film has more languages
	l, err := parseBluray([]byte(`{"titles":[
		{"playlist":10,"duration":2919,"angles":1,"chapters":[0,305],"audio":[{"lang":"eng"}],"subtitles":[]},
		{"playlist":800,"duration":2885,"angles":1,"chapters":[0,305.5],"audio":[{"codec":"DTS-HD MA","channels":6,"lang":"eng"}],"subtitles":[{"lang":"por"},{"lang":"spa"}]},
		{"playlist":451,"duration":1809,"clips":18,"chapters":[0,93],"audio":[{"lang":"eng"}],"subtitles":[{"lang":"por"},{"lang":"spa"}]},
		{"playlist":801,"duration":2656,"angles":1,"chapters":[0,300],"audio":[{"lang":"eng"}],"subtitles":[{"lang":"por"},{"lang":"spa"}]},
		{"playlist":802,"duration":2656.2,"angles":1,"chapters":[0,300],"audio":[{"lang":"eng"}],"subtitles":[{"lang":"por"},{"lang":"spa"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if m := l.MainTitle(); m != 2 {
		t.Errorf("main title %d", m)
	}
	if e := l.EpisodeTitles(0); len(e) != 3 || e[0] != 2 || e[1] != 4 || e[2] != 5 {
		t.Errorf("episodes %v", e)
	}
	if s := l.Titles[1].Spans[1]; s != [2]int64{800*playlistSpan + 305500, 800*playlistSpan + 2885000} {
		t.Errorf("span %v", s)
	}
	if l.Sets[2].Subtitles[0].Lang != "pt" {
		t.Errorf("language %q", l.Sets[2].Subtitles[0].Lang)
	}
	if _, err := parseBluray([]byte(`{"titles":[]}`)); err == nil {
		t.Error("no titles, no error")
	}
}

func TestBluraySound(t *testing.T) {
	status, body := 200, "\x01\x00\xff\xff"
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			w.Write([]byte(`{"token":"t"}`))
		case "/api/bluray/sound":
			asked = r.URL.RawQuery
			w.WriteHeader(status)
			w.Write([]byte(body))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	b := NewBluray(srv.URL, func() string { return "x" })
	spans := [][2]int64{{800*playlistSpan + 2580500, 800*playlistSpan + 2700000}}
	pcm, err := b.Sound("/media/a b.iso", spans, 300, 8000)
	if err != nil || len(pcm) != 2 || pcm[0] != 1 || pcm[1] != -1 {
		t.Errorf("sound %v, %v", pcm, err)
	}
	if asked != "path=%2Fmedia%2Fa+b.iso&playlist=800&at=2580.500&seconds=300.0&rate=8000" {
		t.Errorf("asked %s", asked)
	}
	var away *ports.Unavailable
	status, body = 404, `{"message":"nothing there"}`
	if _, err := b.Sound("/a", spans, 300, 8000); err == nil || errors.As(err, &away) {
		t.Errorf("a title with no sound: %v", err)
	}
	body = `{"message":"not found"}` // a player without this call
	if _, err := b.Sound("/a", spans, 300, 8000); !errors.As(err, &away) {
		t.Errorf("an older player: %v", err)
	}
}
