package app

// The openings and end credits of the DVDs' and Blu-rays' titles, for the player's "Skip opening" and "Skip credits". A series'
// episodes share their opening's sound, and often their credits': the first 10 minutes and the last 5 of each
// episode become sound prints (package fingerprint), kept, and each episode is compared with up to 8 others of the
// series (those of its own disc first) for the stretches they share. A film's credits are its last chapter, when
// that is short. The "segments" task does it after each scan, for the discs not done yet.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"streamiso/internal/domain"
	"streamiso/internal/fingerprint"
	"streamiso/internal/ports"
)

// segmentsVersion is the search's version: a disc found with an older one is searched again.
const segmentsVersion = 2

const (
	introWindow   = 600.0 // seconds of an episode's start where its opening is looked for
	creditsWindow = 300.0 // and of its end, for the credits
	compareWith   = 8     // episodes each episode is compared with
)

// How long the search waits for a player that is away, all in all, and between its tries: after the server starts,
// the search may run before the player answers.
var playerWait, playerTry = time.Minute, 3 * time.Second

// Segments finds and keeps where the titles' openings and credits are.
type Segments struct {
	catalog *Catalog
	dvd     ports.DVDMenus
	sound   ports.Sound
	meta    ports.Metadata
	store   ports.SegmentStore

	mu    sync.Mutex
	cache map[string]map[int]domain.Segment
}

func NewSegments(catalog *Catalog, dvd ports.DVDMenus, sound ports.Sound, meta ports.Metadata, store ports.SegmentStore) *Segments {
	return &Segments{catalog: catalog, dvd: dvd, sound: sound, meta: meta, store: store, cache: map[string]map[int]domain.Segment{}}
}

// For is where a title of a disc has its opening and credits; false when nothing was found.
func (s *Segments) For(disc string, title int) (domain.Segment, bool) {
	if s == nil {
		return domain.Segment{}, false
	}
	s.mu.Lock()
	list, ok := s.cache[disc]
	s.mu.Unlock()
	if !ok {
		var err error
		if list, err = s.store.Segments(disc); err != nil {
			return domain.Segment{}, false
		}
		s.mu.Lock()
		s.cache[disc] = list
		s.mu.Unlock()
	}
	g, ok := list[title]
	return g, ok
}

// seriesKey groups a disc with the others of its series ("" for a film): TMDB's series, or with no match the disc
// alone when it has two episodes or more.
func (s *Segments) seriesKey(d *domain.Disc, l *domain.DVDLayout) string {
	m := s.meta.Read(d.ID)
	switch {
	case m["tmdb_kind"] == "tv" && m["tmdb_id"] != nil:
		return fmt.Sprint("tv:", m["tmdb_id"])
	case m["tmdb_kind"] == "movie" || l == nil:
		return ""
	case len(l.EpisodeTitles(0)) >= 2:
		return "disc:" + d.ID
	}
	return ""
}

// window is a title's chapters' bytes from the chapter holding from (seconds) to the one holding to, and the second
// the first of them starts at.
func window(t *domain.DVDTitle, from, to float64) ([][2]int64, float64) {
	var spans [][2]int64
	start := -1.0
	for i, c := range t.Chapters {
		end := t.Duration
		if i+1 < len(t.Chapters) {
			end = t.Chapters[i+1]
		}
		if end <= from || c >= to || i >= len(t.Spans) {
			continue
		}
		if start < 0 {
			start = c
		}
		spans = append(spans, t.Spans[i])
	}
	return spans, start
}

// prints makes and keeps the prints of an episode title's start and end.
func (s *Segments) prints(d *domain.Disc, t *domain.DVDTitle) error {
	s0, at0 := window(t, 0, introWindow)
	s1, at1 := window(t, t.Duration-creditsWindow, t.Duration)
	if len(s0) == 0 || len(s1) == 0 {
		return nil
	}
	a, err := s.sound.Sound(d.Path, s0, introWindow-at0, fingerprint.Rate)
	if err != nil {
		return err
	}
	b, err := s.sound.Sound(d.Path, s1, t.Duration-at1, fingerprint.Rate)
	if err != nil {
		return err
	}
	return s.store.SavePrints(d.ID, t.N, ports.TitlePrints{IntroAt: at0, Intro: fingerprint.Of(a), CreditsAt: at1, Credits: fingerprint.Of(b)})
}

type printed struct {
	disc  string
	title int
	p     ports.TitlePrints
}

