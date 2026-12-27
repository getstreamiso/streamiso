package media

import (
	"os"
	"testing"
	"time"

	"streamiso/internal/domain"
	"streamiso/internal/fingerprint"
)

// window is the chapters' bytes from the one holding from (seconds) to the one holding to, and the second the
// first of them starts at.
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

// Finds the opening and the end credits of a real series DVD's episodes (DVD_ISO=... go test -run TestRealSegments -v).
func TestRealSegments(t *testing.T) {
	p := os.Getenv("DVD_ISO")
	if p == "" {
		t.Skip("no DVD_ISO")
	}
	l, err := ReadDVDLayout(p, "pt")
	if err != nil {
		t.Fatal(err)
	}
	f := NewFrames()
	eps := l.EpisodeTitles(0)
	type ep struct {
		n                int
		intro, credits   fingerprint.Print
		at0, at1, length float64
	}
	var list []ep
	for _, n := range eps {
		ti := l.Title(int64(n))
		began := time.Now()
		s0, at0 := window(ti, 0, 600)
		s1, at1 := window(ti, ti.Duration-300, ti.Duration)
		a, err := f.Sound(p, s0, 600, fingerprint.Rate)
		if err != nil {
			t.Fatal(err)
		}
		b, err := f.Sound(p, s1, ti.Duration-at1, fingerprint.Rate)
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, ep{n, fingerprint.Of(a), fingerprint.Of(b), at0, at1, ti.Duration})
		t.Logf("title %d: %.0f s, chapters %v; sound %.0f+%.0f s in %v", n, ti.Duration, ti.Chapters,
			float64(len(a))/fingerprint.Rate, float64(len(b))/fingerprint.Rate, time.Since(began).Round(time.Millisecond))
	}
	min := int(15 / fingerprint.Step)
	for i := range list {
		for j := i + 1; j < len(list); j++ {
			began := time.Now()
			s := fingerprint.Longest(list[i].intro, list[j].intro, min)
			c := fingerprint.Longest(list[i].credits, list[j].credits, min)
			st := fingerprint.Step
			t.Logf("%d~%d: opening %.1f-%.1f / %.1f-%.1f; credits %.1f-%.1f / %.1f-%.1f (of %.0f/%.0f) in %v",
				list[i].n, list[j].n,
				list[i].at0+float64(s.A)*st, list[i].at0+float64(s.A+s.Len)*st, list[j].at0+float64(s.B)*st, list[j].at0+float64(s.B+s.Len)*st,
				list[i].at1+float64(c.A)*st, list[i].at1+float64(c.A+c.Len)*st, list[j].at1+float64(c.B)*st, list[j].at1+float64(c.B+c.Len)*st,
				list[i].length, list[j].length, time.Since(began).Round(time.Millisecond))
		}
	}
}
