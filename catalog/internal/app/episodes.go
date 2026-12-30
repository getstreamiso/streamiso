package app

// A series disc's episodes: its titles that look like episodes (see domain.DVDLayout.EpisodeTitles), numbered in
// order from the episodes of the season's discs before it (checked against the season's count on TMDB, see fromSeasonBefore), and named from the season's episodes on TMDB. The user
// can number a title by hand, or take it out (Library.SetEpisodes).

import (
	"sort"
	"strconv"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// seasonAndDisc are a disc's season and disc number as DiscView gives them: the edits over what its name says.
func seasonAndDisc(d *domain.Disc, meta, rec map[string]any) (season, disc any) {
	_, season, disc = autoParts(d, meta)
	if v, ok := rec["season"]; ok && v != nil {
		season = v
	}
	if v, ok := rec["disc"]; ok && v != nil {
		disc = v
	}
	return season, disc
}

func sameNumber(a, b any) bool {
	return compat.IsInt(a) && compat.IsInt(b) && compat.Int(a) == compat.Int(b)
}

// typicalRuntime is the middle runtime of a season's episodes on TMDB, in seconds; 0 when TMDB does not say.
func typicalRuntime(episodes []map[string]any) float64 {
	var list []float64
	for _, e := range episodes {
		if f, ok := compat.ToFloat(e["runtime"]); ok && f > 0 {
			list = append(list, f*60)
		}
	}
	if len(list) == 0 {
		return 0
	}
	sort.Float64s(list)
	return list[len(list)/2]
}

// episodeNumbers numbers a disc's episode titles: from first, in order (those before 1 are the season before's, and get
// none), then as the user numbered them (by hand: title -> episode, 0 for not an episode).
func episodeNumbers(titles []int, first int, byHand map[string]any) map[int]int {
	out := map[int]int{}
	for i, n := range titles {
		if first+i > 0 {
			out[n] = first + i
		}
	}
	for k, v := range byHand {
		n, err := strconv.Atoi(k)
		if err != nil {
			continue
		}
		if e := int(compat.Int(v)); e > 0 {
			out[n] = e
		} else {
			delete(out, n)
		}
	}
	return out
}

// seasonCounts are how many episodes each disc of a season has, by the disc's number.
func (l *Library) seasonCounts(series, season any, typical float64, lib map[string]any) map[int]int {
	counts := map[int]int{}
	for _, o := range l.catalog.Current() {
		if o.Kind != "dvd" {
			continue
		}
		om := l.meta.Read(o.ID)
		if om["tmdb_kind"] != "tv" || !compat.Equal(om["tmdb_id"], series) {
			continue
		}
		rec := libRec(lib, o.FP)
		os, od := seasonAndDisc(o, om, rec)
		if !sameNumber(os, season) || !compatInt(od) || compat.Int(od) < 1 {
			continue
		}
		if ol := l.dvdLayout(o); ol != nil {
			byHand, _ := rec["episodes"].(map[string]any)
			counts[int(compat.Int(od))] = len(episodeNumbers(ol.EpisodeTitles(typical), 1, byHand))
		}
	}
	return counts
}

// whole is how many episodes a season's discs have together; 0 when one of them is missing (1, 2 and 4).
func whole(counts map[int]int) int {
	sum := 0
	for k := 1; k <= len(counts); k++ {
		c, ok := counts[k]
		if !ok {
			return 0
		}
		sum += c
	}
	return sum
}

// fromSeasonBefore is how many episodes at the start of a season's first disc end the season before, as in some box
// sets. The season's episodes on TMDB tell: its discs have more than it has, and the season before's discs lack
// exactly as many. Anything else is no proof, and gives 0.
func (l *Library) fromSeasonBefore(series, season any, typical float64, lib map[string]any, counts map[int]int, official int) int {
	extra := whole(counts) - official
	if official == 0 || extra <= 0 || extra >= counts[1] || !compatInt(season) || compat.Int(season) < 2 {
		return 0
	}
	before := compat.Int(season) - 1
	had := whole(l.seasonCounts(series, before, typical, lib))
	if had == 0 {
		return 0
	}
	for _, o := range l.catalog.Current() {
		om := l.meta.Read(o.ID)
		if om["tmdb_kind"] != "tv" || !compat.Equal(om["tmdb_id"], series) {
			continue
		}
		if os, _ := seasonAndDisc(o, om, libRec(lib, o.FP)); sameNumber(os, before) {
			if n := len(objects(om["episodes"])); n > 0 {
				if n-had == extra {
					return extra
				}
				return 0
			}
		}
	}
	return 0
}

// episodes is what the disc page shows of a series disc's episodes (nil for a film): each episode title with its
// episode's number, name and synopsis; the title that plays them all; the season's episodes (to number a title by
// hand) and whether the user did.
func (l *Library) episodes(d *domain.Disc, layout *domain.DVDLayout, lib map[string]any) map[string]any {
	meta := l.meta.Read(d.ID)
	if meta["tmdb_kind"] != "tv" {
		return nil
	}
	season := objects(meta["episodes"])
	typical := typicalRuntime(season)
	rec := libRec(lib, d.FP)
	seasonN, discN := seasonAndDisc(d, meta, rec)
	titles := layout.EpisodeTitles(typical)

	first := 1
	if compatInt(discN) && compat.Int(discN) >= 1 {
		n := int(compat.Int(discN))
		counts := l.seasonCounts(meta["tmdb_id"], seasonN, typical, lib)
		for k := 1; k < n; k++ {
			if c, ok := counts[k]; ok {
				first += c
			} else {
				first += len(titles) // not in the library: as many as this one
			}
		}
		first -= l.fromSeasonBefore(meta["tmdb_id"], seasonN, typical, lib, counts, len(season))
	}

	byHand, _ := rec["episodes"].(map[string]any)
	numbers := episodeNumbers(titles, first, byHand)
	named := map[int]map[string]any{}
	choices := []any{}
	for _, e := range season { // as tmdbEpisodes keeps them
		named[int(compat.Int(e["n"]))] = e
		choices = append(choices, map[string]any{"n": e["n"], "name": e["name"]})
	}
	list := []any{}
	order := make([]int, 0, len(numbers))
	for n := range numbers {
		order = append(order, n)
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := numbers[order[i]], numbers[order[j]]
		return a < b || (a == b && order[i] < order[j])
	})
	for _, n := range order {
		t := layout.Title(int64(n))
		if t == nil {
			continue
		}
		e := named[numbers[n]]
		list = append(list, map[string]any{"title": n, "episode": numbers[n], "duration": compat.Round2(t.Duration),
			"name": compat.FirstTruthy("", e["name"]), "overview": compat.FirstTruthy("", e["overview"])})
	}
	playAll := layout.PlayAll(titles)
	if _, numbered := numbers[playAll]; numbered {
		playAll = 0
	}
	return map[string]any{"list": list, "play_all": playAll, "season": choices, "by_hand": len(byHand) > 0}
}