// Task is the "segments" task: the openings and credits of the discs not searched yet (or with an older search). A
// Blu-ray is read by the player: when that is away for longer than playerWait, the disc waits for the
// next run.
func (s *Segments) Task(ctx context.Context, progress func(float64)) (map[string]any, error) {
	if s == nil || s.sound == nil {
		return map[string]any{"skipped": "no_ffmpeg"}, nil
	}
	var all, pending []*domain.Disc
	for _, d := range s.catalog.Current() {
		if d.Kind != "dvd" {
			continue
		}
		all = append(all, d)
		if v, _ := s.store.SegmentsVersion(d.ID); v != segmentsVersion {
			pending = append(pending, d)
		}
	}
	layouts, wait := map[string]*domain.DVDLayout{}, playerWait
	layout := func(d *domain.Disc) *domain.DVDLayout {
		if l, ok := layouts[d.ID]; ok {
			return l
		}
		l, err := s.dvd.Layout(d.Path)
		var away *ports.Unavailable
		for errors.As(err, &away) && wait > 0 && ctx.Err() == nil {
			select {
			case <-ctx.Done():
			case <-time.After(playerTry):
			}
			wait -= playerTry
			l, err = s.dvd.Layout(d.Path)
		}
		if err != nil {
			l = nil
			if away != nil {
				log.Printf("WARNING: The openings of '%s' wait for the player: %v", d.Rel, err)
			}
		}
		layouts[d.ID] = l
		return l
	}

	// the prints of the pending series discs' episodes
	steps, step := len(pending)*2, 0
	tick := func() {
		step++
		if steps > 0 {
			progress(float64(step) / float64(steps))
		}
	}
	waiting := map[string]bool{} // the discs whose player is away
	for _, d := range pending {
		if ctx.Err() != nil {
			return map[string]any{"discs": 0}, nil
		}
		tick()
		l := layout(d)
		if l == nil || s.seriesKey(d, l) == "" {
			continue
		}
		have, _ := s.store.Prints(d.ID)
		for _, n := range l.EpisodeTitles(0) {
			if _, ok := have[n]; ok {
				continue
			}
			if err := s.prints(d, l.Title(int64(n))); err != nil {
				log.Printf("WARNING: The sound of '%s', title %d: %v", d.Rel, n, err)
				var away *ports.Unavailable
				if errors.As(err, &away) {
					waiting[d.ID] = true
					break
				}
			}
			if ctx.Err() != nil {
				return map[string]any{"discs": 0}, nil
			}
		}
	}

	// then each pending disc's openings and credits
	openings, credits, done := 0, 0, 0
	for _, d := range pending {
		if ctx.Err() != nil {
			break
		}
		tick()
		l := layout(d)
		if l == nil || waiting[d.ID] {
			continue
		}
		var list map[int]domain.Segment
		if key := s.seriesKey(d, l); key != "" {
			var group []printed
			for _, o := range all {
				if s.seriesKey(o, layout(o)) != key {
					continue
				}
				ps, _ := s.store.Prints(o.ID)
				for title, p := range ps {
					if ol := layout(o); ol != nil && ol.RepeatOf(title) != title {
						continue // it would match its whole length, not only the opening
					}
					group = append(group, printed{o.ID, title, p})
				}
			}
			list = seriesSegments(d.ID, l, group)
		} else {
			list = filmSegments(l)
		}
		for _, g := range list {
			if g.IntroEnd > 0 {
				openings++
			}
			if g.Credits > 0 {
				credits++
			}
		}
		if err := s.store.SaveSegments(d.ID, segmentsVersion, list); err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.cache[d.ID] = list
		s.mu.Unlock()
		done++
	}
	return map[string]any{"discs": done, "openings": openings, "credits": credits}, nil
}

// seriesSegments are the openings and credits of a series disc's episodes, compared with the series' others
// (group: every episode printed, this disc's too).
func seriesSegments(disc string, l *domain.DVDLayout, group []printed) map[int]domain.Segment {
	out := map[int]domain.Segment{}
	eps := l.EpisodeTitles(0)
	min := int(domain.MinIntro / fingerprint.Step)
	for i, n := range eps {
		var mine *printed
		var others []printed
		for k := range group {
			if group[k].disc == disc && group[k].title == n {
				mine = &group[k]
			} else {
				others = append(others, group[k])
			}
		}
		t := l.Title(int64(n))
		var g domain.Segment
		if i+1 < len(eps) {
			g.Next = eps[i+1]
		}
		var intro, end [][2]float64
		if mine != nil {
			// this disc's episodes first, then the others nearest in the list
			sort.SliceStable(others, func(a, b int) bool { return others[a].disc == disc && others[b].disc != disc })
			if len(others) > compareWith {
				others = others[:compareWith]
			}
			for _, o := range others {
				if st := fingerprint.Longest(mine.p.Intro, o.p.Intro, min); st.Len > 0 {
					a := mine.p.IntroAt + float64(st.A)*fingerprint.Step
					intro = append(intro, [2]float64{a, a + st.Seconds()})
				}
				if st := fingerprint.Longest(mine.p.Credits, o.p.Credits, min); st.Len > 0 {
					a := mine.p.CreditsAt + float64(st.A)*fingerprint.Step
					end = append(end, [2]float64{a, a + st.Seconds()})
				}
			}
		}
		if s, e, ok := domain.Opening(intro, t.Chapters); ok {
			g.IntroStart, g.IntroEnd = s, e
			for k, c := range t.Chapters {
				if c == e {
					g.IntroChapter = k + 1
				}
			}
		}
		if c, ok := domain.CreditsAt(end, t.Chapters, t.Duration, false); ok && c > g.IntroEnd && c > t.Duration/2 {
			g.Credits = c
		}
		if g.IntroEnd > 0 || g.Credits > 0 {
			out[n] = g
			for _, r := range l.Titles { // the disc's own menu may play a repeat of it
				if r.N != n && l.RepeatOf(r.N) == n {
					out[r.N] = g
				}
			}
		}
	}
	return out
}

// filmSegments is a film's credits: its main title's last chapter, when that is short.
func filmSegments(l *domain.DVDLayout) map[int]domain.Segment {
	out := map[int]domain.Segment{}
	main := l.MainTitle()
	if main == 0 {
		return out
	}
	t := l.Title(int64(main))
	if c, ok := domain.CreditsAt(nil, t.Chapters, t.Duration, true); ok {
		out[main] = domain.Segment{Credits: c}
	}
	return out
}

// skipView is what the player's status says of the title playing: where its opening and credits are.
func skipView(g domain.Segment) map[string]any {
	out := map[string]any{"next": g.Next}
	if g.IntroEnd > 0 {
		out["intro"] = []float64{g.IntroStart, g.IntroEnd}
	}
	if g.Credits > 0 {
		out["credits"] = g.Credits
	}
	return out
}
