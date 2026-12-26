package app

import (
	"sort"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// "Because you watched X" rows: the discs a user has not played that share the most genres and people (cast,
// director, creator) with one they played lately. All from the library's own metadata, nothing asked outside.
const (
	becauseRows    = 2  // rows at most, each from another disc played
	becauseSources = 8  // the discs played last looked at for them
	becauseMin     = 4  // discs a row needs to show
	becauseMax     = 15 // discs a row shows at most
	personWeight   = 2  // a person in common counts as much as two genres
)

// becauseDisc is a video disc of the library as the rows see it.
type becauseDisc struct {
	id     string
	group  string // the discs of one thing (a series, a film's discs): never recommended for each other
	genres []string
	people []string // TMDB person ids
	played int64    // when the user last played it (0: never)
	seen   bool     // watched or started: not a recommendation
}

// becauseGroup is what makes two discs the same thing: the TMDB series, or else the title (a film's two discs).
func becauseGroup(view map[string]any) string {
	if s := view["tmdb_series"]; s != nil {
		return "tv:" + compat.Str(s)
	}
	return "title:" + compat.Casefold(compat.Str(view["title"]))
}

// becauseOf is a disc as the rows see it, from its view and metadata.
func becauseOf(view, meta map[string]any, played int64) becauseDisc {
	b := becauseDisc{id: compat.Str(view["id"]), group: becauseGroup(view), played: played,
		seen: played != 0 || compat.Truthy(view["watched"]) || view["resume"] != nil}
	list, _ := view["genres"].([]any)
	for _, g := range list {
		b.genres = append(b.genres, compat.Str(g))
	}
	seen := map[string]bool{}
	for _, p := range objects(meta["people"]) {
		if id := compat.Str(p["id"]); id != "" && !seen[id] {
			seen[id] = true
			b.people = append(b.people, id)
		}
	}
	return b
}

// because picks the rows: [{"from": disc id, "discs": [disc ids]}], the disc played last first. discs are in
// the library's order, which breaks ties.
func because(discs []becauseDisc) []any {
	played := []becauseDisc{}
	for _, d := range discs {
		if d.played != 0 {
			played = append(played, d)
		}
	}
	sort.SliceStable(played, func(i, j int) bool { return played[i].played > played[j].played })
	rows := []any{}
	usedGroup := map[string]bool{}
	shown := map[string]bool{}
	for i, src := range played {
		if len(rows) == becauseRows || i == becauseSources {
			break
		}
		if usedGroup[src.group] {
			continue
		}
		usedGroup[src.group] = true
		genres, people := map[string]bool{}, map[string]bool{}
		for _, g := range src.genres {
			genres[g] = true
		}
		for _, p := range src.people {
			people[p] = true
		}
		type scored struct {
			id           string
			score, order int
		}
		picks := []scored{}
		groups := map[string]bool{} // one disc of each thing: a series' first disc stands for it
		for order, d := range discs {
			if d.seen || d.group == src.group || shown[d.id] || groups[d.group] {
				continue
			}
			score := 0
			for _, g := range d.genres {
				if genres[g] {
					score++
				}
			}
			for _, p := range d.people {
				if people[p] {
					score += personWeight
				}
			}
			if score < 2 { // one genre alone says little: Drama is half the library
				continue
			}
			groups[d.group] = true
			picks = append(picks, scored{d.id, score, order})
		}
		if len(picks) < becauseMin {
			continue
		}
		sort.SliceStable(picks, func(i, j int) bool {
			if picks[i].score != picks[j].score {
				return picks[i].score > picks[j].score
			}
			return picks[i].order < picks[j].order
		})
		if len(picks) > becauseMax {
			picks = picks[:becauseMax]
		}
		ids := []any{}
		for _, p := range picks {
			ids = append(ids, p.id)
			shown[p.id] = true
		}
		rows = append(rows, map[string]any{"from": src.id, "discs": ids})
	}
	return rows
}

// Because are the user's "Because you watched" rows (see because), from the discs Discs gave them.
func (l *Library) Because(u *domain.User, views []map[string]any) []any {
	if l.resume == nil {
		return []any{}
	}
	played := l.resume.Played(u.ID)
	if len(played) == 0 {
		return []any{}
	}
	byID := map[string]*domain.Disc{}
	for _, d := range l.catalog.Get(false).Values() {
		byID[d.ID] = d
	}
	discs := []becauseDisc{}
	for _, v := range views {
		d := byID[compat.Str(v["id"])]
		if d == nil || d.Kind == "cd" {
			continue
		}
		discs = append(discs, becauseOf(v, l.meta.Read(d.ID), played[d.FP]))
	}
	return because(discs)
}
