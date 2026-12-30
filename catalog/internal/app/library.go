package app

// Library: the discs as the user sees them (their edits over what was found), and the changes the user
// makes: edits, watched, covers, forgetting where a disc was left.

import (
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

type Library struct {
	dvd      ports.DVDMenus // a DVD's titles and chapters, for its page (nil: none shown)
	thumbs   *Thumbs        // its chapters' stills (nil: none)
	lib      ports.Library
	meta     ports.Metadata
	resume   ports.UserDiscs
	covers   ports.Covers
	catalog  *Catalog
	metadata *Metadata

	libraries func() []domain.Library      // the settings' libraries, for each account's access (nil: none)
	playing   func(uid int64) *domain.Disc // the disc a user has open in a session (nil: none)
}

// UsePlaying says which disc each user has open (PlayerSessions.OpenedBy), for the library to show.
func (l *Library) UsePlaying(f func(uid int64) *domain.Disc) { l.playing = f }

// UseLibraries says where the libraries are, whose ids an account's access names.
func (l *Library) UseLibraries(f func() []domain.Library) { l.libraries = f }

// Visible tells whether the user may see and play the disc: its libraries, and its age rating for a Kids account.
func (l *Library) Visible(u *domain.User, d *domain.Disc) bool {
	if u.Admin {
		return true
	}
	var libs []domain.Library
	if l.libraries != nil && !u.AllLibraries {
		libs = l.libraries()
	}
	rating := ""
	if u.Kids {
		rating = compat.StrOr(l.meta.Read(d.ID)["age_rating"], "")
	}
	return u.CanSee(d, libs, rating)
}

func NewLibrary(lib ports.Library, meta ports.Metadata, resume ports.UserDiscs, covers ports.Covers,
	catalog *Catalog, metadata *Metadata) *Library {
	return &Library{lib: lib, meta: meta, resume: resume, covers: covers, catalog: catalog, metadata: metadata}
}

func yearAuto(d *domain.Disc, meta map[string]any) any {
	if d.Year != "" {
		if n, err := strconv.Atoi(d.Year); err == nil {
			return n
		}
	}
	if s := compat.Str(compat.FirstTruthy("", meta["tmdb_year"], meta["year"])); compat.IsAllDigits(s) {
		n, _ := strconv.ParseInt(s, 10, 64)
		return n
	}
	return nil
}

// formatView is "bluray" for a Blu-ray image, else nil.
func formatView(d *domain.Disc) any {
	if d.Format == "" {
		return nil
	}
	return d.Format
}

// resumeView is where the user left the disc: time, percent and, for a CD, the track.
func (l *Library) resumeView(d *domain.Disc, uid int64) any {
	entry := l.resume.Resume(uid, d.FP)
	if len(entry) == 0 {
		return nil
	}
	pos := compat.Int(compat.GetOr(entry, "time", int64(0)))
	var length float64
	if n, ok := compat.ToFloat(entry["length"]); ok && n != 0 {
		length = n
	} else if d.Duration != nil && *d.Duration != 0 {
		length = math.Trunc(*d.Duration)
	}
	out := map[string]any{"time": pos, "pct": nil}
	if length != 0 {
		out["pct"] = compat.Round(100 * float64(pos) / length)
	}
	if d.Kind == "cd" {
		idx := domain.Locate(d.Tracks, pos)
		out["track"] = idx + 1
		tt := pos - int64(d.Tracks[idx].Start)
		if tt < 0 {
			tt = 0
		}
		out["track_time"] = tt
	}
	return out
}

// autoParts is a disc's name, season and disc number before the user's edits: those of the match picked for it (see
// Metadata.Match) over what its name says.
func autoParts(d *domain.Disc, meta map[string]any) (name string, season, disc any) {
	name, season, disc = domain.AutoParts(d, domain.LocalizedTitle(d, meta))
	return name, compat.FirstNotNil(meta["picked_season"], season), compat.FirstNotNil(meta["picked_disc"], disc)
}

// ShownTitle is the title the user sees: their own, or the one found.
func (l *Library) ShownTitle(d *domain.Disc) any {
	rec := libRec(l.lib.Load(), d.FP)
	// The name, then the season and disc spelled out: "Friends – Season 1, Disc 2"
	name, season, disc := autoParts(d, l.meta.Read(d.ID))
	if compat.Truthy(rec["title"]) {
		name = compat.Str(rec["title"])
		if domain.SplitTitle(name).Named {
			return name // the user's title names them already
		}
	}
	if v, ok := rec["season"]; ok && v != nil {
		season = v
	}
	if v, ok := rec["disc"]; ok && v != nil {
		disc = v
	}
	var parts []string
	if season != nil {
		parts = append(parts, fmt.Sprintf("Season %v", season))
	}
	if disc != nil {
		parts = append(parts, fmt.Sprintf("Disc %v", disc))
	}
	if len(parts) == 0 {
		return name
	}
	return name + " – " + strings.Join(parts, ", ")
}

// ArtNames are the images of a disc besides its cover (see Metadata.saveArt).
var ArtNames = []string{"backdrop", "logo"}

// Art is a disc's backdrop or logo: the file, or "".
func (l *Library) Art(d *domain.Disc, name string) string { return l.covers.Art(d.ID, name) }

// artURL is the address of a disc's backdrop or logo, which changes with the image; nil when it has none.
func (l *Library) artURL(d *domain.Disc, name string) any {
	p := l.covers.Art(d.ID, name)
	if p == "" {
		return nil
	}
	var v int64
	if st, err := os.Stat(p); err == nil {
		v = st.ModTime().Unix()
	}
	return fmt.Sprintf("/api/disc/%s/art/%s?v=%d", d.ID, name, v)
}

// Shown is what a disc is shown as on its splash screen, the user's edits over the automatic values: "name",
// "year", "season", "disc" and "cover_fill", as DiscView gives them, and its "backdrop" and "logo".
func (l *Library) Shown(d *domain.Disc) map[string]any {
	meta := l.meta.Read(d.ID)
	ov := libRec(l.lib.Load(), d.FP)
	name, season, disc := autoParts(d, meta)
	year := yearAuto(d, meta)
	for k, v := range map[string]*any{"season": &season, "disc": &disc, "year": &year} {
		if o, ok := ov[k]; ok && o != nil {
			*v = o
		}
	}
	fill, _ := ov["cover_fill"].(bool)
	if _, set := ov["cover_fill"].(bool); !set {
		fill = true
	}
	return map[string]any{"name": compat.FirstTruthy(name, ov["title"]), "year": year, "season": season, "disc": disc,
		"cover_fill": fill, "backdrop": l.artURL(d, "backdrop"), "logo": l.artURL(d, "logo")}
}

// Own is what is a user's own about the discs: the ones they watched and their favorites, by fingerprint.
type Own struct{ Watched, Favorites map[string]bool }

// own reads a user's Own.
func (l *Library) own(uid int64) Own {
	return Own{Watched: l.resume.Watched(uid), Favorites: l.resume.Favorites(uid)}
}

// DiscView is a disc as a user sees it: the edits layered over the automatic values, and whether that user
// watched it, holds it as a favorite and where they left it (own: the user's).
func (l *Library) DiscView(d *domain.Disc, lib map[string]any, uid int64, own Own) map[string]any {
	meta := l.meta.Read(d.ID)
	ov := libRec(lib, d.FP)
	var genres any = compat.GetOr(meta, "genres", []any{})
	if len(d.GenresAuto) > 0 {
		genres = d.GenresAuto
	}
	aliases := l.metadata.GenreAliases()
	// "Friends S01 D2" shows as Friends, with season 1 and disc 2 filled in (the user's edits still win)
	name, autoSeason, autoDisc := autoParts(d, meta)
	auto := map[string]any{
		"title":    name,
		"year":     yearAuto(d, meta),
		"genres":   domain.GenreTags(genres, aliases),
		"synopsis": compat.GetOr(meta, "overview", ""),
		"season":   autoSeason,
		"disc":     autoDisc,
		// TMDB's collection, the one shown unless the edits name another or none
		"collection": domain.Collection(nil, meta, domain.CollectionNames(lib)),
	}
	season, disc := autoSeason, autoDisc
	if v, ok := ov["season"]; ok && v != nil {
		season = v
	}
	if v, ok := ov["disc"]; ok && v != nil {
		disc = v
	}
	year := auto["year"]
	if v, ok := ov["year"]; ok && v != nil {
		year = v
	}
	coverFill := true // filling is the default
	if b, ok := ov["cover_fill"].(bool); ok && !b {
		coverFill = false
	}
	var series any
	if meta["tmdb_kind"] == "tv" {
		series = meta["tmdb_id"]
	}
	var duration any
	if d.Duration != nil {
		duration = *d.Duration
	}
	return map[string]any{
		"id":          d.ID,
		"kind":        d.Kind,
		"format":      formatView(d),
		"artist":      d.Artist,
		"track_count": len(d.Tracks),
		"duration":    duration,
		"title":       compat.FirstTruthy(auto["title"], ov["title"]),
		"sort_title":  compat.FirstTruthy(auto["title"], ov["sort_title"], ov["title"]),
		"year":        year,
		"genres":      compat.FirstTruthy(auto["genres"], domain.GenreTags(ov["genres"], aliases)),
		"synopsis":    compat.FirstTruthy(auto["synopsis"], ov["synopsis"]),
		"watched":     own.Watched[d.FP],
		"favorite":    own.Favorites[d.FP],
		"libraries":   append([]string{}, d.Libraries...),
		"cover_fill":  coverFill,
		"resume":      l.resumeView(d, uid),
		// the TV series found on TMDB: groups the discs of a season apart from a same-named series
		"tmdb_series": series,
		"season":      season,
		"disc":        disc,
		// the collection whose card shows it, with the other discs of the same key: {"key", "name"} or null
		"collection": domain.Collection(ov, meta, domain.CollectionNames(lib)),
		"rating":     meta["rating"],
		// IMDb's, Rotten Tomatoes' and Metacritic's, with an OMDb key; null without
		"ratings": meta["ratings"],
		"imdb_id": meta["imdb_id"],
		// the disc page's extras (see Metadata.tmdbDetails)
		"backdrop":     l.artURL(d, "backdrop"),
		"logo":         l.artURL(d, "logo"),
		"trailer":      meta["trailer"],
		"age_rating":   meta["age_rating"],
		"runtime":      meta["runtime"],
		"tagline":      compat.FirstTruthy("", meta["tagline"]),
		"label":        d.Label,
		"size":         d.Size,
		"rel":          d.Rel,
		"added":        d.Added,
		"cover_v":      l.covers.Version(d),
		"custom_cover": l.covers.Custom(d.FP) != "",
		"custom":       ov,
		"auto":         auto,
	}
}

// credits are the data sources the disc page has to name, as their terms ask, by the data it shows from them:
// "tvdb" for a series' synopsis, runtime or episodes.
func credits(meta map[string]any) []string {
	out := []string{}
	if compat.Truthy(meta["details_from_tvdb"]) || meta["episodes_from"] == "tvdb" {
		out = append(out, "tvdb")
	}
	return out
}

// View is DiscView with the library read now.
func (l *Library) View(d *domain.Disc, uid int64) map[string]any {
	return l.DiscView(d, l.lib.Load(), uid, l.own(uid))
}

// UseDVD gives the disc page the titles and chapters of a DVD, read from its IFO files.
func (l *Library) UseDVD(dvd ports.DVDMenus) { l.dvd = dvd }

// UseThumbs gives the disc page its chapters' stills.
func (l *Library) UseThumbs(t *Thumbs) { l.thumbs = t }

// ThumbsStatus is the progress of the chapters' stills (see Thumbs.Status).
func (l *Library) ThumbsStatus() map[string]any {
	if l.thumbs == nil {
		return map[string]any{"available": false}
	}
	return l.thumbs.Status()
}

// Detail is what the disc page shows: the View, a CD's tracks, and a DVD's titles (with their chapters, their
// title set's picture, sound and subtitles), which of them is the main one
// and, for a series, its episodes.
func (l *Library) Detail(d *domain.Disc, uid int64) map[string]any {
	out := l.View(d, uid)
	meta := l.meta.Read(d.ID)
	if d.Kind == "cd" {
		out["tracks"] = cdTracksView(d)
	} else {
		out["people"] = peopleView(meta)
	}
	out["credits"] = credits(meta)
	if layout := l.dvdLayout(d); layout != nil {
		eps := l.episodes(d, layout, l.lib.Load())
		numbered := map[int]bool{} // by the user, who may have chosen a repeat
		if eps != nil {
			for _, x := range eps["list"].([]any) {
				numbered[x.(map[string]any)["title"].(int)] = true
			}
		}
		titles := make([]any, 0, len(layout.Titles))
		for _, t := range layout.Titles {
			if layout.RepeatOf(t.N) != t.N && !numbered[t.N] {
				continue
			}
			set := layout.Sets[t.Set]
			titles = append(titles, map[string]any{"n": t.N, "duration": compat.Round2(t.Duration), "chapters": roundAll(t.Chapters),
				"angles": t.Angles, "video": set.Video, "audio": nonNil(set.Audio), "subtitles": nonNil(set.Subtitles)})
		}
		made, pending := l.thumbs.OfDisc(d, layout)
		if pending > 0 {
			l.thumbs.Hurry(d.ID) // its page is open: its stills first
		}
		out["langs"] = l.resume.Langs(uid, d.FP)
		out["dvd"] = map[string]any{"titles": titles, "main": layout.MainTitle(), "menu_languages": nonNil(layout.MenuLanguages), "episodes": eps,
			"thumbs": made, "thumbs_pending": pending}
	}
	return out
}

// dvdLayout is what a DVD image's IFO files say, or a Blu-ray's playlists; nil for a CD or an unreadable image.
func (l *Library) dvdLayout(d *domain.Disc) *domain.DVDLayout {
	if l.dvd == nil || d.Kind != "dvd" {
		return nil
	}
	layout, err := l.dvd.Layout(d.Path)
	if err != nil {
		return nil
	}
	return layout
}

func roundAll(list []float64) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = compat.Round2(v)
	}
	return out
}

