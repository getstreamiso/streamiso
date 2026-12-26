package domain

import "slices"

// SourceOrder is the order the data sources are asked in, for each kind of data, as Jellyfin's libraries have it:
// the first source in a list that has a value gives it, the next fill in what it lacks. A source left out of a list
// is not asked for that kind. TMDB finds the films and series (the others are asked by the ids it gives), so it
// stays in Details.
type SourceOrder struct {
	Details    []string `json:"details"`    // a series' synopsis and runtime: "tmdb", "tvdb"
	Episodes   []string `json:"episodes"`   // a season's episodes: "tmdb", "tvdb"
	Logos      []string `json:"logos"`      // "fanart", "tmdb"
	Backdrops  []string `json:"backdrops"`  // "tmdb", "fanart"
	Characters []string `json:"characters"` // the avatars of cartoons: "anilist" (anime only), "tvdb", "fanart"
}

// SourceChoices are the sources each list of SourceOrder may hold, in their default order.
var SourceChoices = map[string][]string{
	"details":    {"tmdb", "tvdb"},
	"episodes":   {"tmdb", "tvdb"},
	"logos":      {"fanart", "tmdb"},
	"backdrops":  {"tmdb", "fanart"},
	"characters": {"anilist", "tvdb", "fanart"},
}

// TVDBEpisodeOrders are the orders TVDB's episodes can come in: as aired on TV, or as on the DVDs (which box
// sets often follow when it differs).
var TVDBEpisodeOrders = []string{"aired", "dvd"}

func DefaultSourceOrder() SourceOrder {
	c := SourceChoices
	return SourceOrder{Details: slices.Clone(c["details"]), Episodes: slices.Clone(c["episodes"]),
		Logos: slices.Clone(c["logos"]), Backdrops: slices.Clone(c["backdrops"]), Characters: slices.Clone(c["characters"])}
}

// lists are the order's lists by their JSON names.
func (o *SourceOrder) lists() map[string]*[]string {
	return map[string]*[]string{"details": &o.Details, "episodes": &o.Episodes, "logos": &o.Logos,
		"backdrops": &o.Backdrops, "characters": &o.Characters}
}

func (o SourceOrder) Copy() SourceOrder {
	c := o
	for name, l := range c.lists() {
		*l = slices.Clone(*o.lists()[name])
	}
	return c
}

// clean checks each list: known sources of that kind, each once; TMDB in Details. nil lists are empty ones.
func (o *SourceOrder) clean() error {
	for name, l := range o.lists() {
		if *l == nil {
			*l = []string{}
		}
		seen := map[string]bool{}
		for _, s := range *l {
			if !slices.Contains(SourceChoices[name], s) || seen[s] {
				return badSetting("source_order", name+": not a source of it, or twice: "+s)
			}
			seen[s] = true
		}
	}
	if !slices.Contains(o.Details, "tmdb") {
		return badSetting("source_order", "details: TMDB finds the titles, so it stays")
	}
	return nil
}

// Before tells whether a comes before b in list (a source missing from it comes after any there).
func Before(list []string, a, b string) bool {
	i, j := slices.Index(list, a), slices.Index(list, b)
	if i < 0 {
		return false
	}
	return j < 0 || i < j
}