func compatInt(v any) bool { return v != nil && compat.IsInt(v) }

// SetEpisodes numbers a series disc's titles by hand: {"titles": {"3": 5, "4": 0}} makes title 3 episode 5 and
// title 4 not an episode; {"titles": {}} goes back to the automatic numbers.
func (l *Library) SetEpisodes(d *domain.Disc, payload map[string]any) error {
	titles, ok := payload["titles"].(map[string]any)
	if !ok {
		return fail(400, "invalid_value", "titles: an object of title numbers to episode numbers")
	}
	clean := map[string]any{}
	for k, v := range titles {
		n, err := strconv.Atoi(k)
		f, isNum := compat.ToFloat(v)
		if err != nil || n < 1 || n > 99 || !compat.IsInt(v) || !isNum || f < 0 || f > 999 {
			return fail(400, "invalid_value", "titles: an object of title numbers to episode numbers")
		}
		clean[strconv.Itoa(n)] = int64(f)
	}
	l.lib.Lock()
	defer l.lib.Unlock()
	lib := l.lib.Load()
	rec := compat.CopyMap(libRec(lib, d.FP))
	if len(clean) > 0 {
		rec["episodes"] = clean
	} else {
		delete(rec, "episodes")
	}
	if len(rec) > 0 {
		lib[d.FP] = rec
	} else {
		delete(lib, d.FP)
	}
	return l.lib.Save(lib)
}
