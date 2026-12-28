package app

// The avatars: a gallery of pictures a user may take as theirs, made by a scheduled task from the films and series
// of the library: each gives its main characters (TVDB's; for a cartoon also fanart.tv's and AniList's), and a title
// with actors, for the characters with no picture there, the photos of who plays them (TMDB); a cartoon never gives its
// voice actors.

import (
	"context"
	"log"
	"regexp"
	"slices"
	"strings"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// TMDB's genre of cartoons.
const tmdbAnimation = "16"

type Avatars struct {
	store   ports.Avatars
	movies  ports.MovieDB
	tmdb    func() bool // a TMDB key is set
	meta    ports.Metadata
	catalog *Catalog
	covers  ports.Covers
	images  ports.Images
	sources map[string]ports.CharacterSource // by Name
	order   func() []string                  // the order the sources are asked in (the settings')
}

// UseOrder sets the order the character sources are asked in; by default, domain.SourceChoices'.
func (a *Avatars) UseOrder(order func() []string) { a.order = order }

func NewAvatars(store ports.Avatars, movies ports.MovieDB, tmdb func() bool, meta ports.Metadata, catalog *Catalog,
	covers ports.Covers, images ports.Images, sources ...ports.CharacterSource) *Avatars {
	a := &Avatars{store: store, movies: movies, tmdb: tmdb, meta: meta, catalog: catalog, covers: covers, images: images,
		sources: map[string]ports.CharacterSource{}}
	for _, s := range sources {
		a.sources[s.Name()] = s
	}
	a.order = func() []string { return domain.SourceChoices["characters"] }
	return a
}

// List is the gallery, by title: an actor is under each of their titles, once under films of the same name.
func (a *Avatars) List() ([]domain.Avatar, error) {
	list, err := a.store.ListAvatars()
	seen := map[[2]string]bool{}
	return slices.DeleteFunc(list, func(x domain.Avatar) bool {
		k := [2]string{x.Title, x.ID}
		again := seen[k]
		seen[k] = true
		return again
	}), err
}

// Image is the file of an avatar's picture, or "".
func (a *Avatars) Image(id string) string {
	if !domain.ValidAvatarID(id) {
		return ""
	}
	return a.covers.Art("avatar-"+id, "image")
}

// Choose makes an avatar of the gallery the user's ("" for none).
func (a *Avatars) Choose(u *domain.User, id string) (*domain.User, error) {
	if id != "" {
		av, err := a.store.Avatar(id)
		if err != nil {
			return nil, err
		}
		if av == nil || a.Image(id) == "" {
			return nil, fail(404, "unknown_avatar", "There is no such avatar")
		}
	}
	if err := a.store.SetUserAvatar(u.ID, id); err != nil {
		return nil, err
	}
	changed := *u
	changed.Avatar = id
	return &changed, nil
}

// avatarTitle is a film or series of the library, as the gallery is made for it.
type avatarTitle struct {
	origin string // "movie:603"
	kind   string
	id     string
	name   string // as the library shows it
}

// titles are the films and series of the library that TMDB matched, each once.
func (a *Avatars) titles() []avatarTitle {
	seen := map[string]bool{}
	var out []avatarTitle
	for _, d := range a.catalog.Current() {
		m := a.meta.Read(d.ID)
		kind, id := compat.StrOr(m["tmdb_kind"], ""), numKey(m["tmdb_id"])
		if (kind != "movie" && kind != "tv") || !isDigits(id) || seen[kind+":"+id] {
			continue
		}
		seen[kind+":"+id] = true
		out = append(out, avatarTitle{origin: kind + ":" + id, kind: kind, id: id,
			name: compat.Str(compat.FirstTruthy(d.Title, m["tmdb_title"]))})
	}
	return out
}

// Task makes the gallery: each title's avatars (a picture already downloaded is kept), and none for the titles no
// longer in the library (but for those a user chose).
func (a *Avatars) Task(ctx context.Context, progress func(float64)) (map[string]any, error) {
	if !a.tmdb() {
		return map[string]any{"skipped": "no_tmdb_key"}, nil
	}
	titles := a.titles()
	if len(titles) == 0 {
		return map[string]any{"skipped": "no_titles"}, nil // a share not mounted would empty the gallery
	}
	total, failed := 0, 0
	present := map[string]bool{}
	for i, t := range titles {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		progress(float64(i) / float64(len(titles)))
		present[t.origin] = true
		list, err := a.title(t)
		if err != nil {
			log.Printf("WARNING: Avatars of '%s': %v", t.name, err)
			failed++
			continue // its avatars stay as they were
		}
		if err := a.store.ReplaceAvatars(t.origin, list); err != nil {
			return nil, err
		}
		total += len(list)
	}
	origins, err := a.store.AvatarOrigins()
	if err != nil {
		return nil, err
	}
	for _, o := range origins {
		if !present[o] {
			if err := a.store.ReplaceAvatars(o, nil); err != nil {
				return nil, err
			}
		}
	}
	return map[string]any{"titles": len(titles), "avatars": total, "failed": failed}, nil
}

// title finds a title's avatars and downloads their pictures.
func (a *Avatars) title(t avatarTitle) ([]domain.Avatar, error) {
	credits := "credits"
	if t.kind == "tv" {
		credits = "aggregate_credits" // a series' cast over all its seasons
	}
	r, err := a.movies.Get("/"+t.kind+"/"+t.id, lang(fallbackLanguage), [2]string{"append_to_response", credits + ",external_ids"})
	if err != nil {
		return nil, err
	}
	var genres []string
	for _, g := range objects(r["genres"]) {
		genres = append(genres, numKey(g["id"]))
	}
	var found []domain.Avatar
	keep := func(av domain.Avatar, fetch func() ([]byte, error)) {
		if len(found) >= domain.MaxAvatarsPerTitle || !domain.ValidAvatarID(av.ID) ||
			slices.ContainsFunc(found, func(x domain.Avatar) bool { return x.ID == av.ID }) {
			return
		}
		if a.Image(av.ID) == "" {
			data, err := fetch()
			if err != nil || a.covers.SaveArt("avatar-"+av.ID, "image", data) != nil {
				log.Printf("WARNING: Avatar %s of '%s': %v", av.ID, t.name, err)
				return
			}
		}
		av.Title, av.Origin, av.Order = t.name, t.origin, len(found)
		found = append(found, av)
	}

	cartoon := slices.Contains(genres, tmdbAnimation)
	// Its main characters, from the sources that know it.
	ref := ports.TitleRef{Kind: t.kind, TMDBID: t.id, TVDBID: numKey(sub(r, "external_ids")["tvdb_id"]),
		IMDBID:        compat.StrOr(sub(r, "external_ids")["imdb_id"], ""),
		Title:         compat.Str(compat.FirstTruthy("", r["title"], r["name"])),
		OriginalTitle: compat.Str(compat.FirstTruthy("", r["original_title"], r["original_name"])),
		Year:          resultYear(r)}
	if !isDigits(ref.TVDBID) || ref.TVDBID == "0" {
		ref.TVDBID = ""
	}
	// The settings' order; AniList only for an anime, and for a title with actors only TVDB, which says who plays each
	// character (fanart.tv's have no names: they would be the actors' again).
	anime := cartoon && compat.StrOr(r["original_language"], "") == "ja"
	var order []string
	for _, name := range a.order() {
		if name == "tvdb" || cartoon && (name != "anilist" || anime) {
			order = append(order, name)
		}
	}
	var errs []string
	asked := 0
	there := map[string]bool{} // the characters and actors already in
	for _, name := range order {
		src := a.sources[name]
		if src == nil || !src.Ready() || len(found) >= domain.MaxAvatarsPerTitle {
			continue
		}
		asked++
		list, err := src.Characters(ref)
		if err != nil {
			errs = append(errs, name+": "+err.Error())
			continue
		}
		for _, c := range list {
			for _, n := range append(strings.Split(c.Name, "/"), c.Actor) {
				there[domain.PlainName(n)] = true
			}
			av := domain.Avatar{ID: name + "-" + c.Key, Name: c.Name}
			if !cartoon && c.Actor != "" { // so that a search for the actor finds the character
				av.Name, av.Role = c.Actor, roleOf(c.Name)
			}
			keep(av, func() ([]byte, error) { return a.images.Fetch(c.Image) })
		}
	}
	if len(errs) > 0 && len(errs) == asked {
		return nil, errFailed(strings.Join(errs, "; "))
	}
	if cartoon {
		return found, nil // never its voice actors
	}

	// The characters no source has a picture of: the first of the cast, by the actors' photos.
	there[""] = false
	for _, p := range objects(sub(r, credits)["cast"]) {
		photo, name := compat.StrOr(p["profile_path"], ""), compat.StrOr(p["name"], "")
		role := compat.StrOr(p["character"], "")
		if roles := objects(p["roles"]); len(roles) > 0 {
			role = compat.StrOr(roles[0]["character"], "")
		}
		role = roleOf(role)
		if photo == "" || there[domain.PlainName(name)] || slices.ContainsFunc(strings.Split(role, "/"), func(x string) bool { return there[domain.PlainName(x)] }) {
			continue
		}
		keep(domain.Avatar{ID: "tmdb-" + numKey(p["id"]), Name: name, Role: role},
			func() ([]byte, error) { return a.movies.Image(photo, "w185") })
	}
	return found, nil
}

// roleNoteRE is what TMDB writes after some roles: "Maria (uncredited)", "Neo (voice)"; selfRE, the role of who is
// themselves.
var (
	roleNoteRE = regexp.MustCompile(`(?i)\s*\((voice|uncredited|archive)[^()]*\)`)
	selfRE     = regexp.MustCompile(`(?i)^(self|himself|herself|themselves)\b`)
)

// roleOf is a role as shown: with no notes, and "" for who is themselves (in a concert, say).
func roleOf(role string) string {
	role = strings.TrimSpace(roleNoteRE.ReplaceAllString(role, ""))
	if selfRE.MatchString(role) {
		return ""
	}
	return role
}

// sub is m[key] as an object (empty when it is not one).
func sub(m map[string]any, key string) map[string]any {
	if o, ok := m[key].(map[string]any); ok {
		return o
	}
	return map[string]any{}
}

type errFailed string

func (e errFailed) Error() string { return string(e) }
