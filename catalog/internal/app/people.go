package app

// The people of a film or series (from TMDB's credits: its directors or creators, then its cast) and a person's
// page: their photo, biography, and the discs of the library they are in.

import (
	"regexp"
	"time"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// castShown is how many of the cast a disc keeps, in TMDB's order (the leads first).
const castShown = 15

// tmdbPeople are the people a disc page shows: the directors (a film) or creators (a series), then the cast, each as
// {id, name, role, kind ("director", "creator", "cast"), photo (TMDB's path)}.
func tmdbPeople(r map[string]any, kind string) []any {
	out := []any{}
	seen := map[string]bool{}
	add := func(p map[string]any, role, k string) {
		id := compat.Str(p["id"])
		if !compat.IsInt(p["id"]) && !isDigits(id) || seen[k+id] || !compat.Truthy(p["name"]) {
			return
		}
		seen[k+id] = true
		out = append(out, map[string]any{"id": p["id"], "name": p["name"], "role": role, "kind": k,
			"photo": compat.FirstTruthy(nil, p["profile_path"])})
	}
	if kind == "tv" {
		for _, p := range objects(r["created_by"]) {
			add(p, "", "creator")
		}
	}
	credits, _ := r["credits"].(map[string]any)
	if kind == "tv" {
		credits, _ = r["aggregate_credits"].(map[string]any)
	}
	if kind != "tv" {
		for _, p := range objects(credits["crew"]) {
			if p["job"] == "Director" {
				add(p, "", "director")
			}
		}
	}
	for i, p := range objects(credits["cast"]) {
		if i == castShown {
			break
		}
		role := compat.Str(compat.FirstTruthy("", p["character"]))
		if roles := objects(p["roles"]); role == "" && len(roles) > 0 {
			role = compat.Str(compat.FirstTruthy("", roles[0]["character"]))
		}
		add(p, role, "cast")
	}
	return out
}

var digitsRE = regexp.MustCompile(`^[0-9]{1,10}$`)

func isDigits(s string) bool { return digitsRE.MatchString(s) }

// personDays is how long a person's details are kept before TMDB is asked again.
const personDays = 30

var errNoPerson = fail(404, "no_such_person", "No such person")

// person is a person's details from TMDB in its language, kept for personDays (under "person-<id>").
func (m *Metadata) person(id string) (map[string]any, error) {
	if !isDigits(id) {
		return nil, errNoPerson
	}
	key := "person-" + id
	var old map[string]any
	if m.meta.Has(key) {
		old = m.meta.Read(key)
	}
	if old != nil && compat.Equal(old["language"], m.cfg().TMDBLanguage) &&
		time.Since(time.Unix(compat.Int(old["checked"]), 0)) < personDays*24*time.Hour {
		return old, nil
	}
	if !m.TMDB() {
		if old != nil {
			return old, nil
		}
		return nil, errNoTMDB
	}
	r, err := m.movies.Get("/person/"+id, lang(m.cfg().TMDBLanguage))
	if h, ok := isHTTPError(err); ok && h.Code == 404 {
		return nil, errNoPerson
	} else if err != nil {
		if old != nil {
			return old, nil // offline: what was kept
		}
		return nil, err
	}
	bio := compat.Str(compat.FirstTruthy("", r["biography"]))
	if bio == "" && m.cfg().TMDBLanguage != fallbackLanguage { // no biography in the language: the English one
		if en, err := m.movies.Get("/person/"+id, lang(fallbackLanguage)); err == nil {
			bio = compat.Str(compat.FirstTruthy("", en["biography"]))
		}
	}
	p := map[string]any{"id": r["id"], "name": compat.FirstTruthy("", r["name"]), "biography": bio,
		"birthday": r["birthday"], "deathday": r["deathday"], "place_of_birth": r["place_of_birth"],
		"department": r["known_for_department"], "profile_path": r["profile_path"], "imdb_id": r["imdb_id"],
		"language": m.cfg().TMDBLanguage, "checked": now()}
	if err := m.meta.Store(key, p); err != nil {
		return nil, err
	}
	return p, nil
}

// PersonPhoto is the file of a person's photo, downloaded from TMDB the first time ("" when they have none).
func (m *Metadata) PersonPhoto(id string) string {
	if !isDigits(id) {
		return ""
	}
	if p := m.covers.Art("person-"+id, "photo"); p != "" {
		return p
	}
	if !m.TMDB() {
		return ""
	}
	p, err := m.person(id)
	if err != nil || !compat.Truthy(p["profile_path"]) {
		return ""
	}
	data, err := m.movies.Image(compat.Str(p["profile_path"]), "h632") // big enough for their page
	if err != nil || m.covers.SaveArt("person-"+id, "photo", data) != nil {
		return ""
	}
	return m.covers.Art("person-"+id, "photo")
}

// Person is a person's page: their details, their photo's address, and the discs of the library a user may see
// they are in (with their role in each).
func (l *Library) Person(id string, visible func(*domain.Disc) bool) (map[string]any, error) {
	p, err := l.metadata.person(id)
	if err != nil {
		return nil, err
	}
	discs := []any{}
	for _, d := range l.catalog.Current() {
		if !visible(d) {
			continue
		}
		for _, x := range objects(l.meta.Read(d.ID)["people"]) {
			if compat.Str(x["id"]) == id {
				discs = append(discs, map[string]any{"id": d.ID, "role": x["role"], "kind": x["kind"]})
				break
			}
		}
	}
	var photo any
	if compat.Truthy(p["profile_path"]) {
		photo = "/api/person/" + id + "/photo"
	}
	return map[string]any{"id": p["id"], "name": p["name"], "biography": p["biography"], "birthday": p["birthday"],
		"deathday": p["deathday"], "place_of_birth": p["place_of_birth"], "department": p["department"],
		"imdb_id": p["imdb_id"], "photo": photo, "discs": discs}, nil
}

// peopleView are a disc's people for its page: with their photo's address (made the first time it is asked for).
func peopleView(meta map[string]any) []any {
	out := []any{}
	for _, x := range objects(meta["people"]) {
		var photo any
		if compat.Truthy(x["photo"]) {
			photo = "/api/person/" + compat.Str(x["id"]) + "/photo"
		}
		out = append(out, map[string]any{"id": x["id"], "name": x["name"], "role": x["role"], "kind": x["kind"], "photo": photo})
	}
	return out
}
