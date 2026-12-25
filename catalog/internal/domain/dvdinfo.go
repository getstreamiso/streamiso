package domain

// What a DVD's IFO files say about its titles (the film, the extras, the episodes), their chapters and the picture,
// sound and subtitles of each title set. The disc page shows it, and a title or chapter can be opened directly.

// DVDTitle is one title of a DVD.
type DVDTitle struct {
	N        int       `json:"n"`        // from 1, as the player numbers them
	Set      int       `json:"set"`      // its title set
	Angles   int       `json:"angles"`   // camera angles, 1 for most
	Duration float64   `json:"duration"` // seconds
	Chapters []float64 `json:"chapters"` // where each chapter starts, in seconds from the title's start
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
