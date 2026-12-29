// Package characters finds the main characters of a film or series, with their pictures, for the avatars' gallery
// (ports.CharacterSource): AniList for anime (no key), TVDB for films and series (a key, and a subscriber's PIN for a key of
// that kind), and fanart.tv's character art for series (a key). fanart.tv also gives the disc page's logos and
// backdrops (ports.ArtSource). It also downloads the pictures (ports.Images).
package characters

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"streamiso/internal/adapters/httpx"
	"streamiso/internal/config"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

const timeout = 20 * time.Second

func headers() map[string]string {
	return map[string]string{"User-Agent": "streamiso/" + config.Version, "Accept": "application/json"}
}

var keyRE = regexp.MustCompile(`^[0-9a-z]{1,40}$`)

// key is a source's id as an avatar's id may hold it, or "".
func key(v any) string {
	var s string
	switch x := v.(type) {
	case string:
		s = x
	case float64:
		s = strconv.FormatInt(int64(x), 10)
	case json.Number:
		s = x.String()
	}
	s = strings.ToLower(s)
	if !keyRE.MatchString(s) {
		return ""
	}
	return s
}

// add appends c when it has a key and a picture, up to the most a title gives.
func add(out []ports.Character, c ports.Character) []ports.Character {
	if c.Key == "" || c.Image == "" || len(out) >= domain.MaxAvatarsPerTitle {
		return out
	}
	for _, x := range out {
		if x.Key == c.Key {
			return out
		}
	}
	return append(out, c)
}

func notFound(err error) bool {
	var h *ports.HTTPError
	return errors.As(err, &h) && h.Code == 404
}

// ---------------------------------------------------------------------------------- AniList (anime)

// AniList asks AniList's GraphQL API for an anime's main characters. It needs no key.
type AniList struct {
	API string // https://graphql.anilist.co
}

func (a *AniList) Name() string { return "anilist" }
func (a *AniList) Ready() bool  { return a.API != "" }

const anilistQuery = `query ($search: String) {
  Media(search: $search, type: ANIME) {
    characters(role: MAIN, sort: [ROLE, RELEVANCE, ID], perPage: 25) {
      nodes { id name { full } image { large } }
    }
  }
}`

// Characters searches by the English title, then by the original one.
func (a *AniList) Characters(t ports.TitleRef) ([]ports.Character, error) {
	for _, title := range []string{t.Title, t.OriginalTitle} {
		if strings.TrimSpace(title) == "" {
			continue
		}
		out, err := a.search(title)
		if err != nil || len(out) > 0 {
			return out, err
		}
	}
	return nil, nil
}

