package domain

import (
	"regexp"
	"strconv"
	"streamiso/internal/compat"
)

// SearchTerms is what to search TMDB for. A manual query may name the year and season too:
// "Will & Grace (2017) S01 D2". A film on several discs is searched without its "Disc 2".
// DiscSeason and AutoTitle are what an automatic lookup searches for, so enrichAll can tell when
// to look the disc up again. rec holds the user's edits of the disc.
type SearchTerms struct {
	Title      string
	Year       any
	Season     any
	TVYear     any
	DiscSeason any
	AutoTitle  string
}

func NewSearchTerms(d *Disc, query string, rec map[string]any) SearchTerms {
	series, season := DiscSeason(d, rec)
	discSeasonNo := season
	var autoTitle string
	if season != nil {
		autoTitle = series
	} else {
		t := d.Title
		if compat.Truthy(rec["title"]) {
			t = compat.Str(rec["title"])
		}
		autoTitle = FilmName(t)
	}
	var year any
	if d.Year != "" {
		year = d.Year
	}
	if query != "" { // "Will & Grace (2017)": the year picks the film or series of that year
		if m := yearInParensRE.FindStringSubmatch(query); m != nil {
			year = m[1]
		} else {
			year = nil
		}
		if q := compat.Strip(compat.CollapseSpace(yearParensRE.ReplaceAllString(query, " "))); q != "" {
			query = q
		}
		if name, s, ok := ParseSeason(query); ok {
			query, season = name, s
		} else {
			query = FilmName(query)
		}
	}
	t := SearchTerms{Title: query, Year: year, Season: season, DiscSeason: discSeasonNo, AutoTitle: autoTitle}
	if query == "" {
		t.Title = autoTitle
		t.TVYear = compat.FirstTruthy(rec["year"], year)
		if !compat.Truthy(year) && rec["year"] == nil {
			t.TVYear = nil
		}
	} else {
		t.TVYear = year
	}
	return t
}

// SeasonLast writes a season said as "6th season" or "6ª temporada", or before the name, the way ParseSeason reads
// it: "6ª temporada Simpsons" is "Simpsons season 6".
func SeasonLast(query string) string {
	for _, re := range []*regexp.Regexp{seasonAfterRE, seasonFirstRE} {
		m := re.FindStringSubmatchIndex(query)
		if m == nil {
			continue
		}
		before, after := joinRE.ReplaceAllString(query[:m[0]], ""), joinRE.ReplaceAllString(query[m[1]:], "")
		season := " season " + query[m[2]:m[3]]
		if before != "" {
			return compat.Strip(before + season + " " + after)
		}
		if name, disc, ok := ParseFilmDisc(after); ok {
			return name + season + " disc " + strconv.Itoa(disc)
		}
		if after != "" {
			return after + season
		}
	}
	return query
}

// LooseYear splits a year with no parentheses from a query, "Dracula 1992": the rest and the year, or "" twice.
func LooseYear(query string) (string, string) {
	m := looseYearRE.FindStringSubmatchIndex(query)
	if m == nil {
		return "", ""
	}
	rest := compat.Strip(compat.CollapseSpace(query[:m[2]] + " " + query[m[3]:]))
	if rest == "" {
		return "", ""
	}
	return rest, query[m[2]:m[3]]
}

var (
	seasonAfterRE  = regexp.MustCompile(`(?i)\b0*(\d{1,2})\s*(?:ª|º|a|o|st|nd|rd|th)?\s+(?:season|temporada)(?:\s+(?:of|de|da|do|dos|das)\b)?`)
	seasonFirstRE  = regexp.MustCompile(`(?i)^\s*(?:season|temporada)\s*0*(\d{1,2})\b(?:\s+(?:of|de|da|do|dos|das)\b)?`)
	joinRE         = regexp.MustCompile(`^[\s\-–:,]+|[\s\-–:,]+$`)
	looseYearRE    = regexp.MustCompile(`(?:^|\s)((?:19|20)\d{2})(?:\s|$)`)
	yearInParensRE = regexp.MustCompile(`\(((?:19|20)\d{2})\)`)
	yearParensRE   = regexp.MustCompile(`\((?:19|20)\d{2}\)`)
)
