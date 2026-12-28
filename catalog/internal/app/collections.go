package app

// The editing of a collection as a whole: its name and its films, over the edits of each disc.

import (
	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// CreateCollection puts the discs named by ids (the ones the user sees) in a new collection of that name, out of the
// ones they were in, and tells its key and the discs. A collection of one disc would not show, so it takes two.
func (l *Library) CreateCollection(u *domain.User, name string, ids []string) (string, []*domain.Disc, error) {
	name = compat.Slice(compat.Strip(name), domain.MaxCollectionName)
	if name == "" {
		return "", nil, fail(400, "collection_name_missing", "Give the collection a name")
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	key := domain.NamedCollectionKey(name)
	l.lib.Lock()
	defer l.lib.Unlock()
	lib := l.lib.Load()
	names := map[string]any{}
	for id, n := range domain.CollectionNames(lib) {
		names[id] = n
	}
	discs := []*domain.Disc{}
	for _, d := range l.catalog.Get(false).Values() {
		c := domain.Collection(libRec(lib, d.FP), l.meta.Read(d.ID), names)
		if c != nil && domain.NamedCollectionKey(compat.StrOr(c["name"], "")) == key {
			return "", nil, fail(409, "collection_exists", "There is a collection with that name already")
		}
		if wanted[d.ID] && l.Visible(u, d) {
			discs = append(discs, d)
		}
	}
	if len(discs) < 2 {
		return "", nil, fail(400, "collection_too_small", "Choose at least two titles")
	}
	for _, d := range discs {
		edits := map[string]any{}
		for k, v := range libRec(lib, d.FP) {
			edits[k] = v
		}
		delete(edits, "no_collection")
		edits["collection"] = name
		lib[d.FP] = edits
	}
	if err := l.lib.Save(lib); err != nil {
		return "", nil, err
	}
	return key, discs, nil
}

// DeleteCollection takes every disc the user sees out of a collection, which is then no more (the discs stay in the
// library): the films TMDB puts in it are in none, the others go back to TMDB's collections.
func (l *Library) DeleteCollection(u *domain.User, key string) ([]*domain.Disc, error) {
	lib := l.lib.Load()
	names := map[string]any{}
	for id, n := range domain.CollectionNames(lib) {
		names[id] = n
	}
	for _, d := range l.catalog.Get(false).Values() {
		if c := domain.Collection(libRec(lib, d.FP), l.meta.Read(d.ID), names); c != nil && c["key"] == key && l.Visible(u, d) {
			// its name goes on for the discs the user does not see
			_, changed, err := l.EditCollection(u, key, compat.Str(c["name"]), nil, false)
			return changed, err
		}
	}
	return nil, fail(404, "no_such_collection", "That collection is not there any more")
}

// EditCollection gives the collection of a key a name and the films named by discs (ids of the ones the user sees;
// the others of the collection stay), and tells the discs it changed and its new key. TMDB's films keep to it: the
// name is remembered for TMDB's collection, so a film added to the library later joins it. With reset, its discs go
// back to the collections TMDB gives them, or to none.
func (l *Library) EditCollection(u *domain.User, key, name string, discs []string, reset bool) (string, []*domain.Disc, error) {
	name = compat.Slice(compat.Strip(name), domain.MaxCollectionName)
	if name == "" && !reset {
		return "", nil, fail(400, "collection_name_missing", "Give the collection a name")
	}
	wanted := map[string]bool{}
	for _, id := range discs {
		wanted[id] = true
	}
	l.lib.Lock()
	defer l.lib.Unlock()
	lib := l.lib.Load()
	names := map[string]any{}
	for id, n := range domain.CollectionNames(lib) {
		names[id] = n
	}
	keyOf := func(edits, meta map[string]any) string {
		return compat.StrOr(domain.Collection(edits, meta, names)["key"], "")
	}

	type item struct {
		d      *domain.Disc
		meta   map[string]any
		edits  map[string]any // a copy, to change
		tmdb   string         // the id of TMDB's collection, "" for none
		inside bool           // is in the collection now
		stays  bool
	}
	var all []*item
	found := false
	for _, d := range l.catalog.Get(false).Values() {
		it := &item{d: d, meta: l.meta.Read(d.ID), edits: map[string]any{}}
		for k, v := range libRec(lib, d.FP) {
			it.edits[k] = v
		}
		it.tmdb = domain.TMDBCollection(it.meta)
		it.inside = keyOf(it.edits, it.meta) == key
		seen := l.Visible(u, d)
		found = found || (it.inside && seen)
		it.stays = it.inside
		if seen {
			it.stays = wanted[d.ID]
		}
		all = append(all, it)
	}
	if !found {
		return "", nil, fail(404, "no_such_collection", "That collection is not there any more")
	}

	// TMDB's collections that show as this one: they take the name, unless none of their films stays
	ours := map[string]bool{}
	for _, it := range all {
		if it.tmdb != "" && keyOf(nil, it.meta) == key {
			ours[it.tmdb] = ours[it.tmdb] || (it.stays && it.inside)
		}
	}
	newKey := domain.NamedCollectionKey(name)
	if reset {
		newKey = ""
	}
	for id, kept := range ours {
		delete(names, id)
		if reset {
			newKey = "tmdb:" + id
		} else if kept {
			names[id] = name
		}
	}

	changed := []*domain.Disc{}
	for _, it := range all {
		old := compat.StrOr(it.edits["collection"], "") + "|" + compat.Str(compat.Truthy(it.edits["no_collection"]))
		_, back := ours[it.tmdb]
		switch {
		case reset:
			if it.inside {
				delete(it.edits, "collection")
			}
			if back { // also the films taken out of it
				delete(it.edits, "no_collection")
			}
		case it.stays:
			delete(it.edits, "collection")
			delete(it.edits, "no_collection")
			if keyOf(nil, it.meta) != newKey {
				it.edits["collection"] = name
			}
		case it.inside:
			delete(it.edits, "collection")
			if k := keyOf(nil, it.meta); k != "" && (k == key || k == newKey || back) {
				it.edits["no_collection"] = true
			}
		}
		if old == compat.StrOr(it.edits["collection"], "")+"|"+compat.Str(compat.Truthy(it.edits["no_collection"])) &&
			!(it.inside && back) {
			continue
		}
		changed = append(changed, it.d)
		if len(it.edits) > 0 {
			lib[it.d.FP] = it.edits
		} else {
			delete(lib, it.d.FP)
		}
	}
	domain.SetCollectionNames(lib, names)
	if err := l.lib.Save(lib); err != nil {
		return "", nil, err
	}
	return newKey, changed, nil
}
