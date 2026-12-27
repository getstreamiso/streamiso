package musicbrainz

// Artists, and the Wikidata entries of artists and albums, for the artist and album pages (ports.ArtistDB).

import (
	"errors"
	"net/url"
	"strings"
	"time"

	"streamiso/internal/compat"
	"streamiso/internal/ports"
)

// lookup asks MusicBrainz for one entity ("artist/<id>?inc=..."); nil when it has none.
func (c *Client) lookup(path string) (map[string]any, error) {
	body, err := c.get(c.URL+"/"+path, 15*time.Second, 0)
	if err != nil {
		var h *ports.HTTPError
		if errors.As(err, &h) && (h.Code == 404 || h.Code == 400) {
			return nil, nil
		}
		return nil, err
	}
	v, err := compat.DecodeJSON(body)
	if err != nil {
		return nil, err
	}
	m, _ := v.(map[string]any)
	return m, nil
}

// wikidataOf is the Wikidata id (Q...) among an entity's links, or "".
func wikidataOf(e map[string]any) string {
	rels, _ := e["relations"].([]any)
	for _, r := range rels {
		rm, _ := r.(map[string]any)
		if rm == nil || rm["type"] != "wikidata" {
			continue
		}
		u, _ := rm["url"].(map[string]any)
		res := compat.StrOr(u["resource"], "")
		if i := strings.LastIndex(res, "/"); i >= 0 && strings.HasPrefix(res[i+1:], "Q") {
			return res[i+1:]
		}
	}
	return ""
}

// topTags are an entity's most voted genres (else tags), at most three, in title case.
func topTags(e map[string]any) []string {
	out := []string{}
	for _, key := range []string{"genres", "tags"} {
		list, _ := e[key].([]any)
		type tag struct {
			name  string
			count float64
		}
		var ts []tag
		for _, t := range list {
			if tm, ok := t.(map[string]any); ok {
				n, _ := compat.ToFloat(tm["count"])
				if name := compat.StrOr(tm["name"], ""); name != "" && n > 0 {
					ts = append(ts, tag{name, n})
				}
			}
		}
		for i := 0; i < len(ts); i++ { // a few items: a plain sort by votes
			for j := i + 1; j < len(ts); j++ {
				if ts[j].count > ts[i].count {
					ts[i], ts[j] = ts[j], ts[i]
				}
			}
		}
		for _, t := range ts {
			if len(out) == 3 {
				break
			}
			out = append(out, compat.Title(t.name))
		}
		if len(out) > 0 {
			break
		}
	}
	return out
}

// Artist gives an artist by its id; nil when MusicBrainz has none.
func (c *Client) Artist(mbid string) (*ports.ArtistInfo, error) {
	if !mbidRE.MatchString(mbid) {
		return nil, nil
	}
	a, err := c.lookup("artist/" + mbid + "?inc=url-rels+tags+genres&fmt=json")
	if err != nil || a == nil {
		return nil, err
	}
	span, _ := a["life-span"].(map[string]any)
	area, _ := a["area"].(map[string]any)
	begin, _ := a["begin-area"].(map[string]any)
	ended, _ := span["ended"].(bool)
	return &ports.ArtistInfo{MBID: mbid, Name: compat.StrOr(a["name"], ""), Type: compat.StrOr(a["type"], ""),
		Area: compat.StrOr(area["name"], ""), BeginArea: compat.StrOr(begin["name"], ""),
		Begin: compat.StrOr(span["begin"], ""), End: compat.StrOr(span["end"], ""), Ended: ended,
		Disambiguation: compat.StrOr(a["disambiguation"], ""), Genres: topTags(a), Wikidata: wikidataOf(a)}, nil
}

// FindArtist is the id of the artist of that name (an exact match of the name or one of its aliases, the best
// scored), or "".
func (c *Client) FindArtist(name string) (string, error) {
	want := Norm(name)
	if want == "" {
		return "", nil
	}
	u := c.URL + "/artist/?query=" + url.QueryEscape("artist:"+lucene(name)) + "&fmt=json&limit=5"
	body, err := c.get(u, 15*time.Second, 0)
	if err != nil {
		return "", err
	}
	v, err := compat.DecodeJSON(body)
	if err != nil {
		return "", err
	}
	data, _ := v.(map[string]any)
	list, _ := data["artists"].([]any)
	for _, x := range list {
		a, _ := x.(map[string]any)
		if a == nil {
			continue
		}
		if score, _ := compat.ToFloat(a["score"]); int(score) < mbMinScore {
			continue
		}
		names := []string{compat.StrOr(a["name"], ""), compat.StrOr(a["sort-name"], "")}
		aliases, _ := a["aliases"].([]any)
		for _, al := range aliases {
			if am, ok := al.(map[string]any); ok {
				names = append(names, compat.StrOr(am["name"], ""))
			}
		}
		for _, n := range names {
			if Norm(n) == want {
				return compat.StrOr(a["id"], ""), nil
			}
		}
	}
	return "", nil
}

// AlbumInfo is what the album page adds of an album (a release group): its artists and its Wikidata id. Nil when
// MusicBrainz has no such album.
func (c *Client) AlbumInfo(mbid string) (*ports.AlbumInfo, error) {
	if !mbidRE.MatchString(mbid) {
		return nil, nil
	}
	rg, err := c.lookup("release-group/" + mbid + "?inc=url-rels+artist-credits&fmt=json")
	if err != nil || rg == nil {
		return nil, err
	}
	return &ports.AlbumInfo{Artists: artistRefs(rg), Wikidata: wikidataOf(rg)}, nil
}

func artistRefs(rg map[string]any) []ports.ArtistRef {
	var out []ports.ArtistRef
	credits, _ := rg["artist-credit"].([]any)
	for _, x := range credits {
		cm, _ := x.(map[string]any)
		a, _ := cm["artist"].(map[string]any)
		if id := compat.StrOr(a["id"], ""); mbidRE.MatchString(id) {
			out = append(out, ports.ArtistRef{MBID: id, Name: compat.StrOr(compat.FirstTruthy(nil, cm["name"], a["name"]), "")})
		}
	}
	return out
}
