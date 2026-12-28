package app

// Metadata: covers and details from TMDB for DVDs (needs a key) and from MusicBrainz for CDs, the genre
// names in the TMDB language, and the lookups of new discs in the background. With their keys, TVDB gives a
// series' synopsis and episodes (as aired or as on the DVDs), fanart.tv the disc page's logos and backdrops, and
// OMDb its IMDb, Rotten Tomatoes and Metacritic ratings. The settings' source order says which source comes first
// for each kind of data.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

const fallbackLanguage = "en-US"

type MetadataConfig struct {
	TMDBKey      string // DVDs are only looked up with a key
	TMDBLanguage string
	MBContact    string // MusicBrainz refuses most searches of a program that gives no contact

	Order            domain.SourceOrder
	TVDBEpisodeOrder string // "aired" or "dvd"
}

type Metadata struct {
	cfg     func() MetadataConfig // read on each use: the settings screen changes it
	movies  ports.MovieDB
	music   ports.MusicDB
	meta    ports.Metadata
	lib     ports.Library
	covers  ports.Covers
	catalog *Catalog

	art     ports.ArtSource    // nil, or not Ready: TMDB's logos and backdrops alone
	ratings ports.RatingSource // nil, or not Ready: no ratings but TMDB's
	series  ports.SeriesSource // nil, or not Ready: TMDB's series details and episodes alone
	images  ports.Images       // downloads fanart.tv's pictures

	genreMu    sync.Mutex
	genreCache map[string]map[string]string

	aliasMu      sync.Mutex
	aliasLoaded  bool
	genreAliasDB map[string]string

	enrichSem chan struct{} // one lookup at a time, background or asked for
}

func NewMetadata(cfg func() MetadataConfig, movies ports.MovieDB, music ports.MusicDB, meta ports.Metadata,
	lib ports.Library, covers ports.Covers, catalog *Catalog) *Metadata {
	return &Metadata{cfg: cfg, movies: movies, music: music, meta: meta, lib: lib, covers: covers, catalog: catalog,
		genreCache: map[string]map[string]string{}, genreAliasDB: map[string]string{}, enrichSem: make(chan struct{}, 1)}
}

// UseExtras adds fanart.tv's logos and backdrops, OMDb's ratings and TVDB's series details and episodes to the
// details. Details fetched with other sources ready, or another source order, are fetched again in the background
// (see EnrichAll), so a key or an order set later reaches every disc.
func (m *Metadata) UseExtras(art ports.ArtSource, ratings ports.RatingSource, series ports.SeriesSource, images ports.Images) {
	m.art, m.ratings, m.series, m.images = art, ratings, series, images
}

func (m *Metadata) artReady() bool     { return m.art != nil && m.art.Ready() }
func (m *Metadata) ratingsReady() bool { return m.ratings != nil && m.ratings.Ready() }
func (m *Metadata) seriesReady() bool  { return m.series != nil && m.series.Ready() }

// sourcesSig sums up what the details depend on besides TMDB: the sources ready now and the order they are asked
// in ("fanart+omdb|tmdb,tvdb|..."). The details keep it, and are fetched again when it changes.
func (m *Metadata) sourcesSig() string {
	var on []string
	for _, s := range []struct {
		name  string
		ready bool
	}{{"tvdb", m.seriesReady()}, {"fanart", m.artReady()}, {"omdb", m.ratingsReady()}} {
		if s.ready {
			on = append(on, s.name)
		}
	}
	c := m.cfg()
	o := c.Order
	parts := []string{strings.Join(on, "+")}
	for _, l := range [][]string{o.Details, o.Episodes, o.Logos, o.Backdrops} {
		parts = append(parts, strings.Join(l, ","))
	}
	if m.seriesReady() {
		parts = append(parts, c.TVDBEpisodeOrder)
	}
	return strings.Join(parts, "|")
}

// Forget drops what was fetched in the old TMDB language (the genre names), when the settings change it.
func (m *Metadata) Forget() {
	m.genreMu.Lock()
	m.genreCache = map[string]map[string]string{}
	m.genreMu.Unlock()
	m.aliasMu.Lock()
	m.genreAliasDB, m.aliasLoaded = map[string]string{}, false
	m.aliasMu.Unlock()
}

// TMDB tells whether DVDs can be looked up (a TMDB key is set).
func (m *Metadata) TMDB() bool { return m.cfg().TMDBKey != "" }

// MusicBrainz tells whether "Search as" may search for CDs: a contact for MusicBrainz is set.
func (m *Metadata) MusicBrainz() bool { return m.cfg().MBContact != "" }

func lang(l string) [2]string { return [2]string{"language", l} }

// numKey is the text of a JSON number as a map key (TMDB ids).
func numKey(v any) string {
	if f, ok := compat.ToFloat(v); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return compat.Str(v)
}

func isHTTPError(err error) (*ports.HTTPError, bool) {
	var h *ports.HTTPError
	ok := errors.As(err, &h)
	return h, ok
}

// ---------------------------------------------------------------------------------- genres

func (m *Metadata) tmdbGenreMap(kind string) (map[string]string, error) {
	m.genreMu.Lock()
	defer m.genreMu.Unlock()
	if g, ok := m.genreCache[kind]; ok {
		return g, nil
	}
	data, err := m.movies.Get("/genre/"+kind+"/list", lang(m.cfg().TMDBLanguage))
	if err != nil {
		return nil, err
	}
	g := map[string]string{}
	list, _ := data["genres"].([]any)
	for _, item := range list {
		gm, _ := item.(map[string]any)
		id, okID := gm["id"]
		name, okName := gm["name"]
		if !okID || !okName {
			return nil, fmt.Errorf("KeyError")
		}
		g[numKey(id)] = compat.Str(name)
	}
	m.genreCache[kind] = g
	return g, nil
}

// loadGenreAliases fetches the English name of each TMDB genre and its name in the TMDB language
// ("Documentary" and "Documentário"), so the genre tags show one of them. Once, in the background.
func (m *Metadata) loadGenreAliases() error {
	m.aliasMu.Lock()
	done := m.aliasLoaded
	m.aliasMu.Unlock()
	if done || m.cfg().TMDBKey == "" || m.cfg().TMDBLanguage == fallbackLanguage {
		return nil
	}
	aliases := map[string]string{}
	for _, kind := range []string{"movie", "tv"} {
		local, err := m.tmdbGenreMap(kind)
		if err != nil {
			return err
		}
		data, err := m.movies.Get("/genre/"+kind+"/list", lang(fallbackLanguage))
		if err != nil {
			return err
		}
		list, _ := data["genres"].([]any)
		for _, g := range list {
			gm, _ := g.(map[string]any)
			id, okID := gm["id"]
			en, okName := gm["name"]
			if !okID || !okName {
				return fmt.Errorf("KeyError")
			}
			if name, ok := local[numKey(id)]; ok && name != "" && name != compat.Str(en) {
				aliases[compat.Str(en)] = name
			}
		}
	}
	m.aliasMu.Lock()
	for k, v := range aliases {
		m.genreAliasDB[k] = v
	}
	m.aliasLoaded = true
	m.aliasMu.Unlock()
	return nil
}

