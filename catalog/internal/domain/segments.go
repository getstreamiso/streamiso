package domain

import "sort"

// Segment is where a DVD or Blu-ray title's opening and end credits are, in seconds from its start, for the player's "Skip
// opening" and "Skip credits". IntroEnd 0: no opening found; Credits 0: no credits found. Next is the title
// after it among the disc's episodes (0: none, the disc ends after it).
type Segment struct {
	IntroStart float64 `json:"intro_start"`
	IntroEnd   float64 `json:"intro_end"`
	Credits    float64 `json:"credits"`
	Next       int     `json:"next"`
	// IntroChapter is the chapter that starts where the opening ends (from 1; 0: none does): a DVD goes to a
	// chapter more surely than to a second on its edge
	IntroChapter int `json:"intro_chapter"`
}

// The openings and credits found by sound: how long they may be, the gap inside an opening that still joins its
// pieces (a part each episode has its own of, as a different gag), and how near a chapter's mark a piece's edge
// moves to it.
const (
	MinIntro   = 15.0
	MaxIntro   = 180.0
	introGap   = 20.0
	chapterPad = 3.0
)

// Opening joins the pieces of a title's opening that its comparison with other episodes found (each the same
// sound as in one of them, as start and end seconds): those close together become one, the longest of them is
// the opening, with its edges moved to the chapter marks next to them.
func Opening(pieces [][2]float64, chapters []float64) (start, end float64, ok bool) {
	if len(pieces) == 0 {
		return 0, 0, false
	}
	sorted := append([][2]float64(nil), pieces...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i][0] < sorted[j][0] })
	var best, cur [2]float64
	cur = sorted[0]
	for _, p := range sorted[1:] {
		if p[0] <= cur[1]+introGap {
			cur[1] = max(cur[1], p[1])
			continue
		}
		if cur[1]-cur[0] > best[1]-best[0] {
			best = cur
		}
		cur = p
	}
	if cur[1]-cur[0] > best[1]-best[0] {
		best = cur
	}
	start, end = snap(best[0], chapters), snap(best[1], chapters)
	if start <= chapterPad {
		start = 0
	}
	if end-start < MinIntro || end-start > MaxIntro {
		return 0, 0, false
	}
	return start, end, true
}

// CreditsAt is where a title's end credits start: the earliest piece the end of other episodes shares with it
// (moved to a chapter's mark next to it), else its last chapter when that is short (at most 3 minutes and a
// sixth of an episode; for a film, between 30 seconds and 10 minutes).
func CreditsAt(pieces [][2]float64, chapters []float64, duration float64, film bool) (float64, bool) {
	best := -1.0
	for _, p := range pieces {
		if p[1]-p[0] >= MinIntro && (best < 0 || p[0] < best) {
			best = p[0]
		}
	}
	if best > 0 {
		return snap(best, chapters), true
	}
	if len(chapters) < 3 || duration <= 0 {
		return 0, false
	}
	last := chapters[len(chapters)-1]
	if duration-last < 1 && len(chapters) > 3 { // a mark at the very end
		last = chapters[len(chapters)-2]
	}
	length := duration - last
	if film {
		if duration >= 40*60 && length >= 30 && length <= 600 {
			return last, true
		}
		return 0, false
	}
	if length >= 20 && length <= 180 && length <= duration/6 {
		return last, true
	}
	return 0, false
}

// snap moves t to the chapter mark within chapterPad of it, if there is one.
func snap(t float64, chapters []float64) float64 {
	for _, c := range chapters {
		if c-t <= chapterPad && t-c <= chapterPad {
			return c
		}
	}
	return t
}
