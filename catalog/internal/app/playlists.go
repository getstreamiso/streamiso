package app

// Playlists: a user's own lists of discs, DVD titles and CD tracks, from any disc, played one after the other
// (see Playback.PlayQueue). Nobody else sees a user's playlists, not even an admin.

import (
	"errors"
	"fmt"
	"time"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

type Playlists struct {
	store   ports.Playlists
	catalog *Catalog
	library *Library
}

func NewPlaylists(store ports.Playlists, catalog *Catalog, library *Library) *Playlists {
	return &Playlists{store: store, catalog: catalog, library: library}
}

var errNoSuchPlaylist = fail(404, "no_such_playlist", "There is no such playlist")

// own is a playlist of the user's, else a 404 (someone else's is not shown to exist).
func (p *Playlists) own(u *domain.User, id int64) (*domain.Playlist, error) {
	pl, err := p.store.Playlist(id)
	if err != nil {
		return nil, err
	}
	if pl == nil || pl.UserID != u.ID {
		return nil, errNoSuchPlaylist
	}
	return pl, nil
}

// disc is an item's disc as the user may see it, or nil (gone from the library, or not theirs to see).
func (p *Playlists) disc(u *domain.User, id string) *domain.Disc {
	d := p.catalog.Disc(id)
	if d == nil || !p.library.Visible(u, d) {
		return nil
	}
	return d
}

// item reads an item from the API ({"disc", "title", "chapter", "track"}), checked against its disc.
func (p *Playlists) item(u *domain.User, v any) (domain.PlaylistItem, error) {
	m, _ := v.(map[string]any)
	if m == nil {
		return domain.PlaylistItem{}, fail(400, "bad_playlist_item", "An item must be an object")
	}
	num := func(key string) (int64, error) {
		if m[key] == nil {
			return 0, nil
		}
		if _, isBool := m[key].(bool); !isBool && compat.IsInt(m[key]) {
			return compat.Int(m[key]), nil
		}
		return 0, fail(400, "bad_playlist_item", fmt.Sprintf("'%s' must be a whole number", key))
	}
	it := domain.PlaylistItem{Disc: compat.Str(compat.GetOr(m, "disc", ""))}
	var err error
	if it.Title, err = num("title"); err != nil {
		return it, err
	}
	if it.Chapter, err = num("chapter"); err != nil {
		return it, err
	}
	if it.Track, err = num("track"); err != nil {
		return it, err
	}
	d := p.disc(u, it.Disc)
	if err := domain.CheckItem(it, d); err != nil {
		var ve *domain.ValueError
		if errors.As(err, &ve) {
			return it, valueFailure(ve)
		}
		return it, err
	}
	if it.Title > 0 { // a title the disc has, as its IFO files say
		layout := p.library.dvdLayout(d)
		t := layout.Title(it.Title)
		if layout == nil || t == nil || int(it.Chapter) > len(t.Chapters) {
			return it, errNoSuchTitle
		}
	}
	return it, nil
}

func (p *Playlists) items(u *domain.User, v any) ([]domain.PlaylistItem, error) {
	list, ok := v.([]any)
	if !ok {
		return nil, fail(400, "bad_playlist_items", "'items' must be a list")
	}
	if len(list) > domain.MaxPlaylistItems {
		return nil, failParams(400, "playlist_too_long", "The playlist has too many items", map[string]any{"max": domain.MaxPlaylistItems})
	}
	out := make([]domain.PlaylistItem, 0, len(list))
	for _, v := range list {
		it, err := p.item(u, v)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, nil
}

func name(v any) (string, error) {
	s, _ := v.(string)
	n, err := domain.CleanPlaylistName(s)
	var ve *domain.ValueError
	if errors.As(err, &ve) {
		return "", valueFailure(ve)
	}
	return n, err
}

// view is a playlist as the API shows it. With items, each item also says what it is (its disc's title, kind and
// cover; the episode or track it is); an item whose disc is gone, or no longer the user's to see, is "missing".
func (p *Playlists) view(u *domain.User, pl *domain.Playlist, items bool) map[string]any {
	out := map[string]any{"id": pl.ID, "name": pl.Name, "count": len(pl.Items), "created": pl.Created, "updated": pl.Updated}
	covers := []any{} // up to four discs' covers, for the list
	seen := map[string]bool{}
	for _, it := range pl.Items {
		if len(covers) == 4 {
			break
		}
		if d := p.disc(u, it.Disc); d != nil && !seen[d.ID] {
			seen[d.ID] = true
			covers = append(covers, fmt.Sprintf("/api/cover/%s?v=%d", d.ID, p.library.covers.Version(d)))
		}
	}
	out["covers"] = covers
	if !items {
		return out
	}
	episodes := map[string]map[int64]map[string]any{} // a disc's episodes, by title
	list := make([]any, 0, len(pl.Items))
	for _, it := range pl.Items {
		one := map[string]any{"disc": it.Disc, "title": it.Title, "chapter": it.Chapter, "track": it.Track}
		d := p.disc(u, it.Disc)
		if d == nil {
			one["missing"] = true
			list = append(list, one)
			continue
		}
		one["missing"] = false
		one["disc_title"] = p.library.ShownTitle(d)
		one["kind"] = d.Kind
		one["format"] = formatView(d)
		one["cover"] = fmt.Sprintf("/api/cover/%s?v=%d", d.ID, p.library.covers.Version(d))
		one["name"] = nil // the episode's name, or the track's
		one["episode"] = nil
		switch {
		case it.Track > 0 && int(it.Track) <= len(d.Tracks):
			t := d.Tracks[it.Track-1]
			one["name"] = t.Title
			if t.Length != nil {
				one["duration"] = compat.Round(*t.Length)
			}
		case it.Title > 0:
			layout := p.library.dvdLayout(d)
			if layout == nil {
				break
			}
			if t := layout.Title(it.Title); t != nil {
				one["duration"] = compat.Round(t.Duration)
			}
			byTitle, done := episodes[d.ID]
			if !done {
				byTitle = map[int64]map[string]any{}
				if e := p.library.episodes(d, layout, p.library.lib.Load()); e != nil {
					for _, v := range e["list"].([]any) {
						m := v.(map[string]any)
						byTitle[int64(m["title"].(int))] = m
					}
				}
				episodes[d.ID] = byTitle
			}
			if e := byTitle[it.Title]; e != nil {
				one["episode"], one["name"] = e["episode"], e["name"]
			}
		}
		list = append(list, one)
	}
	out["items"] = list
	return out
}

// List is the user's playlists, without their items.
func (p *Playlists) List(u *domain.User) ([]any, error) {
	all, err := p.store.Playlists(u.ID)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(all))
	for i := range all {
		out = append(out, p.view(u, &all[i], false))
	}
	return out, nil
}

// Get is one of the user's playlists, with its items.
func (p *Playlists) Get(u *domain.User, id int64) (map[string]any, error) {
	pl, err := p.own(u, id)
	if err != nil {
		return nil, err
	}
	return p.view(u, pl, true), nil
}

// Create makes a playlist ({"name", "items"?}).
func (p *Playlists) Create(u *domain.User, payload map[string]any) (map[string]any, error) {
	n, err := p.store.CountPlaylists(u.ID)
	if err != nil {
		return nil, err
	}
	if n >= domain.MaxPlaylists {
		return nil, failParams(409, "too_many_playlists", "You have too many playlists: delete one first", map[string]any{"max": domain.MaxPlaylists})
	}
	pl := &domain.Playlist{UserID: u.ID, Items: []domain.PlaylistItem{}}
	if pl.Name, err = name(payload["name"]); err != nil {
		return nil, err
	}
	if v, given := payload["items"]; given {
		if pl.Items, err = p.items(u, v); err != nil {
			return nil, err
		}
	}
	pl.Created = time.Now().Unix()
	pl.Updated = pl.Created
	if err := p.store.SavePlaylist(pl); err != nil {
		return nil, err
	}
	return p.view(u, pl, true), nil
}

// Update renames a playlist and/or replaces its items ({"name"?, "items"?}): how the pages reorder and remove.
// Missing items given back are kept as they are, so a disc away for a while comes back to the playlist.
func (p *Playlists) Update(u *domain.User, id int64, payload map[string]any) (map[string]any, error) {
	pl, err := p.own(u, id)
	if err != nil {
		return nil, err
	}
	if v, given := payload["name"]; given {
		if pl.Name, err = name(v); err != nil {
			return nil, err
		}
	}
	if v, given := payload["items"]; given {
		kept := map[domain.PlaylistItem]bool{}
		for _, it := range pl.Items {
			kept[it] = true
		}
		list, ok := v.([]any)
		if !ok {
			return nil, fail(400, "bad_playlist_items", "'items' must be a list")
		}
		if len(list) > domain.MaxPlaylistItems {
			return nil, failParams(400, "playlist_too_long", "The playlist has too many items", map[string]any{"max": domain.MaxPlaylistItems})
		}
		items := make([]domain.PlaylistItem, 0, len(list))
		for _, v := range list {
			it, err := p.item(u, v)
			if err != nil {
				if !kept[it] { // a new item must be playable; one it had stays even while its disc is away
					return nil, err
				}
			}
			items = append(items, it)
		}
		pl.Items = items
	}
	pl.Updated = time.Now().Unix()
	if err := p.store.SavePlaylist(pl); err != nil {
		return nil, err
	}
	return p.view(u, pl, true), nil
}

// Add puts an item at the end of a playlist.
func (p *Playlists) Add(u *domain.User, id int64, payload map[string]any) (map[string]any, error) {
	pl, err := p.own(u, id)
	if err != nil {
		return nil, err
	}
	it, err := p.item(u, any(payload))
	if err != nil {
		return nil, err
	}
	if len(pl.Items) >= domain.MaxPlaylistItems {
		return nil, failParams(400, "playlist_too_long", "The playlist has too many items", map[string]any{"max": domain.MaxPlaylistItems})
	}
	pl.Items = append(pl.Items, it)
	pl.Updated = time.Now().Unix()
	if err := p.store.SavePlaylist(pl); err != nil {
		return nil, err
	}
	return p.view(u, pl, true), nil
}

// Delete removes one of the user's playlists.
func (p *Playlists) Delete(u *domain.User, id int64) error {
	if _, err := p.own(u, id); err != nil {
		return err
	}
	_, err := p.store.DeletePlaylist(id)
	return err
}

// Queue is what playing a playlist from its item from (from 0) plays: those items, the ones whose disc is gone
// or not the user's to see left out. A 409 playlist_empty when none is left.
func (p *Playlists) Queue(u *domain.User, id int64, from int) (*Queue, error) {
	pl, err := p.own(u, id)
	if err != nil {
		return nil, err
	}
	if from < 0 || from >= len(pl.Items) {
		if len(pl.Items) > 0 || from != 0 {
			return nil, fail(400, "no_such_item", "The playlist has no such item")
		}
	}
	q := &Queue{Playlist: pl.ID, Name: pl.Name}
	for i := from; i < len(pl.Items); i++ {
		if p.disc(u, pl.Items[i].Disc) != nil {
			q.Items = append(q.Items, QueueItem{PlaylistItem: pl.Items[i], Pos: i})
		}
	}
	if len(q.Items) == 0 {
		return nil, fail(409, "playlist_empty", "Nothing in the playlist can be played")
	}
	return q, nil
}
