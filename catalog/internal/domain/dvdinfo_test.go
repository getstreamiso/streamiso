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

func TestEgg(t *testing.T) {
	l := &DVDLayout{MenusRead: true, Titles: []DVDTitle{
		{N: 1, Duration: 5000, Refs: []TitleRef{{}}},
		{N: 2, Duration: 60},
		{N: 3, Duration: 90, Refs: []TitleRef{{Button: true, Hidden: true}}},
		{N: 4, Duration: 90, Refs: []TitleRef{{Button: true, Hidden: true}, {Button: true}}},
		{N: 5, Duration: 1},
	}}
	want := []string{"", EggUnreferenced, EggHiddenButton, "", ""}
	for i, w := range want {
		if got := l.Egg(&l.Titles[i]); got != w {
			t.Errorf("title %d: %q, want %q", i+1, got, w)
		}
	}
	l.MenusRead = false
	if got := l.Egg(&l.Titles[1]); got != "" {
		t.Errorf("an egg without the menus read: %q", got)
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
