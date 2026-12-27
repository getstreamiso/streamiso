package app

// Mixes and radios of the CDs: a queue of tracks, played as a playlist (see Queue), made from what the details
// found on MusicBrainz (the albums' genres, from its tags) and the CDs' artists and years. A mix plays the tracks of
// an artist, a genre or a decade, shuffled. A radio starts there and widens: between its own tracks come those of
// the other CDs that share its genres, the closer in genres and years the likelier.

import (
	"math/rand"
	"sort"
	"strconv"
	"strings"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// mixTracks is how many tracks a mix or a radio queues at most.
const mixTracks = 150

var errBadMix = fail(400, "bad_mix", "A mix is by artist, genre, year or all, with its value")
var errEmptyMix = fail(404, "empty_mix", "No CD of the library has that")

// mixCD is a CD as a mix sees it: its tracks, artist, genres and year as the user sees them.
type mixCD struct {
	d      *domain.Disc
	artist string // nameKey of its artist
	tags   map[string]bool
	year   int
}

// decade reads a year or a decade: "1997" is that year, "1990s" the ten from 1990. ok false for anything else.
func decade(value string) (from, to int, ok bool) {
	v := strings.TrimSpace(value)
	ten := strings.HasSuffix(v, "s")
	n, err := strconv.Atoi(strings.TrimSuffix(v, "s"))
	if err != nil || n < 1000 || n > 2999 || ten && n%10 != 0 {
		return 0, 0, false
	}
	if ten {
		return n, n + 9, true
	}
	return n, n, true
}

// mixName is what the player shows of a mix, in the user's language.
func mixName(by, value string, radio bool, lang string) string {
	pt := strings.HasPrefix(lang, "pt")
	shown := value
	if by == "year" && strings.HasSuffix(value, "s") {
		if pt {
			shown = "Anos " + strings.TrimSuffix(value, "s")
		}
	}
	if by == "all" {
		shown = map[bool]string{true: "Todos os CDs", false: "All CDs"}[pt]
	}
	switch {
	case radio && pt:
		return "Rádio: " + shown
	case radio:
		return "Radio: " + shown
	}
	return "Mix: " + shown
}

// Mix makes a mix (radio false) or a radio of the CDs a user may see, by "artist" (the name on the CDs, and the
// tracks that name another CD's track), "genre" (a tag, as the library shows it), "year" ("1997", "1990s") or
// "all". extra are more genres of the seed (an artist's own, from MusicBrainz) for a radio to widen to.
func (l *Library) Mix(u *domain.User, by, value string, radio bool, extra []string, rnd *rand.Rand) (*Queue, error) {
	value = strings.TrimSpace(value)
	var from, to int
	switch by {
	case "artist", "genre":
		if value == "" {
			return nil, errBadMix
		}
	case "year":
		var ok bool
		if from, to, ok = decade(value); !ok {
			return nil, errBadMix
		}
	case "all":
	default:
		return nil, errBadMix
	}
	lib := l.lib.Load()
	own := l.own(u.ID)
	var cds []mixCD
	for _, d := range l.catalog.Current() {
		if d.Kind != "cd" || len(d.Tracks) == 0 || !l.Visible(u, d) {
			continue
		}
		v := l.DiscView(d, lib, u.ID, own)
		c := mixCD{d: d, artist: nameKey(compat.Str(v["artist"])), tags: map[string]bool{}}
		list, _ := v["genres"].([]any)
		for _, g := range list {
			c.tags[compat.Str(g)] = true
		}
		c.year, _ = strconv.Atoi(compat.Slice(compat.Str(compat.FirstTruthy("", v["year"])), 4))
		cds = append(cds, c)
	}
	sort.Slice(cds, func(i, j int) bool { return cds[i].d.ID < cds[j].d.ID }) // the same order every time, for rnd

	want := nameKey(value)
	isSeed := func(c mixCD) bool {
		switch by {
		case "artist":
			return c.artist == want
		case "genre":
			return c.tags[value]
		case "year":
			return c.year >= from && c.year <= to
		}
		return true
	}
	var seed, others []mixCD
	var seedTracks []QueueItem
	for _, c := range cds {
		if isSeed(c) {
			seed = append(seed, c)
			seedTracks = append(seedTracks, tracksOf(c, nil)...)
			continue
		}
		others = append(others, c)
		if by == "artist" { // a guest's track on another CD: a compilation, a duet
			seedTracks = append(seedTracks, tracksOf(c, func(t domain.Span) bool { return nameKey(t.Artist) == want })...)
		}
	}
	if len(seedTracks) == 0 {
		return nil, errEmptyMix
	}
	rnd.Shuffle(len(seedTracks), func(i, j int) { seedTracks[i], seedTracks[j] = seedTracks[j], seedTracks[i] })
	name := mixName(by, value, radio, u.Lang)
	if !radio || by == "all" {
		if len(seedTracks) > mixTracks {
			seedTracks = seedTracks[:mixTracks]
		}
		return &Queue{Name: name, Items: numbered(seedTracks), Mix: map[string]any{"by": by, "value": value, "radio": false}}, nil
	}

	// A radio: the other CDs that share the seed's genres, weighed by how much they share and how near in years.
	tags := map[string]bool{}
	years := 0
	for _, c := range seed {
		for g := range c.tags {
			tags[g] = true
		}
		years += c.year
	}
	for _, g := range domain.GenreTags(stringsAny(extra), l.metadata.GenreAliases()) {
		tags[compat.Str(g)] = true
	}
	midYear := 0
	if len(seed) > 0 {
		midYear = years / len(seed)
	}
	type scored struct {
		c      mixCD
		weight float64
	}
	var near []scored
	for _, c := range others {
		shared := 0
		for g := range c.tags {
			if tags[g] {
				shared++
			}
		}
		if shared == 0 {
			continue
		}
		w := float64(shared) / float64(len(c.tags)+len(tags)-shared) // how alike their genres are (Jaccard)
		if midYear > 0 && c.year > 0 {
			gap := c.year - midYear
			if gap < 0 {
				gap = -gap
			}
			w *= 1 / (1 + float64(gap)/10) // ten years apart: half as likely
		}
		near = append(near, scored{c, w})
	}
	// the others' tracks, drawn one by one: a CD's chance is its weight
	pools := make([][]QueueItem, len(near))
	total := 0.0
	for i, s := range near {
		pools[i] = tracksOf(s.c, nil)
		rnd.Shuffle(len(pools[i]), func(a, b int) { pools[i][a], pools[i][b] = pools[i][b], pools[i][a] })
		total += s.weight
	}
	draw := func() (QueueItem, bool) {
		for total > 1e-9 {
			r := rnd.Float64() * total
			for i, s := range near {
				if len(pools[i]) == 0 {
					continue
				}
				if r -= s.weight; r <= 0 {
					it := pools[i][0]
					pools[i] = pools[i][1:]
					if len(pools[i]) == 0 {
						total -= s.weight
					}
					return it, true
				}
			}
			total = 0 // rounding left nothing to draw
			for i, s := range near {
				if len(pools[i]) > 0 {
					total += s.weight
				}
			}
		}
		return QueueItem{}, false
	}
	// two of the seed's tracks, then one of the others', as long as both last
	var out []QueueItem
	for len(out) < mixTracks && (len(seedTracks) > 0 || total > 1e-9) {
		for k := 0; k < 2 && len(seedTracks) > 0 && len(out) < mixTracks; k++ {
			out = append(out, seedTracks[0])
			seedTracks = seedTracks[1:]
		}
		if it, ok := draw(); ok && len(out) < mixTracks {
			out = append(out, it)
		} else if len(seedTracks) == 0 {
			break
		}
	}
	return &Queue{Name: name, Items: numbered(out), Mix: map[string]any{"by": by, "value": value, "radio": true}}, nil
}

// tracksOf are a CD's tracks as queue items, those keep says (nil: all).
func tracksOf(c mixCD, keep func(domain.Span) bool) []QueueItem {
	var out []QueueItem
	for _, t := range c.d.Tracks {
		if keep == nil || keep(t) {
			out = append(out, QueueItem{PlaylistItem: domain.PlaylistItem{Disc: c.d.ID, Track: int64(t.N)}})
		}
	}
	return out
}

// numbered gives each item its place in the queue.
func numbered(items []QueueItem) []QueueItem {
	for i := range items {
		items[i].Pos = i
	}
	return items
}

func stringsAny(list []string) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = s
	}
	return out
}