func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// Discs is the library a user may see, sorted by sort title, with every genre tag in use and the disc that is
// open.
func (l *Library) Discs(u *domain.User) (discs []map[string]any, genres []string, aliases map[string]string, playing any) {
	lib := l.lib.Load()
	own := l.own(u.ID)
	cat := l.catalog.Get(false)
	var playingDisc *domain.Disc
	if l.playing != nil {
		playingDisc = l.playing(u.ID)
	}
	discs = make([]map[string]any, 0, cat.Len())
	for _, d := range cat.Values() {
		if l.Visible(u, d) {
			discs = append(discs, l.DiscView(d, lib, u.ID, own))
		}
	}
	// by sort title, the order of clients that do not sort themselves (the TV app)
	sort.SliceStable(discs, func(i, j int) bool {
		a, b := compat.Casefold(compat.Str(discs[i]["sort_title"])), compat.Casefold(compat.Str(discs[j]["sort_title"]))
		if a != b {
			return a < b
		}
		return compat.Casefold(compat.Str(discs[i]["title"])) < compat.Casefold(compat.Str(discs[j]["title"]))
	})
	// The discs' genres are already tags (see domain.GenreTags). The aliases let a client name its own
	// English genres (the editor's suggestions, or what was typed) the same way.
	aliases = l.metadata.GenreAliases()
	genreSet := map[string]bool{}
	genres = []string{}
	for _, d := range discs {
		list, _ := d["genres"].([]any)
		for _, g := range list {
			s := compat.Str(g)
			if !genreSet[s] {
				genreSet[s] = true
				genres = append(genres, s)
			}
		}
	}
	sort.SliceStable(genres, func(i, j int) bool { return compat.Casefold(genres[i]) < compat.Casefold(genres[j]) })
	if playingDisc != nil && l.Visible(u, playingDisc) {
		playing = playingDisc.ID
	}
	return discs, genres, aliases, playing
}

