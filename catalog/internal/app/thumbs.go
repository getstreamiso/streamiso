package app

// Chapter thumbnails, made in the background: one still per chapter of a DVD's main title and one from the middle of
// each of its other titles (its episodes and extras: their start is often an opening sequence). One at a time, after each scan for what is missing;
// the disc whose page opens goes first. A still is kept with the disc's other images and never made again.

import (
	"context"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// ThumbName is the name of a still among a disc's images: a chapter's ("t1c3"), or with chapter 0 a whole
// title's ("t4").
func ThumbName(title, chapter int) string {
	if chapter == 0 {
		return fmt.Sprintf("t%d", title)
	}
	return fmt.Sprintf("t%dc%d", title, chapter)
}

var thumbNameRE = regexp.MustCompile(`^t[1-9][0-9]{0,2}(c[1-9][0-9]{0,2})?$`)

// IsThumbName says whether name is a ThumbName.
func IsThumbName(name string) bool { return thumbNameRE.MatchString(name) }

type thumbAt struct {
	title, chapter int // chapter 0: the whole title
	span           [2]int64
	also           [][2]int64 // for a title's still: other places in it, should the middle be dark
	start          [2]int64   // for a title's still: the start of the middle's chapter, should the middle have no picture
}

// chapterLeast is the length, in seconds, under which a chapter gets no still: discs often end the film with a
// chapter of a fraction of a second, with no picture to take.
const chapterLeast = 1

// thumbsWanted are the stills a DVD gets: every chapter of its main title, and one from the middle of each other
// title of half a minute or more that does not repeat another.
func thumbsWanted(l *domain.DVDLayout) []thumbAt {
	var out []thumbAt
	main := l.MainTitle()
	for _, t := range l.Titles {
		if t.N == main {
			for i, span := range t.Spans {
				if span[1] > span[0] && !blink(&t, i) {
					out = append(out, thumbAt{title: t.N, chapter: i + 1, span: span})
				}
			}
			continue
		}
		if t.Duration < 30 || l.RepeatOf(t.N) != t.N {
			continue
		}
		if mid, ok := spanAt(t.Spans, 0.5); ok {
			at := thumbAt{title: t.N, span: mid}
			for _, s := range t.Spans {
				if s[0] <= mid[0] && mid[0] < s[1] {
					at.start = s
					break
				}
			}
			for _, f := range []float64{0.35, 0.65} {
				if s, ok := spanAt(t.Spans, f); ok {
					at.also = append(at.also, s)
				}
			}
			out = append(out, at)
		}
	}
	return out
}

// blink says whether a title's chapter i (from 0) is known to be shorter than chapterLeast.
func blink(t *domain.DVDTitle, i int) bool {
	if i >= len(t.Chapters) {
		return false
	}
	end := t.Duration
	if i+1 < len(t.Chapters) {
		end = t.Chapters[i+1]
	}
	return end > t.Chapters[i] && end-t.Chapters[i] < chapterLeast
}

// spanAt is where a title is at fraction f of its length (by its chapters' bytes): from there to the end of that
// chapter.
func spanAt(spans [][2]int64, f float64) ([2]int64, bool) {
	var total int64
	for _, s := range spans {
		total += max(s[1]-s[0], 0)
	}
	at := int64(float64(total) * f)
	for _, s := range spans {
		n := max(s[1]-s[0], 0)
		if n > 0 && at < n {
			return [2]int64{s[0] + at, s[1]}, true
		}
		at -= n
	}
	return [2]int64{}, false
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
	if d == nil || d.Kind != "dvd" {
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

// Stop empties the queue: the still being made is the last (the "thumbnails" task cancelled). The next Refill
// queues what is missing again.
func (t *Thumbs) Stop() {
	t.mu.Lock()
	t.queue, t.first = nil, nil
	t.total = t.done
	t.mu.Unlock()
}

// Task is the "thumbnails" task: it queues the stills still to make and waits until they are made, saying how
// many of how many.
func (t *Thumbs) Task(ctx context.Context, progress func(float64)) (map[string]any, error) {
	if !t.enabled() {
		return map[string]any{"skipped": "no_ffmpeg"}, nil
	}
	t.Refill()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		s := t.Status()
		done, _ := s["done"].(int)
		total, _ := s["total"].(int)
		if total > 0 {
			progress(float64(done) / float64(total))
		}
		if s["working"] != true {
			t.mu.Lock()
			failed := len(t.failed)
			t.mu.Unlock()
			return map[string]any{"made": done, "failed": failed}, nil
		}
		select {
		case <-ctx.Done():
			t.Stop()
			return map[string]any{"made": done}, nil
		case <-tick.C:
		}
	}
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

// disc makes a disc's missing stills. After three failures in a row on a disc with no still at all (an encrypted
// image, for one) it leaves the rest of them; a disc that gave some is tried to the end.
func (t *Thumbs) disc(d *domain.Disc) {
	l := t.layout(d)
	if l == nil {
		return
	}
	t.mu.Lock()
	todo := t.missing(d, l)
	some := false // the disc gave a still, now or before
	for _, w := range thumbsWanted(l) {
		some = some || t.covers.Art(d.ID, ThumbName(w.title, w.chapter)) != ""
	}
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
	var lost []string // the stills not made, said in one line: a damaged disc has dozens
	var why error
	defer func() {
		if len(lost) > 0 {
			log.Printf("WARNING: No thumbnail for %d of the %d places in '%s' (%s). The first: %v", len(lost), len(todo), d.Title,
				strings.Join(lost, " "), why)
		}
	}()
	for i, w := range todo {
		name := ThumbName(w.title, w.chapter)
		data, err := t.frames.Frame(d.Path, w.span[0], w.span[1])
		if err != nil && w.start[1] > w.start[0] && w.start != w.span {
			// a short title, or a gallery of stills: from its middle on there may be no whole picture. A chapter
			// starts with one.
			if first, err2 := t.frames.Frame(d.Path, w.start[0], w.start[1]); err2 == nil {
				data, err = first, nil
			}
		}
		// a black picture: a quarter of the chapter further (40 MB at most). For it, or for none, other places of a title.
		var tries [][2]int64
		if err == nil {
			tries = append(tries, [2]int64{w.span[0] + min((w.span[1]-w.span[0])/4, 40<<20), w.span[1]})
		}
		tries = append(tries, w.also...)
		for _, s := range tries {
			if err == nil && len(data) >= darkStill {
				break
			}
			if more, err2 := t.frames.Frame(d.Path, s[0], s[1]); err2 == nil && len(more) > len(data) {
				data, err = more, nil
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
			if lost = append(lost, name); why == nil {
				why = err
			}
			if fails >= 3 && !some {
				t.mu.Lock()
				for _, r := range todo[i+1:] {
					t.failed[d.ID+"/"+ThumbName(r.title, r.chapter)] = true
					t.done++
				}
				t.mu.Unlock()
				return
			}
		} else {
			fails, some = 0, true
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
