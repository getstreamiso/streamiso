// Package lrclib finds songs' lyrics on LRCLIB (free, no key), timed line by line when someone timed them. It
// implements ports.LyricsSource. LRCLIB asks clients to name themselves in the User-Agent.
// https://lrclib.net/docs
package lrclib

import (
	"errors"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"streamiso/internal/adapters/httpx"
	"streamiso/internal/compat"
	"streamiso/internal/config"
	"streamiso/internal/ports"
)

type Client struct{ URL string } // "https://lrclib.net"

func (c *Client) get(path string, q url.Values) (any, error) {
	body, err := httpx.Get(c.URL+path+"?"+q.Encode(), map[string]string{
		"User-Agent": "StreamISO/" + config.Version + " (https://github.com/getstreamiso/streamiso)"}, 15*time.Second, 2<<20)
	if err != nil {
		return nil, err
	}
	return compat.DecodeJSON(body)
}

func notFound(err error) bool {
	var h *ports.HTTPError
	return errors.As(err, &h) && h.Code == 404
}

// Lyrics are a song's, from its exact record (artist, title, album and length within 2 seconds), else the best of a
// search by artist and title whose length is within 3 seconds; the timed ones first. Nil when there are none.
func (c *Client) Lyrics(artist, title, album string, seconds float64) (*ports.Lyrics, error) {
	if title == "" {
		return nil, nil
	}
	q := url.Values{"track_name": {title}, "artist_name": {artist}}
	if album != "" {
		q.Set("album_name", album)
	}
	if seconds > 0 {
		q.Set("duration", strconv.Itoa(int(math.Round(seconds))))
	}
	v, err := c.get("/api/get", q)
	if err == nil {
		if rec, _ := v.(map[string]any); rec != nil {
			if l := lyricsOf(rec); l != nil {
				return l, nil
			}
		}
	} else if !notFound(err) {
		return nil, err
	}
	v, err = c.get("/api/search", url.Values{"track_name": {title}, "artist_name": {artist}})
	if err != nil {
		return nil, err
	}
	list, _ := v.([]any)
	var best *ports.Lyrics
	for _, x := range list {
		rec, _ := x.(map[string]any)
		if rec == nil {
			continue
		}
		if d, ok := compat.ToFloat(rec["duration"]); seconds > 0 && (!ok || math.Abs(d-seconds) > 3) {
			continue
		}
		l := lyricsOf(rec)
		if l == nil {
			continue
		}
		if best == nil || len(best.Synced) == 0 && len(l.Synced) > 0 {
			best = l
		}
		if len(best.Synced) > 0 {
			break
		}
	}
	return best, nil
}

// lyricsOf reads one of LRCLIB's records; nil when it has no lyrics (nor says the song is instrumental).
func lyricsOf(rec map[string]any) *ports.Lyrics {
	instrumental, _ := rec["instrumental"].(bool)
	plain := strings.TrimSpace(compat.StrOr(rec["plainLyrics"], ""))
	synced := ParseLRC(compat.StrOr(rec["syncedLyrics"], ""))
	if plain == "" && len(synced) == 0 && !instrumental {
		return nil
	}
	if plain == "" && len(synced) > 0 {
		lines := make([]string, len(synced))
		for i, l := range synced {
			lines[i] = l.Text
		}
		plain = strings.Join(lines, "\n")
	}
	return &ports.Lyrics{Plain: plain, Synced: synced, Instrumental: instrumental}
}

var stampRE = regexp.MustCompile(`^\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)

// ParseLRC reads timed lyrics ("[01:02.34] a line"; a line may carry several times), in time order. The tags
// that are not times ([ar:...], [offset:...]) are left out.
func ParseLRC(text string) []ports.LyricLine {
	var out []ports.LyricLine
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		line := strings.TrimSpace(raw)
		var times []float64
		for {
			m := stampRE.FindStringSubmatch(line)
			if m == nil {
				break
			}
			min, _ := strconv.Atoi(m[1])
			sec, _ := strconv.Atoi(m[2])
			t := float64(min*60 + sec)
			if m[3] != "" {
				frac, _ := strconv.Atoi(m[3])
				t += float64(frac) / math.Pow(10, float64(len(m[3])))
			}
			times = append(times, t)
			line = strings.TrimSpace(line[len(m[0]):])
		}
		for _, t := range times {
			out = append(out, ports.LyricLine{Time: math.Round(t*100) / 100, Text: line})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time < out[j].Time })
	return out
}
