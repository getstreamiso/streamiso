package app

// Chapter thumbnails, made in the background: one still per chapter of a DVD's main title and one for the start of
// each of its other titles (its episodes, extras, easter eggs). One at a time, after each scan for what is missing;
// the disc whose page opens goes first. A still is kept with the disc's other images and never made again.

import (
	"fmt"
	"log"
	"os"
	"regexp"
	"sync"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// ThumbName is the name of a chapter's still among a disc's images.
func ThumbName(title, chapter int) string { return fmt.Sprintf("t%dc%d", title, chapter) }

var thumbNameRE = regexp.MustCompile(`^t[1-9][0-9]?c[1-9][0-9]{0,2}$`)

// IsThumbName says whether name is a ThumbName.
func IsThumbName(name string) bool { return thumbNameRE.MatchString(name) }

type thumbAt struct {
	title, chapter int
	span           [2]int64
	also           [][2]int64 // for a title's still: its next chapters, should its first be dark
}

// thumbsWanted are the stills a DVD gets: every chapter of its main title, and the first of each other title of
// half a minute or more.
func thumbsWanted(l *domain.DVDLayout) []thumbAt {
	var out []thumbAt
	main := l.MainTitle()
	for _, t := range l.Titles {
		if t.N != main && t.Duration < 30 {
			continue
		}
		for i, span := range t.Spans {
			if i > 0 && t.N != main {
				break
			}
			if span[1] > span[0] {
				at := thumbAt{title: t.N, chapter: i + 1, span: span}
				if t.N != main {
					at.also = t.Spans[1:min(len(t.Spans), 3)]
				}
				out = append(out, at)
			}
		}
	}
	return out
}

// darkStill is the size under which a still is taken for a black (or near black) picture: another is tried
// further in.
const darkStill = 2500

type Thumbs struct {
	frames  ports.Frames
	dvd     ports.DVDMenus
	covers  ports.Covers
	catalog *Catalog
	// Name is what a disc is called in the progress (the library's title for it).
	Name func(*domain.Disc) string

	mu          sync.Mutex
	first       []string // discs whose page opened, before the queue
	queue       []string
	failed      map[string]bool // id/name of the stills that could not be made (until a restart)
	done, total int
	current     string // the disc being worked on, as Name calls it
	wake        chan struct{}
}

// NewThumbs makes the stills with frames; nil frames (no ffmpeg) makes none.
func NewThumbs(frames ports.Frames, dvd ports.DVDMenus, covers ports.Covers, catalog *Catalog) *Thumbs {
	return &Thumbs{frames: frames, dvd: dvd, covers: covers, catalog: catalog, failed: map[string]bool{},
		wake: make(chan struct{}, 1), Name: func(d *domain.Disc) string { return d.Title }}
}

func (t *Thumbs) enabled() bool { return t != nil && t.frames != nil }

func (t *Thumbs) layout(d *domain.Disc) *domain.DVDLayout {
	if d == nil || d.Kind != "dvd" || d.Format == "bluray" {
		return nil
	}
	l, err := t.dvd.Layout(d.Path)
	if err != nil {
		return nil
	}
	return l
}

// missing are the stills of a disc not made yet (nor failed).
func (t *Thumbs) missing(d *domain.Disc, l *domain.DVDLayout) []thumbAt {
	var out []thumbAt
	for _, w := range thumbsWanted(l) {
		name := ThumbName(w.title, w.chapter)
		if t.covers.Art(d.ID, name) == "" && !t.failed[d.ID+"/"+name] {
			out = append(out, w)
		}
	}
	return out
}

func (t *Thumbs) poke() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// Refill queues the discs with stills to make (after each scan).
func (t *Thumbs) Refill() {
	if !t.enabled() {
		return
	}
	var queue []string
	count := 0
	for _, d := range t.catalog.Current() {
		if l := t.layout(d); l != nil {
			t.mu.Lock()
			n := len(t.missing(d, l))
			t.mu.Unlock()
			if n > 0 {
				queue = append(queue, d.ID)
				count += n
			}
		}
	}
	t.mu.Lock()
	t.queue = queue
	if t.current == "" && len(t.first) == 0 {
		t.done, t.total = 0, count
	} else {
		t.total = t.done + count
	}
	t.mu.Unlock()
	t.poke()
}

// Hurry makes a disc's stills next (its page opened).
func (t *Thumbs) Hurry(id string) {
	if !t.enabled() {
		return
	}
	t.mu.Lock()
	for _, x := range t.first {
		if x == id {
			t.mu.Unlock()
			return
		}
	}
	t.first = append(t.first, id)
	t.mu.Unlock()
	t.poke()
}

// Run makes the stills, forever (in its own goroutine).
func (t *Thumbs) Run() {
	if !t.enabled() {
		return
	}
	for {
		t.mu.Lock()
		var id string
		if len(t.first) > 0 {
			id, t.first = t.first[0], t.first[1:]
		} else if len(t.queue) > 0 {
			id, t.queue = t.queue[0], t.queue[1:]
		}
		t.mu.Unlock()
		if id == "" {
			<-t.wake
			continue
		}
		t.disc(t.catalog.Disc(id))
	}
}

// disc makes a disc's missing stills; after three failures in a row (an encrypted image, for one) it leaves the
// rest of them.
func (t *Thumbs) disc(d *domain.Disc) {
	l := t.layout(d)
	if l == nil {
		return
	}
	t.mu.Lock()
	todo := t.missing(d, l)
	t.current = t.Name(d)
	if t.done+len(todo) > t.total {
		t.total = t.done + len(todo)
	}
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.current = ""
		t.mu.Unlock()
	}()
	fails := 0
	for i, w := range todo {
		name := ThumbName(w.title, w.chapter)
		data, err := t.frames.Frame(d.Path, w.span[0], w.span[1])
		// a black picture: a quarter of the chapter further (40 MB at most), then the next chapters of a title
		tries := [][2]int64{{w.span[0] + min((w.span[1]-w.span[0])/4, 40<<20), w.span[1]}}
		tries = append(tries, w.also...)
		for _, s := range tries {
			if err != nil || len(data) >= darkStill {
				break
			}
			if more, err2 := t.frames.Frame(d.Path, s[0], s[1]); err2 == nil && len(more) > len(data) {
				data = more
			}
		}
		if err == nil {
			err = t.covers.SaveArt(d.ID, name, data)
		}
		t.mu.Lock()
		t.done++
		if err != nil {
			t.failed[d.ID+"/"+name] = true
		}
		t.mu.Unlock()
		if err != nil {
			fails++
			log.Printf("WARNING: No thumbnail of chapter %d of title %d of '%s': %v", w.chapter, w.title, d.Title, err)
			if fails == 3 {
				t.mu.Lock()
				for _, r := range todo[i+1:] {
					t.failed[d.ID+"/"+ThumbName(r.title, r.chapter)] = true
					t.done++
				}
				t.mu.Unlock()
				return
			}
		} else {
			fails = 0
		}
	}
}

// Status is the progress, for the settings: whether stills are being made, how many of how many, and of which disc.
func (t *Thumbs) Status() map[string]any {
	if !t.enabled() {
		return map[string]any{"available": false}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	working := t.current != "" || len(t.first) > 0 || len(t.queue) > 0
	return map[string]any{"available": true, "working": working, "done": t.done, "total": t.total, "disc": t.current}
}

// OfDisc are a disc's stills made (name -> address, which changes with the image) and how many are still to make.
func (t *Thumbs) OfDisc(d *domain.Disc, l *domain.DVDLayout) (made map[string]any, pending int) {
	made = map[string]any{}
	if !t.enabled() || l == nil {
		return made, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, w := range thumbsWanted(l) {
		name := ThumbName(w.title, w.chapter)
		p := t.covers.Art(d.ID, name)
		if p == "" {
			if !t.failed[d.ID+"/"+name] {
				pending++
			}
			continue
		}
		var v int64
		if st, err := os.Stat(p); err == nil {
			v = st.ModTime().Unix()
		}
		made[name] = fmt.Sprintf("/api/disc/%s/thumb/%s?v=%d", d.ID, name, v)
	}
	return made, pending
}
