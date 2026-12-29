package characters

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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
		t.Fatal("a film with no id known is not asked for")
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

func TestTVDBFilm(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			w.Write([]byte(`{"data": {"token": "tok"}}`))
		case "/search/remoteid/tt0046183", "/search/remoteid/10693":
			w.Write([]byte(`{"data": [{"series": {"id": 5}}, {"movie": {"id": 238, "name": "Peter Pan"}}]}`))
		case "/search/remoteid/77":
			w.Write([]byte(`{"data": [{"movie": {"id": 238}}]}`))
		case "/search/remoteid/tt1":
			w.Write([]byte(`{"data": null}`))
		case "/movies/238/extended":
			w.Write([]byte(`{"data": {"remoteIds": [{"id": "77", "sourceName": "Official Website"}, {"id": "10693", "sourceName": "TheMovieDB.com"}],
				"characters": [
				{"id": 1, "name": "Peter Pan (voice)", "image": "/peter.jpg", "sort": 1, "peopleType": "Actor"},
				{"id": 2, "name": "Mermaid (Voice, uncredited)", "image": "/mermaid.jpg", "sort": 2, "peopleType": "Actor"},
				{"id": 3, "name": "Wendy (Darling)", "image": "/wendy.jpg", "sort": 3, "peopleType": "Actor"},
				{"id": 4, "name": "", "image": "/director.jpg", "peopleType": "Director"}]}}`))
		default:
			t.Errorf("asked %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	tv := &TVDB{API: srv.URL, Artwork: "https://art", Key: func() string { return "k" }, PIN: func() string { return "" }}
	all := "1=Peter Pan,2=Mermaid,3=Wendy (Darling)"
	for _, c := range []struct{ imdb, tmdb, want string }{
		{"tt0046183", "10693", all}, {"", "10693", all},
		{"", "77", ""}, // the same number on another site
		{"tt1", "10693", ""},
	} {
		got, err := tv.Characters(ports.TitleRef{Kind: "movie", IMDBID: c.imdb, TMDBID: c.tmdb})
		if err != nil || keys(got) != c.want {
			t.Errorf("%+v: %v %v", c, keys(got), err)
		}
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

func TestFanartArt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "fk" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/movies/679":
			w.Write([]byte(`{"name": "Aliens", "tmdb_id": "679",
				"movielogo": [{"url": "https://assets.fanart.tv/old.png", "lang": "en", "likes": "9"}],
				"hdmovielogo": [{"url": "https://assets.fanart.tv/hd1.png", "lang": "en", "likes": "1"},
					{"url": "https://assets.fanart.tv/hd2.png", "lang": "pt", "likes": "5"}],
				"moviebackground": [{"url": "https://assets.fanart.tv/bg.jpg", "lang": "00", "likes": "2"},
					{"url": "not an address", "lang": "", "likes": "8"}]}`))
		case "/tv/71663":
			w.Write([]byte(`{"name": "The Simpsons", "hdtvlogo": [{"url": "https://assets.fanart.tv/s.png", "lang": "en", "likes": "3"}],
				"showbackground": [{"url": "https://assets.fanart.tv/sbg.jpg", "lang": "", "likes": "1"}]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	f := &Fanart{API: srv.URL, Key: func() string { return "fk" }}
	logos, backs, err := f.Art(ports.TitleRef{Kind: "movie", TMDBID: "679"})
	urls := func(l []ports.ArtImage) (s []string) {
		for _, a := range l {
			s = append(s, a.URL+"|"+a.Lang)
		}
		return s
	}
	if err != nil || strings.Join(urls(logos), ",") != "https://assets.fanart.tv/hd2.png|pt,https://assets.fanart.tv/hd1.png|en,https://assets.fanart.tv/old.png|en" {
		t.Fatalf("a film's logos, HD first and the most liked first: %v %v", urls(logos), err)
	}
	if strings.Join(urls(backs), ",") != "https://assets.fanart.tv/bg.jpg|" {
		t.Errorf("a film's backdrops: %v", urls(backs))
	}
	logos, backs, err = f.Art(ports.TitleRef{Kind: "tv", TMDBID: "456", TVDBID: "71663"})
	if err != nil || len(logos) != 1 || len(backs) != 1 {
		t.Errorf("a series, by its TVDB id: %v %v %v", logos, backs, err)
	}
	if l, b, err := f.Art(ports.TitleRef{Kind: "tv", TMDBID: "456"}); l != nil || b != nil || err != nil {
		t.Errorf("a series without its TVDB id: %v %v %v", l, b, err)
	}
	if l, b, err := f.Art(ports.TitleRef{Kind: "movie", TMDBID: "1"}); l != nil || b != nil || err != nil {
		t.Errorf("none: %v %v %v", l, b, err)
	}
}

func TestTVDBSeriesAndSeasons(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+"?"+r.URL.RawQuery)
		switch r.URL.Path {
		case "/login":
			w.Write([]byte(`{"data": {"token": "tok"}}`))
		case "/series/78874/extended":
			w.Write([]byte(`{"data": {"averageRuntime": 44}}`))
		case "/series/78874/translations/pt":
			w.Write([]byte(`{"data": {"overview": "  Uma nave de contrabandistas.  "}}`))
		case "/series/1/translations/eng":
			w.Write([]byte(`{"data": {"overview": "Only in English."}}`))
		case "/series/1/extended":
			w.Write([]byte(`{"data": {}}`))
		case "/series/78874/episodes/dvd/pt":
			w.Write([]byte(`{"data": {"episodes": [
				{"number": 1, "seasonNumber": 1, "name": "Serenity", "overview": "O piloto.", "runtime": 86},
				{"number": 2, "seasonNumber": 1, "name": null, "overview": null},
				{"number": 1, "seasonNumber": 0, "name": "Special"}]}}`))
		case "/series/78874/episodes/dvd/eng":
			w.Write([]byte(`{"data": {"episodes": [{"number": 1, "seasonNumber": 1, "name": "Serenity", "overview": "The pilot."},
				{"number": 2, "seasonNumber": 1, "name": "The Train Job", "overview": "A heist."}]}}`))
		case "/series/78874/episodes/default/pt":
			w.Write([]byte(`{"data": {"episodes": [{"number": 1, "seasonNumber": 1, "name": "O Roubo do Trem", "overview": "Um assalto."}]}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	tv := &TVDB{API: srv.URL, Key: func() string { return "k" }, PIN: func() string { return "" }}
	info, err := tv.Series("78874", "pt-BR")
	if err != nil || info == nil || info.Overview != "Uma nave de contrabandistas." || !info.InLanguage || info.Runtime != 44 {
		t.Fatalf("pt-BR is TVDB's pt: %+v %v", info, err)
	}
	if info, err := tv.Series("1", "pt-BR"); err != nil || info.Overview != "Only in English." || info.InLanguage {
		t.Errorf("English when there is no translation: %+v %v", info, err)
	}
	eps, err := tv.Season("78874", 1, "dvd", "pt-BR")
	if err != nil || len(eps) != 2 || eps[0] != (ports.SeasonEpisode{N: 1, Name: "Serenity", Overview: "O piloto.", Runtime: 86}) ||
		eps[1].Name != "The Train Job" || eps[1].Overview != "A heist." {
		t.Fatalf("the DVD order, English where untranslated: %+v %v", eps, err)
	}
	if eps, _ := tv.Season("78874", 1, "aired", "pt-BR"); len(eps) != 1 || eps[0].Name != "O Roubo do Trem" {
		t.Errorf("as aired: %+v", eps)
	}
	if eps, err := tv.Season("../x", 1, "dvd", "en-US"); eps != nil || err != nil {
		t.Errorf("not an id: %v %v", eps, err)
	}
	if eps, err := tv.Season("78874", 1, "absolute", "en-US"); eps != nil || err != nil {
		t.Errorf("not an order: %v %v", eps, err)
	}
}

func TestImagesOnlyFromTheServices(t *testing.T) {
	im := &Images{}
	for addr, want := range map[string]bool{
		"https://image.tmdb.org/t/p/w500/a.jpg": true, "https://s4.anilist.co/a.png": true,
		"https://artworks.thetvdb.com/a.jpg": true, "https://assets.fanart.tv/a.png": true,
		"http://assets.fanart.tv/a.png": false, "https://192.168.0.1/a.png": false, "https://evilfanart.tv/a.png": false,
		"https://fanart.tv.example.com/a.png": false, "https://assets.fanart.tv:8443/a.png": false,
	} {
		u, _ := url.Parse(addr)
		if im.allowed(u) != want {
			t.Errorf("%s: %v", addr, !want)
		}
	}
}