// Cover is the disc's cover: a file (with how long a browser may keep it and its type, "" to guess
// it), or else the generated placeholder.
func (l *Library) Cover(d *domain.Disc) (file string, maxAge int, kind string, placeholder string) {
	if c := l.covers.Custom(d.FP); c != "" {
		return c, 3600, "", ""
	}
	if d.UserCover != "" {
		return d.UserCover, 3600, "", ""
	}
	if c := l.covers.Downloaded(d.ID); c != "" {
		return c, 86400, "image/jpeg", ""
	}
	ov := libRec(l.lib.Load(), d.FP)
	title := compat.Str(compat.FirstTruthy(domain.LocalizedTitle(d, l.meta.Read(d.ID)), ov["title"]))
	var year any = d.Year
	if d.Year == "" {
		year = nil
	}
	return "", 0, "", domain.PlaceholderSVG(title, compat.FirstTruthy(year, ov["year"]), d.Kind == "cd")
}

// Covered tells whether the disc has a cover of the user's (uploaded, or an image next to it).
func (l *Library) Covered(d *domain.Disc) bool {
	return l.covers.Custom(d.FP) != "" || d.UserCover != ""
}

// SaveEdits replaces the edits of a disc, which everyone sees, and the user's own watched mark, and gives the
// disc's new view.
func (l *Library) SaveEdits(d *domain.Disc, payload map[string]any, uid int64) (map[string]any, error) {
	clean, err := domain.CleanMeta(payload)
	if err != nil {
		var ve *domain.ValueError
		if errors.As(err, &ve) {
			return nil, valueFailure(ve)
		}
		return nil, fail(400, "invalid_value", err.Error())
	}
	watched := compat.Truthy(clean["watched"])
	delete(clean, "watched") // each user's own
	if err := l.resume.SetWatched(uid, d.FP, watched); err != nil {
		return nil, err
	}
	l.lib.Lock()
	lib := l.lib.Load()
	if e, ok := libRec(lib, d.FP)["episodes"]; ok { // numbered on the disc page, not in the editor
		clean["episodes"] = e
	}
	if len(clean) > 0 {
		lib[d.FP] = clean
	} else {
		delete(lib, d.FP)
	}
	err = l.lib.Save(lib)
	l.lib.Unlock()
	if err != nil {
		return nil, err
	}
	if l.metadata.TMDB() && d.Kind != "cd" {
		go l.metadata.EnrichAll() // a new season fetches its poster
	}
	return l.DiscView(d, lib, uid, l.own(uid)), nil
}

