package characters

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"streamiso/internal/ports"
)

func keys(list []ports.Character) string {
	var out []string
	for _, c := range list {
		out = append(out, c.Key+"="+c.Name)
	}
	return strings.Join(out, ",")
}

func TestAniList(t *testing.T) {
	var searched []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Query     string
			Variables map[string]string
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &in); err != nil || !strings.Contains(in.Query, "role: MAIN") {
			t.Errorf("query %s", body)
		}
		searched = append(searched, in.Variables["search"])
		if in.Variables["search"] != "ドラゴンボールZ" {
			w.WriteHeader(404) // AniList's answer to a title it does not know
			w.Write([]byte(`{"errors": [{"message": "Not Found."}], "data": {"Media": null}}`))
			return
		}
		w.Write([]byte(`{"data": {"Media": {"characters": {"nodes": [
			{"id": 246, "name": {"full": "Goku"}, "image": {"large": "https://s4.anilist.co/c/246.png"}},
			{"id": 9, "name": {"full": "Nobody"}, "image": {"large": "https://s4.anilist.co/default.jpg"}},
			{"id": 247, "name": {"full": "Vegeta"}, "image": {"large": "https://s4.anilist.co/c/247.png"}}]}}}}`))
	}))
	defer srv.Close()
	a := &AniList{API: srv.URL}
	got, err := a.Characters(ports.TitleRef{Kind: "tv", Title: "Dragon Ball Z", OriginalTitle: "ドラゴンボールZ"})
	if err != nil || keys(got) != "246=Goku,247=Vegeta" {
		t.Fatalf("%v %v", keys(got), err)
	}
	if strings.Join(searched, "|") != "Dragon Ball Z|ドラゴンボールZ" {
		t.Errorf("searched %v", searched)
	}
}

func TestTVDB(t *testing.T) {
	logins, gets := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/login":
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"apikey":"k"`) || !strings.Contains(string(body), `"pin":"1234"`) {
				t.Errorf("login %s", body)
			}
			logins++
			w.Write([]byte(`{"status": "success", "data": {"token": "tok` + string(rune('0'+logins)) + `"}}`))
		case r.URL.Path == "/series/71663/extended":
			gets++
			if gets == 1 {
				w.WriteHeader(401) // the token expired: logged in again
				return
			}
			if r.Header.Get("Authorization") != "Bearer tok2" {
				t.Errorf("auth %q", r.Header.Get("Authorization"))
			}
			w.Write([]byte(`{"data": {"characters": [
				{"id": 3, "name": "Lisa Simpson", "image": "/banners/lisa.jpg", "isFeatured": false, "sort": 1, "peopleType": "Actor"},
				{"id": 1, "name": "Homer Simpson", "image": "https://artworks.thetvdb.com/homer.jpg", "isFeatured": true, "sort": 3, "peopleType": "Actor"},
				{"id": 4, "name": "A guest", "image": "/banners/guest.jpg", "isFeatured": true, "peopleType": "Guest Star"},
				{"id": 5, "name": "No picture", "image": "", "isFeatured": true, "peopleType": "Actor"},
				{"id": 2, "name": "Marge Simpson", "image": "/banners/marge.jpg", "isFeatured": true, "sort": 2, "peopleType": "Actor"}]}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	tv := &TVDB{API: srv.URL, Artwork: "https://art", Key: func() string { return "k" }, PIN: func() string { return "1234" }}
	if c, err := tv.Characters(ports.TitleRef{Kind: "movie", TVDBID: "1"}); c != nil || err != nil || logins != 0 {
		t.Fatal("a film is not asked for")
	}
	got, err := tv.Characters(ports.TitleRef{Kind: "tv", TVDBID: "71663"})
	if err != nil || keys(got) != "2=Marge Simpson,1=Homer Simpson,3=Lisa Simpson" {
		t.Fatalf("%v %v", keys(got), err)
	}
	if got[0].Image != "https://art/banners/marge.jpg" || logins != 2 {
		t.Errorf("picture %q, %d logins", got[0].Image, logins)
	}
	if c, err := tv.Characters(ports.TitleRef{Kind: "tv", TVDBID: "999"}); c != nil || err != nil {
		t.Errorf("unknown series: %v %v", c, err)
	}
}

func TestFanart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/71663" || r.URL.Query().Get("api_key") != "fk" {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte(`{"characterart": [
			{"id": "10", "url": "https://assets.fanart.tv/a.png", "likes": "1"},
			{"id": "11", "url": "https://assets.fanart.tv/b.png", "likes": "7"},
			{"id": "12", "url": "https://assets.fanart.tv/c.png", "likes": "3"},
			{"id": "13", "url": "https://assets.fanart.tv/d.png", "likes": "0"},
			{"id": "14", "url": "https://assets.fanart.tv/e.png", "likes": "2"}]}`))
	}))
	defer srv.Close()
	f := &Fanart{API: srv.URL, Key: func() string { return "fk" }}
	got, err := f.Characters(ports.TitleRef{Kind: "tv", TVDBID: "71663"})
	if err != nil || keys(got) != "11=,12=,14=,10=" {
		t.Fatalf("the most liked 4: %v %v", keys(got), err)
	}
	if c, err := f.Characters(ports.TitleRef{Kind: "tv", TVDBID: "1"}); c != nil || err != nil {
		t.Errorf("none: %v %v", c, err)
	}
}

func TestImages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a.png" {
			w.Write([]byte("\x89PNG\r\n\x1a\n..."))
			return
		}
		w.Write([]byte("<html>not a picture</html>"))
	}))
	defer srv.Close()
	if _, err := (&Images{}).Fetch(srv.URL + "/a.png"); err == nil {
		t.Error("plain HTTP taken")
	}
	im := &Images{AllowHTTP: true}
	if data, err := im.Fetch(srv.URL + "/a.png"); err != nil || len(data) == 0 {
		t.Errorf("a picture: %v", err)
	}
	if _, err := im.Fetch(srv.URL + "/page"); err == nil {
		t.Error("a page taken as a picture")
	}
	if _, err := im.Fetch("file:///etc/passwd"); err == nil {
		t.Error("a file taken")
	}
}
