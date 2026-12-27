package lrclib

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseLRC(t *testing.T) {
	l := ParseLRC("[ar:Queen]\n[00:12.50] Is this the real life?\r\n[00:15.2][01:15.20]Is this just fantasy?\n[00:20.123]\n")
	want := []struct {
		t    float64
		text string
	}{{12.5, "Is this the real life?"}, {15.2, "Is this just fantasy?"}, {20.12, ""}, {75.2, "Is this just fantasy?"}}
	if len(l) != len(want) {
		t.Fatalf("lines %+v", l)
	}
	for i, w := range want {
		if l[i].Time != w.t || l[i].Text != w.text {
			t.Errorf("line %d: %+v, want %v", i, l[i], w)
		}
	}
}

func TestLyricsExactThenSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/api/get" && q.Get("track_name") == "Song" && q.Get("duration") == "200":
			w.Write([]byte(`{"plainLyrics":"la la","syncedLyrics":"[00:01.00]la la","instrumental":false}`))
		case r.URL.Path == "/api/get":
			http.NotFound(w, r)
		case r.URL.Path == "/api/search":
			w.Write([]byte(`[{"duration":500,"plainLyrics":"far off"},{"duration":181,"plainLyrics":"plain one"},
				{"duration":179,"plainLyrics":"","syncedLyrics":"[00:02.00]timed one"}]`))
		}
	}))
	defer srv.Close()
	c := &Client{URL: srv.URL}
	l, err := c.Lyrics("Artist", "Song", "Album", 199.6)
	if err != nil || l == nil || len(l.Synced) != 1 || l.Plain != "la la" {
		t.Fatalf("exact %+v %v", l, err)
	}
	l, err = c.Lyrics("Artist", "Other", "Album", 180)
	if err != nil || l == nil || l.Plain != "timed one" || len(l.Synced) != 1 {
		t.Fatalf("search %+v %v", l, err)
	}
	if l, _ := c.Lyrics("Artist", "Other", "", 300); l != nil {
		t.Fatalf("a length too far %+v", l)
	}
}