// ForgetDetails drops the edits of a disc's title, year, genres and synopsis, so those found online show: a
// match chosen by hand replaces them. The sort title and cover setting stay, and the season and disc number too
// unless the match came with them (see Metadata.Match).
func (l *Library) ForgetDetails(d *domain.Disc, match map[string]any) error {
	l.lib.Lock()
	defer l.lib.Unlock()
	lib := l.lib.Load()
	rec, _ := lib[d.FP].(map[string]any)
	picked := map[string]any{}
	if d.Kind != "cd" {
		var err error
		if picked, err = pickedNumbers(match); err != nil {
			return err
		}
	}
	if rec == nil {
		return nil
	}
	rec = compat.CopyMap(rec)
	for _, k := range []string{"title", "year", "genres", "synopsis"} {
		delete(rec, k)
	}
	for k := range picked {
		delete(rec, k)
	}
	if len(rec) > 0 {
		lib[d.FP] = rec
	} else {
		delete(lib, d.FP)
	}
	return l.lib.Save(lib)
}

// SetLangs keeps the audio and subtitle languages a user chose for a DVD or a Blu-ray (see domain.DiscLangs): it opens with them.
func (l *Library) SetLangs(d *domain.Disc, uid int64, langs domain.DiscLangs) error {
	if d.Kind != "dvd" {
		return fail(400, "not_a_dvd", "Only a DVD or a Blu-ray opens with the languages chosen for it")
	}
	if err := langs.Check(); err != nil {
		return valueFailure(err)
	}
	return l.resume.SetLangs(uid, d.FP, langs)
}

// SetFavorite makes a disc one of a user's favorites, or not.
func (l *Library) SetFavorite(d *domain.Disc, uid int64, favorite bool) error {
	return l.resume.SetFavorite(uid, d.FP, favorite)
}

// SetWatched marks a disc watched (or listened to) by a user, or not.
func (l *Library) SetWatched(d *domain.Disc, uid int64, watched bool) error {
	return l.resume.SetWatched(uid, d.FP, watched)
}

// ForgetResume forgets where the user left the disc, so it leaves their "Continue watching".
func (l *Library) ForgetResume(d *domain.Disc, uid int64) { l.resume.SetResume(uid, d.FP, nil) }

// SaveCover makes an uploaded image the disc's cover.
func (l *Library) SaveCover(d *domain.Disc, data []byte) error {
	if len(data) > domain.MaxCoverBytes {
		return fail(413, "image_too_large", "Image too large (max 8 MB)")
	}
	ext := domain.SniffImage(data)
	if ext == "" {
		return fail(400, "unsupported_image", "Unsupported format (use JPG, PNG or WebP)")
	}
	return l.covers.SaveCustom(d.FP, ext, data)
}

func (l *Library) DeleteCover(d *domain.Disc) { l.covers.DeleteCustom(d.FP) }
