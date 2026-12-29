package domain

import (
	"math"
	"slices"
	"sort"
)

// What a DVD's IFO files say about its titles (the film, the extras, the episodes), their chapters and the picture,
// sound and subtitles of each title set. The disc page shows it, and a title or chapter can be opened directly.

// DVDTitle is one title of a DVD.
type DVDTitle struct {
	N        int       `json:"n"`        // from 1, as the player numbers them
	Set      int       `json:"set"`      // its title set
	Angles   int       `json:"angles"`   // camera angles, 1 for most
	Duration float64   `json:"duration"` // seconds
	Chapters []float64 `json:"chapters"` // where each chapter starts, in seconds from the title's start
	// Spans are where each chapter's video is in the image: its first and last byte (for a frame of it)
	Spans [][2]int64 `json:"-"`
	Clips int        `json:"-"` // how many pieces a Blu-ray's title is made of; 0 for a DVD's
}

// DVDVideo is the picture of a title set.
type DVDVideo struct {
	Codec    string `json:"codec"`    // "MPEG-2", "MPEG-1"
	Standard string `json:"standard"` // "NTSC", "PAL"
	Aspect   string `json:"aspect"`   // "4:3", "16:9"
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

// DVDAudio is one sound track of a title set.
type DVDAudio struct {
	Codec    string `json:"codec"` // "AC-3", "DTS", "LPCM", "MPEG-1", "MPEG-2"
	Channels int    `json:"channels"`
	Lang     string `json:"lang"` // ISO 639-1 ("pt"), "" when the disc does not say
	Kind     string `json:"kind"` // "", "commentary", "visually_impaired"
	// PID is the number a Blu-ray gives the track in its streams, and VLC too (0 on a DVD, see TrackLang)
	PID int64 `json:"pid,omitempty"`
}

// DVDSubtitle is one subtitle track of a title set.
type DVDSubtitle struct {
	Lang string `json:"lang"`
	Kind string `json:"kind"` // "", "captions", "forced", "commentary", "children", "large"
	PID  int64  `json:"pid,omitempty"`
}

// DVDSet is what a title set holds besides its titles.
type DVDSet struct {
	Video     DVDVideo      `json:"video"`
	Audio     []DVDAudio    `json:"audio"`
	Subtitles []DVDSubtitle `json:"subtitles"`
}

// FirstChapter is the chapter (from 1) a title really starts at: past the stubs of less than a second some discs
// begin a title with, which VLC stops in (a title of only such chapters starts at its first).
func (t *DVDTitle) FirstChapter() int64 {
	for i, at := range t.Chapters {
		end := t.Duration
		if i+1 < len(t.Chapters) {
			end = t.Chapters[i+1]
		}
		if end-at >= 1 {
			return int64(i + 1)
		}
	}
	return 1
}

// TitleOfLength is the title that lasts length seconds (within one), nil when none does or when several that do
// differ in their languages: which one a Blu-ray with its menus plays, for VLC does not say.
func (l *DVDLayout) TitleOfLength(length float64) *DVDTitle {
	if l == nil {
		return nil
	}
	var found *DVDTitle
	for i := range l.Titles {
		t := &l.Titles[i]
		if math.Abs(t.Duration-length) > 1 {
			continue
		}
		if found != nil && !slices.Equal(l.Sets[found.Set].Audio, l.Sets[t.Set].Audio) ||
			found != nil && !slices.Equal(l.Sets[found.Set].Subtitles, l.Sets[t.Set].Subtitles) {
			return nil
		}
		found = t
	}
	return found
}

// Title is the title numbered n (from 1), or nil.
func (l *DVDLayout) Title(n int64) *DVDTitle {
	if l == nil || n < 1 || int(n) > len(l.Titles) {
		return nil
	}
	return &l.Titles[n-1]
}

// MainTitle is the number of the longest title (the film, mostly), 0 when there is none; a Blu-ray's extras do not
// count (see extra).
func (l *DVDLayout) MainTitle() int {
	best, n := 0.0, 0
	if l == nil {
		return 0
	}
	for _, t := range l.Titles {
		if t.Duration > best && !l.extra(&t) {
			best, n = t.Duration, t.N
		}
	}
	return n
}

// tracks is how many sound tracks and subtitles a title has.
func (l *DVDLayout) tracks(t *DVDTitle) int {
	set := l.Sets[t.Set]
	return len(set.Audio) + len(set.Subtitles)
}

// extra tells whether a Blu-ray's title is surely an extra: it has less than half the languages of another title at
// least half as long. The longest title may be one (a commentary with its own picture), while the film or the
// episodes come in every language of the disc.
func (l *DVDLayout) extra(t *DVDTitle) bool {
	if !l.Bluray {
		return false
	}
	for i := range l.Titles {
		if o := &l.Titles[i]; o.Duration >= t.Duration/2 && o.Duration >= 8*60 && l.tracks(t)*2 < l.tracks(o) {
			return true
		}
	}
	return false
}

// EpisodeTitles are the titles of a series disc that look like its episodes, in the disc's order: those whose
// length is near typical (an episode's, in seconds; 0: the middle length of the titles of 8 minutes or more),
// leaving out a title that repeats the one before it (another way into the same episode). When most of them have
// chapters, one with none (a single chapter) is an extra of about an episode's length: a documentary, a commentary.
func (l *DVDLayout) EpisodeTitles(typical float64) []int {
	if l == nil {
		return nil
	}
	var long []float64
	for _, t := range l.Titles {
		if t.Duration >= 8*60 {
			long = append(long, t.Duration)
		}
	}
	if len(long) == 0 {
		return nil
	}
	if typical <= 0 {
		sort.Float64s(long)
		typical = long[len(long)/2]
	}
	// a Blu-ray's title put together from many more pieces than the others is a selection of scenes, not an episode
	clips := []int{}
	for _, t := range l.Titles {
		if t.Duration >= typical*0.6 && t.Duration <= typical*1.5 {
			clips = append(clips, t.Clips)
		}
	}
	sort.Ints(clips)
	pieces := 0
	if len(clips) > 0 {
		pieces = clips[(len(clips)-1)/2]*3 + 2
	}
	var out []int
	var last *DVDTitle
	for i := range l.Titles {
		t := &l.Titles[i]
		if l.extra(t) || t.Clips > pieces || t.Duration < typical*0.6 || t.Duration > typical*1.5 || t.Duration < 8*60 {
			continue
		}
		if last != nil && last.Set == t.Set && math.Abs(last.Duration-t.Duration) < 1 && len(last.Chapters) == len(t.Chapters) {
			continue
		}
		out = append(out, t.N)
		last = t
	}
	single := 0
	for _, n := range out {
		if len(l.Title(int64(n)).Chapters) <= 1 {
			single++
		}
	}
	if single > 0 && single*2 < len(out) {
		kept := out[:0]
		for _, n := range out {
			if len(l.Title(int64(n)).Chapters) > 1 {
				kept = append(kept, n)
			}
		}
		out = kept
	}
	return out
}

// PlayAll is the title that plays the episodes one after the other (its length within 3% of theirs together),
// or 0.
func (l *DVDLayout) PlayAll(episodes []int) int {
	if l == nil || len(episodes) < 2 {
		return 0
	}
	sum := 0.0
	in := map[int]bool{}
	for _, n := range episodes {
		in[n] = true
		sum += l.Title(int64(n)).Duration
	}
	for _, t := range l.Titles {
		if !in[t.N] && math.Abs(t.Duration-sum) <= sum*0.03 {
			return t.N
		}
	}
	return 0
}
