package app

// The editing of a collection as a whole: its name and its films, over the edits of each disc.

import (
	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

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
			it.stays = wanted[d.ID] && (it.inside || d.Kind != "cd")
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
