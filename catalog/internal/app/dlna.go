package app

// DLNA: the library as a TV's own player browses it (adapters/dlna), as the account the settings name sees it,
// and the discs it plays. A renderer only plays, pauses and seeks: it cannot send the arrows and OK that a
// disc's menus need, so a disc opens past them, at its first part (the title that plays every episode, else the
// first episode, else the main title) or where the account left it, and plays at once.

import (
	"fmt"
	"hash/fnv"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// DLNAObject is a folder or a disc of the tree.
type DLNAObject struct {
	ID, Parent, Title string
	Folder            bool
	Count             int
	Disc              *domain.Disc // a disc's
	Class             string
	Duration          float64 // seconds of what it plays, 0 when not known
	Year              int
	Synopsis          string
}

// DLNATree is the library in folders: Films, and Series with a folder for each series.
type DLNATree struct {
	objects  map[string]DLNAObject
	children map[string][]string
	UpdateID uint32 // changes when what the tree shows does
}

// Object is the folder or disc of an id.
func (t *DLNATree) Object(id string) (DLNAObject, bool) {
	o, ok := t.objects[id]
	return o, ok
}

// Children are a folder's objects, in order.
func (t *DLNATree) Children(id string) []DLNAObject {
	out := make([]DLNAObject, 0, len(t.children[id]))
	for _, c := range t.children[id] {
		out = append(out, t.objects[c])
	}
	return out
}

// DLNAMovies and DLNASeries are the ids of the root's two folders; a disc's id is "disc-<its id>".
const (
	DLNARoot   = "0"
	DLNAMovies = "movies"
	DLNASeries = "series"
)

// dlnaNames are the root folders' names in a few languages (the account's).
var dlnaNames = map[string][2]string{
	"pt": {"Filmes", "Séries"},
	"es": {"Películas", "Series"},
	"fr": {"Films", "Séries"},
	"de": {"Filme", "Serien"},
	"it": {"Film", "Serie"},
}

func dlnaFolderNames(lang string) (movies, series string) {
	if n, ok := dlnaNames[strings.ToLower(compat.Slice(lang, 2))]; ok {
		return n[0], n[1]
	}
	return "Movies", "Series"
}

// DLNATree is the tree of what a user may see: the DVDs and Blu-rays (not the CDs, which DLNA would play
// without their tracks). Films by their sort title; a series' discs by season and disc.
func (l *Library) DLNATree(u *domain.User) *DLNATree {
	t := &DLNATree{objects: map[string]DLNAObject{}, children: map[string][]string{}}
	movies, series := dlnaFolderNames(u.Lang)
	t.objects[DLNARoot] = DLNAObject{ID: DLNARoot, Parent: "-1", Title: "StreamISO", Folder: true}
	t.objects[DLNAMovies] = DLNAObject{ID: DLNAMovies, Parent: DLNARoot, Title: movies, Folder: true}
	t.objects[DLNASeries] = DLNAObject{ID: DLNASeries, Parent: DLNARoot, Title: series, Folder: true}
	t.children[DLNARoot] = []string{DLNAMovies, DLNASeries}

	lib, own := l.lib.Load(), l.own(u.ID)
	type entry struct {
		o              DLNAObject
		sort           string
		season, number float64
	}
	var films []entry
	shows := map[string][]entry{}
	showName := map[string]string{}
	for _, d := range l.catalog.Get(false).Values() {
		if d.Kind == "cd" || !l.Visible(u, d) {
			continue
		}
		v := l.DiscView(d, lib, u.ID, own)
		o := DLNAObject{ID: "disc-" + d.ID, Disc: d, Title: compat.Str(l.ShownTitle(d)),
			Synopsis: compat.Str(compat.FirstTruthy("", v["synopsis"]))}
		o.Year, _ = strconv.Atoi(compat.Slice(compat.Str(compat.FirstTruthy("", v["year"])), 4))
		o.Duration = l.dlnaLength(d)
		e := entry{o: o, sort: strings.ToLower(compat.Str(v["sort_title"]))}
		if v["season"] == nil && v["tmdb_series"] == nil {
			e.o.Class, e.o.Parent = "object.item.videoItem.movie", DLNAMovies
			films = append(films, e)
			continue
		}
		key := "series-" + strings.ToLower(compat.Str(v["title"]))
		if id := v["tmdb_series"]; id != nil {
			key = fmt.Sprintf("series-tmdb%v", id)
		}
		e.o.Class, e.o.Parent = "object.item.videoItem", key
		e.season, _ = compat.ToFloat(v["season"])
		e.number, _ = compat.ToFloat(v["disc"])
		shows[key] = append(shows[key], e)
		if showName[key] == "" {
			showName[key] = compat.Str(v["title"])
		}
	}
	h := fnv.New32a()
	add := func(parent string, list []entry) {
		for _, e := range list {
			t.objects[e.o.ID] = e.o
			t.children[parent] = append(t.children[parent], e.o.ID)
			fmt.Fprintf(h, "%s\x00%s\x00%s\n", parent, e.o.ID, e.o.Title)
		}
	}
	sort.SliceStable(films, func(i, j int) bool { return films[i].sort < films[j].sort })
	add(DLNAMovies, films)
	keys := make([]string, 0, len(shows))
	for k := range shows {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := strings.ToLower(showName[keys[i]]), strings.ToLower(showName[keys[j]])
		return a < b || (a == b && keys[i] < keys[j])
	})
	for _, k := range keys {
		list := shows[k]
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].season != list[j].season {
				return list[i].season < list[j].season
			}
			if list[i].number != list[j].number {
				return list[i].number < list[j].number
			}
			return list[i].sort < list[j].sort
		})
		t.objects[k] = DLNAObject{ID: k, Parent: DLNASeries, Title: showName[k], Folder: true, Count: len(list)}
		t.children[DLNASeries] = append(t.children[DLNASeries], k)
		add(k, list)
	}
	for _, id := range []string{DLNARoot, DLNAMovies, DLNASeries} {
		o := t.objects[id]
		o.Count = len(t.children[id])
		t.objects[id] = o
	}
	t.UpdateID = h.Sum32()
	return t
}

