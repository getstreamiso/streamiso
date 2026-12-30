package app

// The disc after another, and the title that ends a DVD: what plays the next disc by itself when one ends.

import (
	"sort"
	"strings"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// discPlace is where a disc sits in its series or film: the TMDB match it shares with the others, its season (0
// for a film) and its disc number (0 when it has none).
type discPlace struct {
	match         string
	season, disc  int64
	hasDiscNumber bool
}

func (l *Library) placeOf(d *domain.Disc, lib map[string]any) (discPlace, bool) {
	if d.Kind != "dvd" {
		return discPlace{}, false
	}
	meta := l.meta.Read(d.ID)
	season, disc := seasonAndDisc(d, meta, libRec(lib, d.FP))
	// the TMDB match, else (no TMDB key, or not found) the name, as the library groups a season's discs
	p := discPlace{match: compat.Str(meta["tmdb_kind"]) + ":" + compat.Str(meta["tmdb_id"])}
	if compat.Str(meta["tmdb_id"]) == "" {
		name, _, _ := autoParts(d, meta)
		if name = strings.ToLower(strings.TrimSpace(name)); name == "" {
			return discPlace{}, false
		}
		p.match = "name:" + name
	}
	if compatInt(season) {
		p.season = compat.Int(season)
	}
	if compatInt(disc) {
		p.disc, p.hasDiscNumber = compat.Int(disc), true
	}
	return p, true
}

// NextDisc is the disc that follows d: the next disc of its season (or film), else the first disc of the next
// season; nil when there is none. Only a disc in one of d's libraries counts.
func (l *Library) NextDisc(d *domain.Disc) *domain.Disc {
	lib := l.lib.Load()
	here, ok := l.placeOf(d, lib)
	if !ok || (!here.hasDiscNumber && here.season == 0) {
		return nil
	}
	type candidate struct {
		d *domain.Disc
		p discPlace
	}
	var list []candidate
	for _, o := range l.catalog.Current() {
		if o.ID == d.ID || !shareLibrary(o, d) {
			continue
		}
		if p, ok := l.placeOf(o, lib); ok && p.match == here.match {
			list = append(list, candidate{o, p})
		}
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i].p, list[j].p
		return a.season < b.season || (a.season == b.season && a.disc < b.disc)
	})
	if here.hasDiscNumber {
		for _, c := range list {
			if c.p.season == here.season && c.p.disc == here.disc+1 {
				return c.d
			}
		}
	}
	if here.season > 0 {
		for _, c := range list {
			if c.p.season == here.season+1 && (!c.p.hasDiscNumber || c.p.disc <= 1) {
				return c.d
			}
		}
	}
	return nil
}

func shareLibrary(a, b *domain.Disc) bool {
	for _, x := range a.Libraries {
		for _, y := range b.Libraries {
			if x == y {
				return true
			}
		}
	}
	return false
}

// episodeParts are a series disc's episode titles in the order of their episodes, and the title that plays them
// all (0: none); none for a film, or a disc whose IFO files cannot be read.
func (l *Library) episodeParts(d *domain.Disc, layout *domain.DVDLayout) (titles []int64, playAll int64) {
	if eps := l.episodes(d, layout, l.lib.Load()); eps != nil {
		list, _ := eps["list"].([]any)
		for _, x := range list {
			e, _ := x.(map[string]any)
			titles = append(titles, compat.Int(e["title"]))
		}
		if len(titles) > 0 {
			return titles, compat.Int(eps["play_all"])
		}
	}
	// a series disc TMDB did not match (by its name's season): its titles of about an episode's length
	if _, season, _ := autoParts(d, l.meta.Read(d.ID)); season != nil {
		if found := layout.EpisodeTitles(0); len(found) > 1 {
			for _, n := range found {
				titles = append(titles, int64(n))
			}
			return titles, int64(layout.PlayAll(found))
		}
	}
	return nil, 0
}

// LastPart are the DVD titles that end a disc: the one with its last episode (and the title that plays them all),
// else its main title; nil when its IFO files cannot be read.
func (l *Library) LastPart(d *domain.Disc) map[int64]bool {
	layout := l.dvdLayout(d)
	if layout == nil {
		return nil
	}
	out := map[int64]bool{}
	defer func() { // the disc's own menu may play a repeat of it
		for _, t := range layout.Titles {
			if first := layout.RepeatOf(t.N); first != t.N && out[int64(first)] {
				out[int64(t.N)] = true
			}
		}
	}()
	if titles, all := l.episodeParts(d, layout); len(titles) > 0 {
		out[titles[len(titles)-1]] = true
		if all > 0 {
			out[all] = true
		}
		return out
	}
	if main := layout.MainTitle(); main > 0 {
		out[int64(main)] = true
	}
	return out
}

// FirstPart is the DVD title a disc opened by itself starts at, past its menu: its first episode, else its main
// title; 0 (the menu) when its IFO files cannot be read.
func (l *Library) FirstPart(d *domain.Disc) int64 {
	layout := l.dvdLayout(d)
	if layout == nil {
		return 0
	}
	if titles, _ := l.episodeParts(d, layout); len(titles) > 0 {
		return titles[0]
	}
	return int64(layout.MainTitle())
}
