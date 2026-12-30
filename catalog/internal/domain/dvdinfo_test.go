package domain

import (
	"reflect"
	"testing"
)

func TestFirstChapter(t *testing.T) {
	cases := []struct {
		t    DVDTitle
		want int64
	}{
		{DVDTitle{Duration: 1167.1, Chapters: []float64{0, 0.4, 32.4, 54.4}}, 2}, // a stub first
		{DVDTitle{Duration: 3441, Chapters: []float64{0, 363.5}}, 1},
		{DVDTitle{Duration: 2, Chapters: []float64{0, 0.5, 1, 1.5}}, 1}, // only stubs
		{DVDTitle{Duration: 30, Chapters: []float64{0, 0.2, 0.6, 10}}, 3},
		{DVDTitle{Duration: 10}, 1},
	}
	for _, c := range cases {
		if got := c.t.FirstChapter(); got != c.want {
			t.Errorf("%v: %d, want %d", c.t.Chapters, got, c.want)
		}
	}
}

func TestEpisodeTitles(t *testing.T) {
	ep := func(n, set int, d float64, chapters int) DVDTitle {
		return DVDTitle{N: n, Set: set, Duration: d, Chapters: make([]float64, chapters)}
	}
	l := &DVDLayout{Titles: []DVDTitle{
		ep(1, 1, 4*1320, 24), // play all
		ep(2, 1, 1320, 6),
		ep(3, 1, 1320, 6), // the same episode again
		ep(4, 1, 1290, 6),
		ep(5, 2, 1350, 5),
		ep(6, 2, 1305, 6),
		ep(7, 3, 300, 1), // an extra
		ep(8, 3, 20, 1),
		ep(9, 3, 1024, 1), // an extra of about an episode's length, in one chapter
	}}
	got := l.EpisodeTitles(0)
	if want := []int{2, 4, 5, 6}; !reflect.DeepEqual(got, want) {
		t.Fatalf("episodes %v, want %v", got, want)
	}
	if n := l.PlayAll(got); n != 1 {
		t.Errorf("play all: %d", n)
	}
	// TMDB's runtime of 45 minutes: none of these
	if got := l.EpisodeTitles(45 * 60); got != nil {
		t.Errorf("episodes of 45 min: %v", got)
	}
	// episodes of a single chapter each are still episodes
	if got := (&DVDLayout{Titles: []DVDTitle{ep(1, 1, 1320, 1), ep(2, 1, 1300, 1), ep(3, 1, 1310, 1)}}).EpisodeTitles(0); len(got) != 3 {
		t.Errorf("episodes of one chapter: %v", got)
	}
	if got := (&DVDLayout{Titles: []DVDTitle{ep(1, 1, 300, 1)}}).EpisodeTitles(0); got != nil {
		t.Errorf("episodes of a disc of extras: %v", got)
	}
}

func TestTrackLang(t *testing.T) {
	s := DVDSet{Audio: []DVDAudio{{Lang: "en"}, {Lang: ""}}, Subtitles: []DVDSubtitle{{Lang: "pt"}}}
	cases := []struct {
		audio bool
		id    int64
		want  string
		ok    bool
	}{
		{true, 0xBD80, "en", true}, {true, 0xBD81, "", false}, {true, 0xBD82, "", false}, {true, 0xC0, "en", true},
		{true, 0xBD88, "en", true}, {false, 0xBD20, "pt", true}, {false, -1, SubtitlesOff, true}, {false, 0xBD80, "", false},
	}
	for _, c := range cases {
		if got, ok := s.TrackLang(c.audio, c.id); got != c.want || ok != c.ok {
			t.Errorf("TrackLang(%v, %#x) = %q, %v; want %q, %v", c.audio, c.id, got, ok, c.want, c.ok)
		}
	}
	if (DiscLangs{Menu: "pt", Audio: "pt", Subtitles: "off"}).Check() != nil || (DiscLangs{Subtitles: "none"}).Check() == nil ||
		(DiscLangs{Menu: "Pt1"}).Check() == nil {
		t.Error("Check")
	}
}

// titled is a title of the image's set 1, d seconds long, whose chapters start at the given places (in MB): one of a
// place ending in 9 is a stub.
func titled(n int, d float64, starts ...int64) DVDTitle {
	t := DVDTitle{N: n, Set: 1, Duration: d, Chapters: make([]float64, len(starts))}
	for _, s := range starts {
		size := int64(1 << 20)
		if s%10 == 9 {
			size = 1 << 10
		}
		t.Spans = append(t.Spans, [2]int64{s << 20, s<<20 + size - 1})
	}
	return t
}

func TestEpisodeTitlesByTheirVideo(t *testing.T) {
	l := &DVDLayout{Titles: []DVDTitle{
		titled(1, 4*1380, 300, 310, 320, 330, 100, 110, 120, 130, 200, 210, 220, 230), // plays 4, 2 and 3
		titled(2, 1380, 100, 110, 120, 130),
		titled(3, 1380, 200, 210, 220, 230), // as long as 2, but another episode
		titled(4, 1390, 300, 310, 320, 330),
		titled(5, 1380, 100, 110, 120, 130, 999),                                         // 2 again, with a moment of its own at the end
		titled(6, 1390, 300, 310, 320, 330),                                              // 4 again
		titled(7, 1381, 400, 410, 420, 430),                                              // not in title 1, but an episode
		titled(8, 1300, 500),                                                             // a documentary
		titled(9, 1200, 600, 601, 602, 603, 604, 605, 606, 607, 608, 610, 611, 612, 613), // deleted scenes
	}}
	if got, want := l.EpisodeTitles(1380), []int{4, 2, 3, 7}; !reflect.DeepEqual(got, want) {
		t.Errorf("episodes %v, want %v", got, want)
	}
	for n, want := range map[int]int{1: 1, 2: 2, 3: 3, 5: 2, 6: 4, 7: 7, 99: 99} {
		if got := l.RepeatOf(n); got != want {
			t.Errorf("title %d repeats %d, want %d", n, got, want)
		}
	}
}