// dlnaStart is the DVD title a disc opens at for DLNA: the one that plays every episode, else the first episode,
// else the main title; 0 for a Blu-ray, or a DVD whose IFO files cannot be read.
func (l *Library) dlnaStart(d *domain.Disc) int64 {
	layout := l.dvdLayout(d)
	if layout == nil {
		return 0
	}
	if titles, all := l.episodeParts(d, layout); all > 0 {
		return all
	} else if len(titles) > 0 {
		return titles[0]
	}
	return int64(layout.MainTitle())
}

// dlnaLength is how long what a disc plays for DLNA lasts, in seconds; 0 when not known.
func (l *Library) dlnaLength(d *domain.Disc) float64 {
	if layout := l.dvdLayout(d); layout != nil {
		if t := layout.Title(l.dlnaStart(d)); t != nil {
			return t.Duration
		}
	}
	if d.Duration != nil {
		return *d.Duration
	}
	return 0
}

// ---------------------------------------------------------------------------------------------- playing

// DLNAPlayer plays the discs a renderer asks for, each in a session of the player, and closes it a while after
// the last renderer stopped fetching it.
type DLNAPlayer struct {
	sessions *PlayerSessions
	library  *Library
	Linger   time.Duration // how long a session stays open with no stream
	Settle   time.Duration // how long a disc just opened takes to take a jump to a title

	mu      sync.Mutex
	streams map[string]int         // the streams of each session
	timers  map[string]*time.Timer // the sessions to close
	opening map[string]*sync.Mutex // of each session: held while a disc opens in it, until it plays
}

// openingOf is the session's lock in opening.
func (x *DLNAPlayer) openingOf(id string) *sync.Mutex {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.opening[id] == nil {
		x.opening[id] = &sync.Mutex{}
	}
	return x.opening[id]
}

func NewDLNAPlayer(sessions *PlayerSessions, library *Library) *DLNAPlayer {
	return &DLNAPlayer{sessions: sessions, library: library, Linger: 90 * time.Second, Settle: 1500 * time.Millisecond, streams: map[string]int{},
		timers: map[string]*time.Timer{}, opening: map[string]*sync.Mutex{}}
}