// GenreAliases maps an English genre name to its name in the TMDB language, for the genre tags.
func (m *Metadata) GenreAliases() map[string]string {
	if m.cfg().TMDBLanguage == fallbackLanguage {
		return map[string]string{}
	}
	out := map[string]string{}
	for k, v := range domain.LocalGenreNames[strings.SplitN(m.cfg().TMDBLanguage, "-", 2)[0]] {
		out[k] = v
	}
	m.aliasMu.Lock()
	for k, v := range m.genreAliasDB {
		out[k] = v
	}
	m.aliasMu.Unlock()
	return out
}

// ---------------------------------------------------------------------------------- TMDB answers

func results(data map[string]any) []map[string]any {
	list, _ := data["results"].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, r := range list {
		if m, ok := r.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func resultNames(r map[string]any) string {
	var parts []string
	for _, k := range []string{"title", "name", "original_title", "original_name"} {
		if compat.Truthy(r[k]) {
			parts = append(parts, compat.Str(r[k]))
		}
	}
	return strings.Join(parts, " ")
}

func resultYear(r map[string]any) string {
	return compat.Slice(compat.Str(compat.FirstTruthy("", r["release_date"], r["first_air_date"])), 4)
}

// SearchTerms is what an automatic lookup of the disc searches for, or a manual one for query.
func (m *Metadata) SearchTerms(d *domain.Disc, query string) domain.SearchTerms {
	rec := libRec(m.lib.Load(), d.FP)
	if season := m.meta.Read(d.ID)["picked_season"]; season != nil && rec["season"] == nil {
		rec = compat.CopyMap(rec)
		rec["season"] = season
	}
	return domain.NewSearchTerms(d, query, rec)
}

// tmdbLookup finds the disc's film or series. year filters films; tvYear only puts first a
// series that started that year (a revival next to the original), since a season disc's year is
// often the season's, not the series'.
func (m *Metadata) tmdbLookup(title string, year any, preferTV bool, tvYear any) (map[string]any, error) {
	kinds := []string{"movie", "tv"}
	if preferTV {
		kinds = []string{"tv", "movie"}
	}
	for _, v := range domain.TitleVariants(title) {
		want := domain.WordSet(v.Query)
		for _, kind := range kinds {
			params := [][2]string{{"query", v.Query}, lang(m.cfg().TMDBLanguage), {"include_adult", "false"}}
			if compat.Truthy(year) && kind == "movie" {
				params = append(params, [2]string{"year", compat.Str(year)})
			}
			data, err := m.movies.Get("/search/"+kind, params...)
			if err != nil {
				return nil, err
			}
			res := results(data)
			if compat.Truthy(tvYear) && kind == "tv" {
				ty := compat.Str(tvYear)
				sort.SliceStable(res, func(i, j int) bool {
					a := compat.Slice(compat.Str(compat.FirstTruthy("", res[i]["first_air_date"])), 4) != ty
					b := compat.Slice(compat.Str(compat.FirstTruthy("", res[j]["first_air_date"])), 4) != ty
					return !a && b
				})
			}
			for _, r := range res {
				if !compat.Truthy(r["poster_path"]) {
					continue
				}
				if v.Strict && !domain.Subset(want, domain.WordSet(resultNames(r))) {
					continue
				}
				gmap, err := m.tmdbGenreMap(kind)
				if err != nil {
					return nil, err
				}
				id, ok := r["id"]
				if !ok {
					return nil, fmt.Errorf("KeyError: 'id'")
				}
				genres := []any{}
				ids, _ := compat.GetOr(r, "genre_ids", []any{}).([]any)
				for _, gid := range ids {
					if name, ok := gmap[numKey(gid)]; ok {
						genres = append(genres, name)
					}
				}
				return map[string]any{
					"poster_path": r["poster_path"],
					"tmdb_kind":   kind,
					"tmdb_id":     id,
					"overview":    compat.GetOr(r, "overview", ""),
					"tmdb_title":  compat.FirstTruthy("", r["title"], r["name"]),
					"tmdb_year":   resultYear(r),
					"rating":      r["vote_average"],
					"genres":      genres,
					"matched":     v.Query,
				}, nil
			}
		}
	}
	return nil, nil
}

// tmdbOverview is the synopsis in the TMDB language, or else in English: TMDB sends an empty one for
// a language the title has no translation in.
func (m *Metadata) tmdbOverview(kind string, id any, overview any) (any, error) {
	if compat.Truthy(overview) || m.cfg().TMDBLanguage == fallbackLanguage {
		return overview, nil
	}
	data, err := m.movies.Get("/"+kind+"/"+compat.Str(id), lang(fallbackLanguage))
	if err != nil {
		return nil, err
	}
	return compat.FirstTruthy("", data["overview"]), nil
}

// downloadPoster saves a TMDB poster as the disc's downloaded cover. False if TMDB has no such image.
func (m *Metadata) downloadPoster(d *domain.Disc, posterPath string) (bool, error) {
	data, err := m.movies.Image(posterPath, "")
	if err != nil {
		if h, ok := isHTTPError(err); ok { // the details are still worth keeping without the poster
			log.Printf("WARNING: Poster download failed for '%s': HTTP %d", d.Title, h.Code)
			return false, nil
		}
		return false, err
	}
	return true, m.covers.SaveDownloaded(d.ID, data)
}

// lookupDVD looks the disc up on TMDB and stores the synopsis, genres, year and poster. A disc of
// a TV season gets that season's poster.
func (m *Metadata) lookupDVD(d *domain.Disc, query string) (bool, error) {
	terms := m.SearchTerms(d, query)
	hit, err := m.tmdbLookup(terms.Title, terms.Year, terms.Season != nil, terms.TVYear)
	if err != nil {
		return false, err
	}
	if hit == nil {
		return false, m.meta.Store(d.ID, map[string]any{"miss": true, "season_checked": terms.DiscSeason,
			"searched": terms.AutoTitle, "checked": now()})
	}
	// found by the whole name searched for, not by a shorter part of it: the TMDB title can replace it
	_, err = m.storeMatch(d, hit, terms, !domain.IsPartOf(compat.Str(hit["matched"]), terms.Title), true)
	return err == nil, err
}

// storeMatch keeps a film or series found on TMDB as the disc's details (whole: the TMDB title can replace the
// disc's), with its poster as the downloaded cover when cover is set and no image of the user's is next to the
// disc. A disc of a TV season gets that season's poster. It tells whether the poster was saved.
func (m *Metadata) storeMatch(d *domain.Disc, hit map[string]any, terms domain.SearchTerms, whole, cover bool) (bool, error) {
	poster := compat.Str(hit["poster_path"])
	season := terms.Season
	var episodes any // the season's, for the disc page (see Library.episodes)
	if season != nil && hit["tmdb_kind"] == "tv" {
		data, err := m.movies.Get("/tv/"+compat.Str(hit["tmdb_id"])+"/season/"+compat.Str(season), lang(m.cfg().TMDBLanguage))
		if err != nil {
			h, ok := isHTTPError(err)
			if !ok {
				return false, err
			}
			// no such season on TMDB: keep the series poster
			log.Printf("WARNING: No season %s on TMDB for '%s': HTTP %d", compat.Str(season), terms.Title, h.Code)
		} else {
			episodes = tmdbEpisodes(data)
			if year := compat.Slice(compat.StrOr(data["air_date"], ""), 4); year != "" && hit["season_year"] == true {
				hit["tmdb_year"] = year
			}
			if compat.Truthy(data["poster_path"]) {
				poster = compat.Str(data["poster_path"])
				hit["season_poster"] = true
			}
		}
	}
	delete(hit, "season_year")
	got := false
	if cover && d.UserCover == "" && poster != "" {
		var err error
		if got, err = m.downloadPoster(d, poster); err != nil {
			return false, err
		}
	}
	meta := compat.CopyMap(hit)
	if hit["details_v"] == nil { // found by a search: the disc page's extras are in the details
		details, err := m.tmdbDetails(compat.Str(hit["tmdb_kind"]), hit["tmdb_id"])
		if h, ok := isHTTPError(err); ok {
			log.Printf("WARNING: No details on TMDB for '%s': HTTP %d", terms.Title, h.Code)
		} else if err != nil {
			return false, err
		} else {
			for _, k := range extraKeys {
				meta[k] = details[k]
			}
		}
	}
	meta["poster_path"] = poster
	meta["episodes"] = episodes
	meta["episodes_from"] = "tmdb"
	ov, err := m.tmdbOverview(compat.Str(hit["tmdb_kind"]), hit["tmdb_id"], hit["overview"])
	if err != nil {
		return false, err
	}
	meta["overview"] = ov
	// TMDB has none in its language: English's, if any
	meta["overview_fallback"] = compat.Truthy(hit["overview_fallback"]) || !compat.Truthy(hit["overview"])
	meta["language"] = m.cfg().TMDBLanguage // the details are fetched again when it changes (see EnrichAll)
	meta["whole"] = whole
	meta["season"] = season                   // the season whose posters the poster picker shows first
	meta["season_checked"] = terms.DiscSeason // redone when the season changes (see EnrichAll)
	meta["searched"] = terms.AutoTitle
	meta["checked"] = now()
	m.otherSources(meta)
	m.saveArt(d, meta)
	return got, m.meta.Store(d.ID, meta)
}

// tmdbCandidates lists the TMDB films and series with a poster that the search terms find (from
// the first query of TitleVariants that finds any), series first for a season disc.
func (m *Metadata) tmdbCandidates(terms domain.SearchTerms) ([]any, error) {
	out, err := m.tmdbSearch(terms, "")
	if name, year := domain.LooseYear(terms.Title); err == nil && len(out) == 0 && year != "" {
		// no title holds that number ("Blade Runner 2049"): it is a year, "Dracula 1992"
		terms.Title, terms.Year = name, year
		if out, err = m.tmdbSearch(terms, year); err == nil && len(out) == 0 {
			terms.Year = nil
			out, err = m.tmdbSearch(terms, "")
		}
	}
	return out, err
}

// tmdbSearch is tmdbCandidates with the title as it is; tvYear filters the series, "" for any year.
func (m *Metadata) tmdbSearch(terms domain.SearchTerms, tvYear string) ([]any, error) {
	out := []any{}
	seen := map[string]bool{}
	kinds := []string{"movie", "tv"}
	if terms.Season != nil {
		kinds = []string{"tv", "movie"}
	}
	for _, v := range domain.TitleVariants(terms.Title) {
		want := domain.WordSet(v.Query)
		for _, kind := range kinds {
			params := [][2]string{{"query", v.Query}, lang(m.cfg().TMDBLanguage), {"include_adult", "false"}}
			if compat.Truthy(terms.Year) && kind == "movie" {
				params = append(params, [2]string{"year", compat.Str(terms.Year)})
			}
			if tvYear != "" && kind == "tv" {
				params = append(params, [2]string{"first_air_date_year", tvYear})
			}
			data, err := m.movies.Get("/search/"+kind, params...)
			if err != nil {
				return nil, err
			}
			for _, r := range results(data) {
				if !compat.Truthy(r["poster_path"]) {
					continue
				}
				id, ok := r["id"]
				if !ok {
					return nil, fmt.Errorf("KeyError: 'id'")
				}
				key := kind + ":" + numKey(id)
				if seen[key] || (v.Strict && !domain.Subset(want, domain.WordSet(resultNames(r)))) {
					continue
				}
				seen[key] = true
				out = append(out, map[string]any{
					"tmdb_kind":   kind,
					"tmdb_id":     id,
					"title":       compat.FirstTruthy("", r["title"], r["name"]),
					"year":        resultYear(r),
					"poster_path": r["poster_path"],
					"overview":    compat.GetOr(r, "overview", ""),
				})
			}
		}
		if len(out) > 0 {
			break
		}
	}
	if len(out) > 24 {
		out = out[:24]
	}
	return out, nil
}

// seasonsFrom is how many of the series found are asked for the season searched for.
const seasonsFrom = 3

// withSeasons puts before the matches the season that the search names ("Simpsons Season 6"), of the first series
// that have it: the match of the series, with "season" and the season's own year, poster and overview.
func (m *Metadata) withSeasons(matches []any, season int) ([]any, error) {
	out := []any{}
	asked := 0
	for _, x := range matches {
		s, _ := x.(map[string]any)
		if s["tmdb_kind"] != "tv" {
			continue
		}
		if asked++; asked > seasonsFrom {
			break
		}
		data, err := m.movies.Get("/tv/"+compat.Str(s["tmdb_id"])+"/season/"+compat.Str(season), lang(m.cfg().TMDBLanguage))
		if _, ok := isHTTPError(err); ok {
			continue // the series has no such season
		} else if err != nil {
			return nil, err
		}
		one := compat.CopyMap(s)
		one["season"] = season
		if year := compat.Slice(compat.StrOr(data["air_date"], ""), 4); year != "" {
			one["year"] = year
		}
		one["poster_path"] = compat.FirstTruthy(s["poster_path"], data["poster_path"])
		one["overview"] = compat.FirstTruthy(s["overview"], data["overview"])
		out = append(out, one)
	}
	return append(out, matches...), nil
}

// tmdbPosters lists every poster TMDB holds for a film or series (the season's first, for a
// season disc), in any language: those in the catalog's language first, then English, then
// without text.
func (m *Metadata) tmdbPosters(kind string, id any, season any) ([]any, error) {
	const none = "\x00none"
	order := []string{}
	for _, l := range []string{strings.SplitN(m.cfg().TMDBLanguage, "-", 2)[0], "en", none} {
		dup := false
		for _, o := range order {
			dup = dup || o == l
		}
		if !dup {
			order = append(order, l)
		}
	}
	rank := func(p map[string]any) int {
		l := none
		if v, ok := p["iso_639_1"]; ok && v != nil {
			l = compat.Str(v)
		}
		for i, o := range order {
			if o == l {
				return i
			}
		}
		return len(order)
	}
	sources := []string{"/" + kind + "/" + compat.Str(id) + "/images"}
	if kind == "tv" && season != nil {
		sources = append([]string{"/tv/" + compat.Str(id) + "/season/" + compat.Str(season) + "/images"}, sources...)
	}
	paths := []any{}
	have := map[string]bool{}
	for _, src := range sources {
		data, err := m.movies.Get(src) // no language asked: TMDB sends them all
		if err != nil {
			if h, ok := isHTTPError(err); ok { // e.g. no such season on TMDB
				log.Printf("WARNING: No posters at TMDB %s: HTTP %d", src, h.Code)
				continue
			}
			return nil, err
		}
		list, _ := data["posters"].([]any)
		posters := make([]map[string]any, 0, len(list))
		for _, p := range list {
			if pm, ok := p.(map[string]any); ok {
				posters = append(posters, pm)
			}
		}
		// stable, so TMDB's own order (by votes) stays within each language
		sort.SliceStable(posters, func(i, j int) bool { return rank(posters[i]) < rank(posters[j]) })
		var add []string
		for _, p := range posters {
			if compat.Truthy(p["file_path"]) {
				fp := compat.Str(p["file_path"])
				if !have[fp] { // only the paths of earlier sources count as seen
					add = append(add, fp)
				}
			}
		}
		for _, fp := range add {
			paths = append(paths, fp)
			have[fp] = true
		}
	}
	if len(paths) > 80 {
		paths = paths[:80]
	}
	return paths, nil
}

// detailsVersion marks the details that hold the disc page's extras (backdrop, logo, trailer, age rating, runtime,
// tagline, the IMDb id and the other sources' ratings and pictures, a film's collection): older ones are fetched again
// in the background.
const detailsVersion = 6

// extraKeys are the details tmdbDetails adds to what a search finds.
var extraKeys = []string{"backdrop_path", "logo_path", "trailer", "age_rating", "runtime", "tagline", "people", "details_v",
	"imdb_id", "tvdb_id", "ratings", "fanart_logo", "fanart_backdrop", "collection"}

// tmdbDetails gives the details lookupDVD keeps, for a film or series picked by hand, with the disc page's
// extras: its backdrop, its logo and trailer in the TMDB language (or English), its age rating in the country of
// the TMDB language (or the United States), its runtime and its tagline.
func (m *Metadata) tmdbDetails(kind string, id any) (map[string]any, error) {
	l := m.cfg().TMDBLanguage
	langs := strings.SplitN(l, "-", 2)[0] + ",en,null"
	ratings, credits := "release_dates", "credits"
	if kind == "tv" {
		ratings, credits = "content_ratings", "aggregate_credits"
	}
	r, err := m.movies.Get("/"+kind+"/"+compat.Str(id), lang(l), [2]string{"append_to_response", "images,videos,external_ids," + ratings + "," + credits},
		[2]string{"include_image_language", langs}, [2]string{"include_video_language", langs})
	if err != nil {
		return nil, err
	}
	ov, err := m.tmdbOverview(kind, id, compat.FirstTruthy("", r["overview"]))
	if err != nil {
		return nil, err
	}
	fallback := !compat.Truthy(r["overview"]) // TMDB has none in its language: English's, if any
	genres := []any{}
	list, _ := compat.GetOr(r, "genres", []any{}).([]any)
	for _, g := range list {
		if gm, ok := g.(map[string]any); ok && compat.Truthy(gm["name"]) {
			genres = append(genres, gm["name"])
		}
	}
	out := map[string]any{
		"tmdb_kind":     kind,
		"tmdb_id":       id,
		"overview":      ov,
		"language":      m.cfg().TMDBLanguage,
		"tmdb_title":    compat.FirstTruthy("", r["title"], r["name"]),
		"tmdb_year":     resultYear(r),
		"rating":        r["vote_average"],
		"genres":        genres,
		"poster_path":   r["poster_path"],
		"backdrop_path": r["backdrop_path"],
		"logo_path":     tmdbLogo(r, l),
		"trailer":       tmdbTrailer(r, l),
		"age_rating":    tmdbAgeRating(r, kind, l),
		"runtime":       tmdbRuntime(r, kind),
		"tagline":       compat.FirstTruthy("", r["tagline"]),
		"people":        tmdbPeople(r, kind),
		"collection":    tmdbCollection(r),
		"details_v":     detailsVersion,
	}
	out["overview_fallback"] = fallback
	m.addExtras(out, kind, id, r, l)
	return out, nil
}

// tmdbCollection is the collection a film belongs to on TMDB ("Harry Potter"), {"id", "name"} in the TMDB
// language, or nil.
func tmdbCollection(r map[string]any) any {
	c, _ := r["belongs_to_collection"].(map[string]any)
	id := numKey(c["id"])
	name := compat.Strip(compat.StrOr(c["name"], ""))
	if id == "" || id == "0" || name == "" {
		return nil
	}
	return map[string]any{"id": id, "name": name}
}

// addExtras adds to a title's details its IMDb id, its ratings on OMDb, and its logo and backdrop on fanart.tv
// (each with its key). A source that fails is only logged: the details are worth keeping without it, and the
// next refresh asks again.
func (m *Metadata) addExtras(out map[string]any, kind string, id any, r map[string]any, l string) {
	ext, _ := r["external_ids"].(map[string]any)
	imdb := compat.Str(compat.FirstTruthy("", r["imdb_id"], ext["imdb_id"]))
	out["imdb_id"] = nil
	if imdb != "" {
		out["imdb_id"] = imdb
	}
	out["tvdb_id"] = nil
	if tvdb := numKey(ext["tvdb_id"]); kind == "tv" && tvdb != "" && tvdb != "0" {
		out["tvdb_id"] = tvdb
	}
	out["ratings"], out["fanart_logo"], out["fanart_backdrop"] = nil, nil, nil
	title := compat.Str(out["tmdb_title"])
	if m.ratingsReady() && imdb != "" {
		rt, err := m.ratings.Ratings(imdb)
		if err != nil {
			log.Printf("WARNING: The ratings of '%s' on OMDb failed: %v", title, err)
		} else if rt != nil {
			out["ratings"] = map[string]any{"imdb": rt.IMDb, "imdb_votes": rt.IMDbVotes,
				"rotten_tomatoes": rt.RottenTomatoes, "metacritic": rt.Metacritic}
		}
	}
	o := m.cfg().Order
	if m.artReady() && (slices.Contains(o.Logos, "fanart") || slices.Contains(o.Backdrops, "fanart")) {
		ref := ports.TitleRef{Kind: kind, TMDBID: compat.Str(id), TVDBID: numKey(ext["tvdb_id"])}
		logos, backdrops, err := m.art.Art(ref)
		if err != nil {
			log.Printf("WARNING: The logo and backdrop of '%s' on fanart.tv failed: %v", title, err)
			return
		}
		rank := langRank(l)
		// A logo is in a language (the TMDB language's, else English, else none); a backdrop is best without words.
		if a := bestArt(logos, func(lang string) int { return rank(lang) }); a != "" {
			out["fanart_logo"] = a
		}
		backRank := func(lang string) int {
			if lang == "" {
				return -1
			}
			return rank(lang)
		}
		if a := bestArt(backdrops, backRank); a != "" {
			out["fanart_backdrop"] = a
		}
	}
}

// otherSources puts TVDB's series details and episodes into a series' details, by the source order: a synopsis in
// the TMDB language beats one in English whatever the order, and otherwise the first source that has one gives it;
// a season's episodes come from the first source of their order that has them. It also keeps the sources'
// signature (see sourcesSig). A source that fails is only logged.
func (m *Metadata) otherSources(meta map[string]any) {
	meta["sources"] = m.sourcesSig()
	c := m.cfg()
	o := c.Order
	if !slices.Contains(o.Episodes, "tmdb") && meta["episodes_from"] == "tmdb" {
		meta["episodes"] = nil // TMDB's episodes are left out
	}
	delete(meta, "details_from_tvdb")
	tvdb := compat.Str(meta["tvdb_id"])
	if meta["tmdb_kind"] != "tv" || tvdb == "" || !m.seriesReady() {
		return
	}
	title := compat.Str(meta["tmdb_title"])
	if slices.Contains(o.Details, "tvdb") {
		info, err := m.series.Series(tvdb, c.TMDBLanguage)
		if err != nil {
			log.Printf("WARNING: The details of '%s' on TVDB failed: %v", title, err)
		} else if info != nil {
			tvdbFirst := domain.Before(o.Details, "tvdb", "tmdb")
			tmdbHas := compat.Truthy(meta["overview"])
			tmdbInLang := tmdbHas && !compat.Truthy(meta["overview_fallback"])
			if info.Overview != "" && (!tmdbHas || (info.InLanguage && !tmdbInLang) ||
				(tvdbFirst && (info.InLanguage || !tmdbInLang))) {
				meta["overview"] = info.Overview
				meta["details_from_tvdb"] = true
			}
			if info.Runtime > 0 && (meta["runtime"] == nil || tvdbFirst) {
				meta["runtime"] = info.Runtime
				meta["details_from_tvdb"] = true
			}
		}
	}
	season, ok := compat.ToFloat(meta["season"])
	if !ok || !slices.Contains(o.Episodes, "tvdb") {
		return
	}
	have, _ := meta["episodes"].([]any)
	if len(have) > 0 && !domain.Before(o.Episodes, "tvdb", "tmdb") {
		return // TMDB's come first, and it has them
	}
	eps, err := m.series.Season(tvdb, int(season), c.TVDBEpisodeOrder, c.TMDBLanguage)
	if err != nil {
		log.Printf("WARNING: The episodes of '%s' on TVDB failed: %v", title, err)
		return
	}
	if len(eps) == 0 {
		return
	}
	list := make([]any, 0, len(eps))
	for _, e := range eps {
		var runtime any
		if e.Runtime > 0 {
			runtime = e.Runtime
		}
		list = append(list, map[string]any{"n": e.N, "name": e.Name, "overview": e.Overview, "runtime": runtime})
	}
	meta["episodes"] = list
	meta["episodes_from"] = "tvdb"
}

// bestArt is the address of the best ranked picture (by language, then the order given: the most liked first),
// "" when none has a language rank under 3.
func bestArt(list []ports.ArtImage, rank func(lang string) int) string {
	best, at := "", 3
	for _, a := range list {
		if r := rank(a.Lang); r < at {
			best, at = a.URL, r
		}
	}
	return best
}

// tmdbEpisodes are a season's episodes as the disc page shows them: their number, name, synopsis and runtime
// (in minutes, null when TMDB does not say).
func tmdbEpisodes(season map[string]any) []any {
	out := []any{}
	for _, e := range objects(season["episodes"]) {
		if n, ok := compat.ToFloat(e["episode_number"]); !ok || n < 1 || n != math.Trunc(n) {
			continue
		}
		out = append(out, map[string]any{"n": e["episode_number"], "name": compat.FirstTruthy("", e["name"]),
			"overview": compat.FirstTruthy("", e["overview"]), "runtime": e["runtime"]})
	}
	return out
}

// langRank orders TMDB's images and videos: the TMDB language's first, then English, then those without one.
func langRank(l string) func(v any) int {
	mine := strings.SplitN(l, "-", 2)[0]
	return func(v any) int {
		switch s, _ := v.(string); s {
		case mine:
			return 0
		case "en":
			return 1
		case "":
			return 2
		}
		return 3
	}
}

func objects(v any) []map[string]any {
	list, _ := v.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, x := range list {
		if o, ok := x.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

// tmdbLogo is the path of the title's logo, nil for none.
func tmdbLogo(r map[string]any, l string) any {
	images, _ := r["images"].(map[string]any)
	logos := objects(images["logos"])
	rank := langRank(l)
	sort.SliceStable(logos, func(i, j int) bool { return rank(logos[i]["iso_639_1"]) < rank(logos[j]["iso_639_1"]) })
	for _, lg := range logos {
		if p := compat.Str(compat.FirstTruthy("", lg["file_path"])); p != "" && rank(lg["iso_639_1"]) < 3 {
			return p
		}
	}
	return nil
}

// tmdbTrailer is the YouTube key of the title's trailer (an official one first), nil for none.
func tmdbTrailer(r map[string]any, l string) any {
	videos, _ := r["videos"].(map[string]any)
	list := []map[string]any{}
	for _, v := range objects(videos["results"]) {
		if v["site"] == "YouTube" && (v["type"] == "Trailer" || v["type"] == "Teaser") && compat.Truthy(v["key"]) {
			list = append(list, v)
		}
	}
	rank := langRank(l)
	score := func(v map[string]any) int {
		s := rank(v["iso_639_1"]) * 4
		if v["type"] != "Trailer" {
			s += 2
		}
		if v["official"] != true {
			s++
		}
		return s
	}
	sort.SliceStable(list, func(i, j int) bool { return score(list[i]) < score(list[j]) })
	if len(list) == 0 {
		return nil
	}
	return list[0]["key"]
}

// tmdbAgeRating is the title's age rating ("14", "PG-13") in the country of the TMDB language, or else in the
// United States; nil for none.
func tmdbAgeRating(r map[string]any, kind, l string) any {
	countries := []string{"US"}
	if parts := strings.SplitN(l, "-", 2); len(parts) == 2 && parts[1] != "US" {
		countries = []string{strings.ToUpper(parts[1]), "US"}
	}
	for _, c := range countries {
		if kind == "tv" {
			ratings, _ := r["content_ratings"].(map[string]any)
			for _, x := range objects(ratings["results"]) {
				if x["iso_3166_1"] == c && compat.Truthy(x["rating"]) {
					return x["rating"]
				}
			}
			continue
		}
		dates, _ := r["release_dates"].(map[string]any)
		for _, x := range objects(dates["results"]) {
			if x["iso_3166_1"] != c {
				continue
			}
			for _, rd := range objects(x["release_dates"]) {
				if compat.Truthy(rd["certification"]) {
					return rd["certification"]
				}
			}
		}
	}
	return nil
}

// tmdbRuntime is a film's length, or a series' episodes', in minutes; nil when TMDB does not say.
func tmdbRuntime(r map[string]any, kind string) any {
	if kind == "tv" {
		if list, _ := r["episode_run_time"].([]any); len(list) > 0 && compat.Truthy(list[0]) {
			return list[0]
		}
		return nil
	}
	return compat.FirstTruthy(nil, r["runtime"])
}

// saveArt downloads the backdrop and logo of the disc's match, and removes those it no longer has: each from the
// first source of its order (the settings' source order) that has one and answers. A failure is only logged: the
// details are worth keeping without them.
func (m *Metadata) saveArt(d *domain.Disc, meta map[string]any) {
	o := m.cfg().Order
	for _, a := range []struct {
		name, key, size, fanart string
		order                   []string
	}{{"backdrop", "backdrop_path", "w1280", "fanart_backdrop", o.Backdrops}, {"logo", "logo_path", "w500", "fanart_logo", o.Logos}} {
		tmdbPath := compat.Str(compat.FirstTruthy("", meta[a.key]))
		fanartURL := ""
		if m.images != nil {
			fanartURL = compat.Str(compat.FirstTruthy("", meta[a.fanart]))
		}
		var tries []func() ([]byte, error)
		for _, src := range a.order {
			switch {
			case src == "tmdb" && tmdbPath != "":
				tries = append(tries, func() ([]byte, error) { return m.movies.Image(tmdbPath, a.size) })
			case src == "fanart" && fanartURL != "":
				tries = append(tries, func() ([]byte, error) { return m.images.Fetch(fanartURL) })
			}
		}
		if len(tries) == 0 {
			_ = m.covers.SaveArt(d.ID, a.name, nil)
			continue
		}
		var err error
		for _, try := range tries {
			var data []byte
			if data, err = try(); err == nil {
				err = m.covers.SaveArt(d.ID, a.name, data)
			}
			if err == nil {
				break
			}
		}
		if err != nil {
			log.Printf("WARNING: The %s of '%s' failed: %v", a.name, d.Title, err)
		}
	}
}

// ---------------------------------------------------------------------------------- CDs

// lookupCD looks an audio CD up on MusicBrainz and the Cover Art Archive.
func (m *Metadata) lookupCD(d *domain.Disc, query string) (bool, error) {
	title := query
	if title == "" {
		title = d.Title
	}
	hit, err := m.music.LookupAlbum(title, d.Artist)
	if err != nil {
		return false, err
	}
	m.music.Pause()
	if hit == nil {
		return false, m.meta.Store(d.ID, map[string]any{"miss": true, "checked": now()})
	}
	_, err = m.storeAlbum(d, hit, true, false)
	return err == nil, err
}

// storeAlbum keeps an album found on MusicBrainz as the disc's details, with its cover from the Cover Art
// Archive when cover is set; an album picked by hand also gives its title. It tells whether the disc has a
// cover (also one of the user's, next to it).
func (m *Metadata) storeAlbum(d *domain.Disc, hit *ports.AlbumHit, cover, picked bool) (bool, error) {
	gotCover := d.UserCover != ""
	if !gotCover && cover {
		image, err := m.music.FetchCover(hit.MBID)
		if err != nil {
			return false, err
		}
		if image != nil {
			gotCover = true
			if err := m.covers.SaveDownloaded(d.ID, image); err != nil {
				return false, err
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	genres := make([]any, len(hit.Genres))
	for i, g := range hit.Genres {
		genres[i] = g
	}
	meta := map[string]any{"source": "musicbrainz", "mbid": hit.MBID, "year": hit.Year, "genres": genres,
		"overview": "", "checked": now()}
	if picked {
		meta["album_title"] = hit.Title
	}
	return gotCover, m.meta.Store(d.ID, meta)
}

func (m *Metadata) lookup(d *domain.Disc, query string) (bool, error) {
	if d.Kind == "cd" {
		return m.lookupCD(d, query)
	}
	return m.lookupDVD(d, query)
}

// ---------------------------------------------------------------------------------- the use cases

func (m *Metadata) acquire(timeout time.Duration) bool {
	if timeout == 0 {
		select {
		case m.enrichSem <- struct{}{}:
			return true
		default:
			return false
		}
	}
	select {
	case m.enrichSem <- struct{}{}:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (m *Metadata) release() { <-m.enrichSem }

var errBusy = fail(503, "lookup_busy", "A background lookup is still running, try again in a minute")

// byHand is the "matched" of a match the user picked, which the background lookups leave alone.
const byHand = "(chosen by hand)"

var errNoTMDB = fail(400, "tmdb_not_set", "Add a TMDB key in the settings to search for DVDs")

var errNoContact = fail(400, "musicbrainz_contact_not_set", "Add a contact for MusicBrainz in the settings to search for CDs")

// Matches is what "Search as" finds for a disc, by query or else by the disc's own title, for the user to
// pick one: TMDB's films and series for a DVD, MusicBrainz's albums for a CD.
func (m *Metadata) Matches(d *domain.Disc, query string) (map[string]any, error) {
	if d.Kind == "cd" {
		if !m.MusicBrainz() {
			return nil, errNoContact
		}
		title := query
		if title == "" {
			title = d.Title
		}
		if !m.acquire(60 * time.Second) { // MusicBrainz takes one request a second: not next to the background lookups
			return nil, errBusy
		}
		hits, err := m.music.SearchAlbums(title, d.Artist)
		m.release()
		if err != nil {
			return nil, failDetail(502, "search_failed", "Search failed: ", ErrText(err))
		}
		matches := []any{}
		for _, h := range hits {
			matches = append(matches, map[string]any{"mbid": h.MBID, "title": h.Title, "artist": h.Artist, "year": h.Year,
				"thumb": h.Thumb})
		}
		return map[string]any{"query": title, "matches": matches}, nil
	}
	if m.cfg().TMDBKey == "" {
		return nil, errNoTMDB
	}
	query = domain.SeasonLast(query)
	terms := m.SearchTerms(d, query)
	matches, err := m.tmdbCandidates(terms)
	if said := domain.SplitTitle(query); err == nil {
		if said.DiscIn {
			for _, x := range matches {
				x.(map[string]any)["disc"] = said.Disc
			}
		}
		if said.SeasonIn {
			matches, err = m.withSeasons(matches, said.Season)
		}
	}
	if err != nil {
		return nil, failDetail(502, "search_failed", "Search failed: ", ErrText(err))
	}
	return map[string]any{"query": terms.Title, "matches": matches}, nil
}

// Match makes one of the Matches the disc's details: {"tmdb_kind", "tmdb_id"} for a DVD, {"mbid"} for a CD.
// With "season" or "disc" the disc has that number from now on, as found, not as an edit of the user's: it is kept
// with the details ("picked_season", "picked_disc"), and Library.ForgetDetails drops the edits of them.
// With cover, its poster (or album cover) becomes the downloaded cover. It tells whether one did.
func (m *Metadata) Match(d *domain.Disc, payload map[string]any, cover bool) (bool, error) {
	if payload == nil {
		payload = map[string]any{}
	}
	var kind string
	var tmdbID any
	if d.Kind == "cd" && !m.MusicBrainz() {
		return false, errNoContact
	}
	if d.Kind != "cd" {
		if m.cfg().TMDBKey == "" {
			return false, errNoTMDB
		}
		var ok bool
		if kind, tmdbID, ok = tmdbRef(payload); !ok {
			return false, fail(400, "invalid_match", "Invalid choice")
		}
		if _, err := pickedNumbers(payload); err != nil {
			return false, fail(400, "invalid_match", "Invalid choice")
		}
	}
	if !m.acquire(60 * time.Second) {
		return false, errBusy
	}
	defer m.release()
	if d.Kind == "cd" {
		mbid, _ := payload["mbid"].(string)
		hit, err := m.music.Album(mbid)
		if err != nil {
			return false, failDetail(502, "match_failed", "Could not get the details: ", ErrText(err))
		}
		if hit == nil {
			return false, fail(404, "match_not_found", "MusicBrainz has no such album")
		}
		m.music.Pause()
		got, err := m.storeAlbum(d, hit, cover, true)
		if err != nil {
			return false, failDetail(502, "match_failed", "Could not get the details: ", ErrText(err))
		}
		return got && cover, nil
	}
	details, err := m.tmdbDetails(kind, tmdbID)
	if err != nil {
		if h, ok := isHTTPError(err); ok && h.Code == 404 {
			return false, fail(404, "match_not_found", "TMDB has no such title")
		}
		return false, failDetail(502, "match_failed", "Could not get the details: ", ErrText(err))
	}
	details["matched"] = byHand
	rec := compat.CopyMap(libRec(m.lib.Load(), d.FP))
	picked, _ := pickedNumbers(payload)
	keepPicked(details, m.meta.Read(d.ID))
	for k, v := range picked {
		details["picked_"+k] = v
		rec[k] = v
	}
	if rec["season"] == nil && details["picked_season"] != nil {
		rec["season"] = details["picked_season"]
	}
	details["season_year"] = picked["season"] != nil // the season picked was listed with its own year
	got, err := m.storeMatch(d, details, domain.NewSearchTerms(d, "", rec), true, cover)
	if err != nil {
		return false, failDetail(502, "match_failed", "Could not get the details: ", ErrText(err))
	}
	return got, nil
}

// keepPicked carries the season (to another series, not to a film) and the disc number picked before to a disc's new
// details.
func keepPicked(details, old map[string]any) {
	if v := old["picked_season"]; v != nil && details["tmdb_kind"] == "tv" {
		details["picked_season"] = v
	}
	if v := old["picked_disc"]; v != nil {
		details["picked_disc"] = v
	}
}

// pickedNumbers is the season and disc that came with a match picked; empty when none did.
func pickedNumbers(payload map[string]any) (map[string]any, error) {
	clean, err := domain.CleanMeta(map[string]any{"season": payload["season"], "disc": payload["disc"]})
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, k := range []string{"season", "disc"} {
		if clean[k] != nil {
			out[k] = clean[k]
		}
	}
	return out, nil
}

// tmdbRef reads a TMDB title of a request: {"tmdb_kind": "movie" or "tv", "tmdb_id": a whole number > 0}.
func tmdbRef(payload map[string]any) (kind string, id any, ok bool) {
	kind, _ = payload["tmdb_kind"].(string)
	id = payload["tmdb_id"]
	num, isNum := id.(interface{ Float64() (float64, error) })
	if !isNum || !compat.IsInt(id) || (kind != "tv" && kind != "movie") {
		return "", nil, false
	}
	f, _ := num.Float64()
	return kind, id, f > 0
}

// CheckPosters fails for a disc that cannot have TMDB posters (a CD, or no TMDB key).
func (m *Metadata) CheckPosters(d *domain.Disc) error {
	if d.Kind == "cd" {
		return fail(400, "posters_need_video", "Posters come from TMDB, which only has films and series")
	}
	if m.cfg().TMDBKey == "" {
		return fail(400, "tmdb_not_set", "Add a TMDB key in the settings to search for DVDs")
	}
	return nil
}

// TitlePosters lists the posters of one film or series, for the poster picker.
func (m *Metadata) TitlePosters(d *domain.Disc, kind string, id int64) ([]any, error) {
	if err := m.CheckPosters(d); err != nil {
		return nil, err
	}
	var season any
	if kind == "tv" {
		season = m.SearchTerms(d, "").DiscSeason
	}
	posters, err := m.tmdbPosters(kind, id, season)
	if err != nil {
		return nil, failDetail(502, "search_failed", "Search failed: ", ErrText(err))
	}
	return posters, nil
}

// PosterChoices is what the poster picker shows: the films and series query finds (or the disc's
// title), and the current match with its posters.
func (m *Metadata) PosterChoices(d *domain.Disc, query string) (map[string]any, error) {
	if err := m.CheckPosters(d); err != nil {
		return nil, err
	}
	meta := m.meta.Read(d.ID)
	terms := m.SearchTerms(d, query)
	matches, err := m.tmdbCandidates(terms)
	if err != nil {
		return nil, failDetail(502, "search_failed", "Search failed: ", ErrText(err))
	}
	var current any
	mk, _ := meta["tmdb_kind"].(string)
	if (mk == "tv" || mk == "movie") && compat.Truthy(meta["tmdb_id"]) {
		var season any
		if mk == "tv" {
			season = compat.GetOr(meta, "season", terms.DiscSeason)
		}
		posters, err := m.tmdbPosters(mk, meta["tmdb_id"], season)
		if err != nil {
			return nil, failDetail(502, "search_failed", "Search failed: ", ErrText(err))
		}
		current = map[string]any{
			"tmdb_kind":   mk,
			"tmdb_id":     meta["tmdb_id"],
			"title":       compat.GetOr(meta, "tmdb_title", ""),
			"year":        compat.GetOr(meta, "tmdb_year", ""),
			"season":      season,
			"poster_path": meta["poster_path"],
			"posters":     posters,
		}
	}
	return map[string]any{"query": terms.Title, "current": current, "matches": matches}, nil
}

var posterPathRE = regexp.MustCompile(`^/[A-Za-z0-9_-]{1,100}\.(?:jpe?g|png|webp)$`)

// SetPoster makes a TMDB poster the disc's cover, and that poster's film or series its match.
func (m *Metadata) SetPoster(d *domain.Disc, payload map[string]any) error {
	if err := m.CheckPosters(d); err != nil {
		return err
	}
	if payload == nil {
		payload = map[string]any{}
	}
	pathV, pathOK := payload["poster_path"].(string)
	kind, tmdbID, idValid := tmdbRef(payload)
	if !pathOK || !posterPathRE.MatchString(pathV) || !idValid {
		return fail(400, "invalid_poster", "Invalid poster")
	}
	if !m.acquire(60 * time.Second) {
		return errBusy
	}
	meta, terms, err := func() (map[string]any, domain.SearchTerms, error) {
		defer m.release()
		meta := m.meta.Read(d.ID)
		terms := m.SearchTerms(d, "")
		if !compat.Equal(meta["tmdb_kind"], kind) || !compat.Equal(meta["tmdb_id"], tmdbID) {
			details, err := m.tmdbDetails(kind, tmdbID)
			if err != nil {
				return nil, terms, failDetail(502, "poster_failed", "Could not get the poster: ", ErrText(err))
			}
			keepPicked(details, meta)
			meta = details
			meta["season"] = nil
			if kind == "tv" {
				meta["season"] = terms.DiscSeason
			}
			meta["matched"] = byHand
			meta["whole"] = true
			m.saveArt(d, meta)
		}
		got, err := m.downloadPoster(d, pathV)
		if err != nil {
			return nil, terms, failDetail(502, "poster_failed", "Could not get the poster: ", ErrText(err))
		}
		if !got {
			return nil, terms, fail(502, "poster_unavailable", "TMDB could not send that poster")
		}
		return meta, terms, nil
	}()
	if err != nil {
		return err
	}
	delete(meta, "miss")
	meta["poster_path"] = pathV
	meta["poster_chosen"] = true
	meta["season_checked"] = terms.DiscSeason
	meta["searched"] = terms.AutoTitle
	meta["checked"] = now()
	return m.meta.Store(d.ID, meta)
}

// refreshDetails fetches the details of the disc's TMDB match again (synopsis, genres, title, rating and the
// disc page's extras), in the TMDB language (the year and the poster stay as matched).
func (m *Metadata) refreshDetails(d *domain.Disc, meta map[string]any) error {
	details, err := m.tmdbDetails(compat.Str(meta["tmdb_kind"]), meta["tmdb_id"])
	if err != nil {
		return err
	}
	delete(details, "tmdb_year")
	delete(details, "poster_path") // the poster stays the one found, or chosen
	out := compat.CopyMap(meta)
	for k, v := range details {
		out[k] = v
	}
	out["episodes_from"] = "tmdb"
	if meta["tmdb_kind"] == "tv" && meta["season"] != nil {
		data, err := m.movies.Get("/tv/"+compat.Str(meta["tmdb_id"])+"/season/"+compat.Str(meta["season"]), lang(m.cfg().TMDBLanguage))
		if _, ok := isHTTPError(err); err != nil && !ok {
			return err
		}
		if err == nil {
			out["episodes"] = tmdbEpisodes(data)
		}
	}
	m.otherSources(out)
	m.saveArt(d, out)
	return m.meta.Store(d.ID, out)
}

// EnrichAll looks up covers and details for the discs not looked up yet (in the background).
func (m *Metadata) EnrichAll() {
	if !m.acquire(0) {
		return
	}
	defer m.release()
	if err := m.loadGenreAliases(); err != nil {
		log.Printf("WARNING: Genre names failed: %v", err) // tried again on the next scan
	}
	lib := m.lib.Load()
	for _, d := range m.catalog.Current() {
		isCD := d.Kind == "cd"
		if !isCD && m.cfg().TMDBKey == "" {
			continue // DVDs need a TMDB key
		}
		if m.meta.Has(d.ID) {
			old := m.meta.Read(d.ID)
			// Already looked up; DVD lookups are redone when they predate genres or when the
			// disc's season changed (edited or renamed), so the cover is that season's poster.
			// A miss is also redone when the title it searches for changed. A match picked by hand
			// ("Search as", a poster of another title) is never searched for again.
			rec := libRec(lib, d.FP)
			skip := isCD || old["matched"] == byHand
			if !skip {
				_, hasGenres := old["genres"]
				_, season := domain.DiscSeason(d, rec)
				skip = (compat.Truthy(old["miss"]) || hasGenres) && compat.Equal(old["season_checked"], season) &&
					!(compat.Truthy(old["miss"]) && !compat.Equal(old["searched"], domain.NewSearchTerms(d, "", rec).AutoTitle))
			}
			if skip {
				// Details fetched in another language (or before the language was kept), or before the
				// disc page's extras, are fetched again in the TMDB language, keeping the match and the poster.
				stale := !compat.Equal(old["language"], m.cfg().TMDBLanguage) || compat.Int(old["details_v"]) != detailsVersion ||
					compat.Str(old["sources"]) != m.sourcesSig()
				if !isCD && compat.Truthy(old["tmdb_id"]) && stale {
					if err := m.refreshDetails(d, old); err != nil {
						log.Printf("WARNING: Details failed for '%s': %v", d.Title, err)
						time.Sleep(2 * time.Second)
					}
					time.Sleep(300 * time.Millisecond)
				}
				continue
			}
		}
		if _, err := m.lookup(d, ""); err != nil {
			log.Printf("WARNING: Lookup failed for '%s': %v", d.Title, err)
			time.Sleep(2 * time.Second) // offline / invalid key: try again on the next scan
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// RefreshAll is the "refresh metadata" task: every DVD looked up on TMDB gets its details again (synopsis,
// people, episodes' names, images), keeping its match and poster; a DVD not looked up yet is looked up; and the
// photos of the people of each disc page are downloaded, so the page shows them at once. CDs keep what
// MusicBrainz said. It waits for a lookup running in the background to end.
func (m *Metadata) RefreshAll(ctx context.Context, progress func(float64)) (map[string]any, error) {
	if m.cfg().TMDBKey == "" {
		return map[string]any{"skipped": "no_tmdb_key"}, nil
	}
	for !m.acquire(time.Second) {
		if ctx.Err() != nil {
			return nil, nil
		}
	}
	defer m.release()
	discs := m.catalog.Current()
	refreshed, found, photos, failed := 0, 0, 0, 0
	for i, d := range discs {
		if ctx.Err() != nil {
			break
		}
		progress(float64(i) / float64(len(discs)))
		if d.Kind == "cd" {
			continue
		}
		meta := m.meta.Read(d.ID)
		switch {
		case !m.meta.Has(d.ID):
			if ok, err := m.lookup(d, ""); err != nil {
				failed++
				log.Printf("WARNING: Lookup failed for '%s': %v", d.Title, err)
			} else if ok {
				found++
			}
		case compat.Truthy(meta["tmdb_id"]):
			if err := m.refreshDetails(d, meta); err != nil {
				failed++
				log.Printf("WARNING: Details failed for '%s': %v", d.Title, err)
				continue
			}
			refreshed++
		default:
			continue
		}
		for _, p := range objects(m.meta.Read(d.ID)["people"]) {
			id := compat.Str(p["id"])
			if ctx.Err() != nil || !isDigits(id) || !compat.Truthy(p["photo"]) || m.covers.Art("person-"+id, "photo") != "" {
				continue
			}
			if data, err := m.movies.Image(compat.Str(p["photo"]), "h632"); err == nil && m.covers.SaveArt("person-"+id, "photo", data) == nil {
				photos++
			}
		}
		time.Sleep(300 * time.Millisecond) // TMDB's rate
	}
	progress(1)
	out := map[string]any{"refreshed": refreshed, "found": found, "photos": photos, "failed": failed}
	if failed > 0 && refreshed+found == 0 {
		return out, fmt.Errorf("no disc could be looked up (%d failed): see the log", failed)
	}
	return out, nil
}
