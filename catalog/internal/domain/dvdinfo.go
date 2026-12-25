package domain

import (
	"math"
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
	// Refs are the commands of the disc that open the title: of its menus' buttons, and of its program chains
	Refs []TitleRef `json:"-"`
	// Spans are where each chapter's video is in the image: its first and last byte (for a frame of it)
	Spans [][2]int64 `json:"-"`
}

// TitleRef is one command that opens a title.
type TitleRef struct {
	Button bool // a menu button's (else a program chain's: before, after or in a cell)
	// Hidden: a button that no arrow leads to (and the menu does not start on), or a tiny one
	Hidden bool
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
}

// DVDSubtitle is one subtitle track of a title set.
type DVDSubtitle struct {
	Lang string `json:"lang"`
	Kind string `json:"kind"` // "", "captions", "forced", "commentary", "children", "large"
}

// DVDSet is what a title set holds besides its titles.
type DVDSet struct {
	Video     DVDVideo      `json:"video"`
	Audio     []DVDAudio    `json:"audio"`
	Subtitles []DVDSubtitle `json:"subtitles"`
}

// Title is the title numbered n (from 1), or nil.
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

func (l *DVDLayout) Title(n int64) *DVDTitle {
	if l == nil || n < 1 || int(n) > len(l.Titles) {
		return nil
	}
	return &l.Titles[n-1]
}

// MainTitle is the number of the longest title (the film, mostly), 0 when there is none.
func (l *DVDLayout) MainTitle() int {
	best, n := 0.0, 0
	if l == nil {
		return 0
	}
	for _, t := range l.Titles {
		if t.Duration > best {
			best, n = t.Duration, t.N
		}
	}
	return n
}

// Why a title looks like an easter egg: a title of two seconds or more that no command of the disc opens, or that
// only hidden buttons open (see TitleRef). It is a guess: a disc can open a title in ways this does not follow
// (a register set by a button and read by another chain, for one), and a leftover title is not always a hidden one.
const (
	EggUnreferenced = "unreferenced"
	EggHiddenButton = "hidden_button"
)

// Egg is why title t looks like an easter egg, or "" (see EggUnreferenced).
func (l *DVDLayout) Egg(t *DVDTitle) string {
	if l == nil || !l.MenusRead || t.Duration < 2 {
		return ""
	}
	if len(t.Refs) == 0 {
		return EggUnreferenced
	}
	for _, r := range t.Refs {
		if !r.Button || !r.Hidden {
			return ""
		}
	}
	return EggHiddenButton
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
	var out []int
	var last *DVDTitle
	for i := range l.Titles {
		t := &l.Titles[i]
		if t.Duration < typical*0.6 || t.Duration > typical*1.5 || t.Duration < 8*60 {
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