// Open plays a disc for a user with no menus: in the session the user's DLNA opened it in, if it still plays it
// (a renderer that comes back after a pause, or to seek), else in a free session, where the user left it, else
// at its first part. It returns the session and its playback once the disc plays.
func (x *DLNAPlayer) Open(d *domain.Disc, u *domain.User) (string, *Playback, error) {
	s := x.sessions
	// held until the session has the disc, not until it plays: that takes seconds, and nobody else could open one
	s.picking.Lock()
	picking := true
	picked := func() {
		if picking {
			picking = false
			s.picking.Unlock()
		}
	}
	defer picked()
	id, err := s.Pick(u, nil)
	if err != nil {
		return "", nil, err
	}
	p, err := s.Playback(id)
	if err != nil {
		return "", nil, err
	}
	if cur := p.Playing(); cur != nil && cur.ID == d.ID {
		picked()
		// another connection of the renderer that is opening it: a play now would come before its jump
		o := x.openingOf(id)
		o.Lock()
		defer o.Unlock()
		// a renderer that paused, and comes back: the disc was paused while it did not read
		if st, err := p.player.Playback(false); err == nil && st["state"] == "paused" {
			_ = p.player.Play()
		}
		return id, p, nil
	}
	o := x.openingOf(id)
	o.Lock()
	defer o.Unlock()
	var start *StartAt
	entry := x.library.resume.Resume(u.ID, d.FP)
	resume := len(entry) > 0
	want := compat.Int(compat.FirstTruthy(int64(0), entry["title"])) // the DVD title it opens in
	if title := x.library.dlnaStart(d); !resume && title > 0 {
		start, want = &StartAt{Title: title}, title
	}
	var options []string
	if d.Format == "bluray" && !resume && start == nil {
		options = []string{noMenus} // its main title (the player's libbluray)
	}
	if _, err := s.playIn(id, u, nil, func(p *Playback) (map[string]any, error) {
		p.clearQueue()
		return p.play(d, resume, start, u.ID, options...)
	}); err != nil {
		return "", nil, err
	}
	picked()
	// It opened paused: it plays once the player has it open, and a moment more (a jump to a title that the
	// disc's first program has not let go yet is lost), as the web page waits for its picture.
	for i := 0; i < 60; i++ {
		if st, err := p.player.Playback(false); err == nil && (st["state"] == "paused" || st["state"] == "playing") {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	time.Sleep(x.Settle)
	var last error
	for i := 0; i < 20; i++ {
		if last = p.Command(map[string]any{"action": "start"}); last == nil {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if last != nil {
		return "", nil, last
	}
	// in the title it should be: asked again if the disc's program went on to its own (a warning, a menu)
	for i := 0; want > 0 && i < 3; i++ {
		if n, err := p.player.Title(); err != nil || n == want {
			break
		}
		_ = p.player.SetTitle(want)
		time.Sleep(x.Settle)
	}
	return id, p, nil
}

// Streaming notes a renderer fetching a session's stream; done, that it stopped. The session closes Linger after
// the last one stopped, if the user's DLNA is still what plays there.
func (x *DLNAPlayer) Streaming(id string, u *domain.User, d *domain.Disc) (done func()) {
	x.mu.Lock()
	x.streams[id]++
	if t := x.timers[id]; t != nil {
		t.Stop()
		delete(x.timers, id)
	}
	x.mu.Unlock()
	return func() {
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.streams[id]--; x.streams[id] > 0 {
			return
		}
		delete(x.streams, id)
		x.timers[id] = time.AfterFunc(x.Linger, func() {
			x.mu.Lock()
			if x.streams[id] > 0 {
				x.mu.Unlock()
				return
			}
			delete(x.timers, id)
			x.mu.Unlock()
			if x.openedByDLNA(id, u, d) {
				_ = x.sessions.Stop(id)
			}
		})
	}
}

// openedByDLNA: the session still plays the disc, opened by the user's DLNA (not by them in a browser since).
func (x *DLNAPlayer) openedByDLNA(id string, u *domain.User, d *domain.Disc) bool {
	ps, err := x.sessions.find(id)
	if err != nil {
		return false
	}
	if cur := ps.playback.Playing(); cur == nil || cur.ID != d.ID {
		return false
	}
	x.sessions.mu.Lock()
	defer x.sessions.mu.Unlock()
	return ps.opener != nil && ps.opener.login == loginKey(u, nil)
}