func (a *AniList) search(title string) ([]ports.Character, error) {
	body, _ := json.Marshal(map[string]any{"query": anilistQuery, "variables": map[string]any{"search": title}})
	data, err := httpx.Post(a.API, body, headers(), timeout, 1<<20)
	if notFound(err) {
		return nil, nil // nothing found by that title
	}
	if err != nil {
		return nil, err
	}
	var r struct {
		Data struct {
			Media *struct {
				Characters struct {
					Nodes []struct {
						ID   any `json:"id"`
						Name struct {
							Full string `json:"full"`
						} `json:"name"`
						Image struct {
							Large string `json:"large"`
						} `json:"image"`
					} `json:"nodes"`
				} `json:"characters"`
			} `json:"Media"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	if r.Data.Media == nil {
		return nil, nil
	}
	var out []ports.Character
	for _, n := range r.Data.Media.Characters.Nodes {
		if strings.Contains(n.Image.Large, "/default.") {
			continue // AniList's picture for a character it has none of
		}
		out = add(out, ports.Character{Key: key(n.ID), Name: n.Name.Full, Image: n.Image.Large})
	}
	return out, nil
}

// ---------------------------------------------------------------------------------- TVDB (films and series)

// TVDB asks TheTVDB's API (v4) for a film's or series' characters: the regular cast's, featured first.
type TVDB struct {
	API     string // https://api4.thetvdb.com/v4
	Artwork string // https://artworks.thetvdb.com, for pictures given by their path
	Key     func() string
	PIN     func() string // a subscriber's PIN, for the keys that need one; "" for none

	mu       sync.Mutex
	token    string
	tokenFor string // the key and PIN the token was given for
}

func (t *TVDB) Name() string { return "tvdb" }
func (t *TVDB) Ready() bool  { return t.Key() != "" }

func (t *TVDB) login() (string, error) {
	creds := t.Key() + "\x00" + t.PIN()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.token != "" && t.tokenFor == creds {
		return t.token, nil
	}
	in := map[string]string{"apikey": t.Key()}
	if p := t.PIN(); p != "" {
		in["pin"] = p
	}
	body, _ := json.Marshal(in)
	data, err := httpx.Post(t.API+"/login", body, headers(), timeout, 1<<16)
	if err != nil {
		return "", fmt.Errorf("TVDB login: %w", err)
	}
	var r struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &r); err != nil || r.Data.Token == "" {
		return "", errors.New("TVDB login: no token")
	}
	t.token, t.tokenFor = r.Data.Token, creds
	return t.token, nil
}

// get calls the API with the login, logging in again once when the token expired. It gives nil for a 404.
func (t *TVDB) get(path string) ([]byte, error) {
	for try := 0; ; try++ {
		token, err := t.login()
		if err != nil {
			return nil, err
		}
		h := headers()
		h["Authorization"] = "Bearer " + token
		data, err := httpx.Get(t.API+path, h, timeout, 8<<20)
		var he *ports.HTTPError
		if errors.As(err, &he) && he.Code == 401 && try == 0 {
			t.mu.Lock()
			if t.token == token { // expired: log in again once, unless another call just did
				t.token = ""
			}
			t.mu.Unlock()
			continue
		}
		if notFound(err) {
			return nil, nil
		}
		return data, err
	}
}

var imdbRE = regexp.MustCompile(`^tt[0-9]+$`)

// voiceRE is what TVDB writes after some characters' names: "Mr. Smee (voice)", "Mermaid (voice, uncredited)".
var voiceRE = regexp.MustCompile(`(?i)\s*\((voice|uncredited)[^()]*\)\s*$`)

// film is TVDB's id of a film (TMDB does not give it), found by its IMDb id, else by its TMDB id; "" when TVDB does
// not have it. The TMDB id is only a number, which may be another film's on another site: check tells that the film's
// own page has to say it.
func (t *TVDB) film(ref ports.TitleRef) (id string, check bool, err error) {
	remote := ref.IMDBID
	if !imdbRE.MatchString(remote) {
		if remote, check = ref.TMDBID, true; remote == "" {
			return "", false, nil
		}
	}
	data, err := t.get("/search/remoteid/" + url.PathEscape(remote))
	if data == nil || err != nil {
		return "", false, err
	}
	var r struct {
		Data []struct {
			Movie *struct {
				ID any `json:"id"`
			} `json:"movie"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return "", false, err
	}
	for _, x := range r.Data {
		if x.Movie != nil {
			return key(x.Movie.ID), check, nil
		}
	}
	return "", false, nil
}

func (t *TVDB) Characters(ref ports.TitleRef) ([]ports.Character, error) {
	path, check := "/series/"+url.PathEscape(ref.TVDBID), false
	if ref.Kind == "movie" {
		id, c, err := t.film(ref)
		if id == "" || err != nil {
			return nil, err
		}
		path, check = "/movies/"+id, c
	} else if ref.Kind != "tv" || ref.TVDBID == "" {
		return nil, nil
	}
	data, err := t.get(path + "/extended?short=false")
	if data == nil || err != nil {
		return nil, err
	}
	var r struct {
		Data struct {
			Characters []struct {
				ID         any    `json:"id"`
				Name       string `json:"name"`
				Image      string `json:"image"`
				IsFeatured bool   `json:"isFeatured"`
				Sort       int    `json:"sort"`
				PeopleType string `json:"peopleType"`
				Person     string `json:"personName"`
			} `json:"characters"`
			RemoteIDs []struct {
				ID     string `json:"id"`
				Source string `json:"sourceName"`
			} `json:"remoteIds"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	if check {
		same := false
		for _, x := range r.Data.RemoteIDs {
			same = same || x.ID == ref.TMDBID && strings.HasPrefix(x.Source, "TheMovieDB")
		}
		if !same {
			return nil, nil // another film
		}
	}
	cast := r.Data.Characters[:0]
	for _, c := range r.Data.Characters {
		if c.PeopleType == "Actor" { // the regular cast; guest stars and crew are left out
			cast = append(cast, c)
		}
	}
	sort.SliceStable(cast, func(i, j int) bool {
		if cast[i].IsFeatured != cast[j].IsFeatured {
			return cast[i].IsFeatured
		}
		return cast[i].Sort < cast[j].Sort
	})
	var out []ports.Character
	for _, c := range cast {
		img := c.Image
		if strings.HasPrefix(img, "/") {
			img = t.Artwork + img
		}
		if !strings.HasPrefix(img, "http") {
			continue
		}
		out = add(out, ports.Character{Key: key(c.ID), Name: voiceRE.ReplaceAllString(c.Name, ""), Image: img, Actor: c.Person})
	}
	return out, nil
}

// ---------------------------------------------------------------------------------- fanart.tv (series)

// Fanart asks fanart.tv for a series' character art: cut-out pictures of its characters, with no names, the most
// liked first.
type Fanart struct {
	API string // https://webservice.fanart.tv/v3
	Key func() string
}

func (f *Fanart) Name() string { return "fanart" }
func (f *Fanart) Ready() bool  { return f.Key() != "" }

// fanartMost is how many of a series' character art pictures are taken: they are often of the same characters.
const fanartMost = 4

func (f *Fanart) Characters(ref ports.TitleRef) ([]ports.Character, error) {
	if ref.Kind != "tv" || ref.TVDBID == "" {
		return nil, nil
	}
	data, err := httpx.Get(f.API+"/tv/"+url.PathEscape(ref.TVDBID)+"?api_key="+url.QueryEscape(f.Key()), headers(), timeout, 4<<20)
	if notFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r struct {
		Art []struct {
			ID    any    `json:"id"`
			URL   string `json:"url"`
			Likes string `json:"likes"`
		} `json:"characterart"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	likes := func(i int) int { n, _ := strconv.Atoi(r.Art[i].Likes); return n }
	idx := make([]int, len(r.Art))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return likes(idx[a]) > likes(idx[b]) })
	var out []ports.Character
	for _, i := range idx {
		if len(out) >= fanartMost {
			break
		}
		out = add(out, ports.Character{Key: key(r.Art[i].ID), Image: r.Art[i].URL})
	}
	return out, nil
}

// ---------------------------------------------------------------------------------- the pictures

// Images downloads the pictures (JPEG or PNG), up to 5 MB each, over HTTPS only (or the test servers' HTTP).
type Images struct {
	AllowHTTP bool // any host too: for the tests
}

// imageHosts are where the services the pictures come from keep them. Only these are asked: an address in a service's
// answer could name another machine of the home network.
var imageHosts = []string{"tmdb.org", "anilist.co", "thetvdb.com", "fanart.tv"}

func (im *Images) allowed(u *url.URL) bool {
	if im.AllowHTTP {
		return u.Scheme == "http" || u.Scheme == "https"
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range imageHosts {
		if u.Scheme == "https" && u.Port() == "" && (host == h || strings.HasSuffix(host, "."+h)) {
			return true
		}
	}
	return false
}

func (im *Images) Fetch(rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !im.allowed(u) {
		return nil, errors.New("not a picture's address: " + rawURL)
	}
	data, err := httpx.GetFrom(im.allowed, rawURL, map[string]string{"User-Agent": "streamiso/" + config.Version}, timeout, 5<<20)
	if err != nil {
		return nil, err
	}
	if ext := domain.SniffImage(data); len(data) > 5<<20 || (ext != ".jpg" && ext != ".png") { // kept as one of those
		return nil, errors.New("not a picture: " + rawURL)
	}
	return data, nil
}

// Art gives a film's or a series' logos and backdrops on fanart.tv (a film by its TMDB id, a series by its TVDB
// id), the HD logos before the others and the most liked first within each.
func (f *Fanart) Art(ref ports.TitleRef) (logos, backdrops []ports.ArtImage, err error) {
	path, logoKeys, backKeys := "/movies/"+url.PathEscape(ref.TMDBID), []string{"hdmovielogo", "movielogo"}, []string{"moviebackground"}
	if ref.Kind == "tv" {
		if ref.TVDBID == "" {
			return nil, nil, nil
		}
		path, logoKeys, backKeys = "/tv/"+url.PathEscape(ref.TVDBID), []string{"hdtvlogo", "clearlogo"}, []string{"showbackground"}
	} else if ref.TMDBID == "" {
		return nil, nil, nil
	}
	data, err := httpx.Get(f.API+path+"?api_key="+url.QueryEscape(f.Key()), headers(), timeout, 4<<20)
	if notFound(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	// The answer also has strings (the name, the ids): only the lists asked for are read.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, nil, err
	}
	pick := func(keys []string) []ports.ArtImage {
		var out []ports.ArtImage
		for _, k := range keys {
			var list []struct {
				URL   string `json:"url"`
				Lang  string `json:"lang"`
				Likes string `json:"likes"`
			}
			_ = json.Unmarshal(raw[k], &list) // missing or not a list: none
			var group []ports.ArtImage
			for _, a := range list {
				if rest, ok := strings.CutPrefix(a.URL, "http://"); ok {
					a.URL = "https://" + rest // the old ones; the site has them there too
				}
				if !strings.HasPrefix(a.URL, "https://") {
					continue
				}
				likes, _ := strconv.Atoi(a.Likes)
				lang := strings.ToLower(a.Lang)
				if lang == "00" {
					lang = ""
				}
				group = append(group, ports.ArtImage{URL: a.URL, Lang: lang, Likes: likes})
			}
			sort.SliceStable(group, func(i, j int) bool { return group[i].Likes > group[j].Likes })
			out = append(out, group...)
		}
		return out
	}
	return pick(logoKeys), pick(backKeys), nil
}
