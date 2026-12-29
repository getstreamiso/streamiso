package app

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"streamiso/internal/domain"
)

// fakeFrames answers a dark still at the start of a chapter, a good one further in; it fails for "bad" images.
type fakeFrames struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeFrames) Frame(path string, from, to int64) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, path)
	f.mu.Unlock()
	if strings.Contains(path, "bad") {
		return nil, errors.New("encrypted")
	}
	if r := from % 10000; r == 0 || r == 1000 { // the start of a chapter
		return make([]byte, 100), nil // dark
	}
	return make([]byte, 5000), nil
}

type thumbLayouts struct{}

func (thumbLayouts) Layout(string) (*domain.DVDLayout, error) {
	return &domain.DVDLayout{Titles: []domain.DVDTitle{
		{N: 1, Duration: 3000, Spans: [][2]int64{{1000, 9000}, {10000, 19000}, {20000, 29000}, {30000, 39000}}},
		{N: 2, Duration: 10, Spans: [][2]int64{{40000, 41000}}},                  // too short
		{N: 3, Duration: 300, Spans: [][2]int64{{50000, 59000}, {60000, 69000}}}, // an extra: its middle
	}}, nil
}

func TestThumbs(t *testing.T) {
	good := &domain.Disc{ID: "g", Kind: "dvd", Title: "Good", Path: "/m/good.iso"}
	bad := &domain.Disc{ID: "b", Kind: "dvd", Title: "Bad", Path: "/m/bad.iso"}
	cd := &domain.Disc{ID: "c", Kind: "cd", Title: "CD"}
	cat := NewCatalog(discsScanner{bad, good, cd})
	cat.Get(true)
	frames := &fakeFrames{}
	covers := &memCovers{}
	th := NewThumbs(frames, thumbLayouts{}, covers, cat)

	layout, _ := thumbLayouts{}.Layout("")
	if made, pending := th.OfDisc(good, layout); len(made) != 0 || pending != 5 {
		t.Fatalf("before: %v, %d pending", made, pending)
	}
	th.Refill()
	if s := th.Status(); s["total"] != 10 || s["working"] != true {
		t.Fatalf("queued: %v", s)
	}
	th.Hurry("g") // its page opened: before the bad one, queued first
	go th.Run()
	deadline := time.Now().Add(3 * time.Second)
	for th.Status()["working"] == true && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if s := th.Status(); s["working"] != false || s["done"] != 10 {
		t.Fatalf("after: %v", s)
	}
	if frames.calls[0] != "/m/good.iso" {
		t.Errorf("the disc whose page opened was not first: %v", frames.calls[:3])
	}
	made, pending := th.OfDisc(good, layout)
	if len(made) != 5 || pending != 0 || made["t3"] == nil || made["t3c1"] != nil || made["t2"] != nil {
		t.Errorf("made: %v, %d pending", made, pending)
	}
	if n := len(covers.art["g.t1c1"]); n != 5000 {
		t.Errorf("chapter 1's still is the dark one: %d bytes", n)
	}
	// the bad disc: three failures, then its other stills are left (and not counted as pending)
	badCalls := 0
	for _, c := range frames.calls {
		if c == "/m/bad.iso" {
			badCalls++
		}
	}
	if _, pending := th.OfDisc(bad, layout); badCalls != 3 || pending != 0 {
		t.Errorf("the bad disc: %d tries, %d pending", badCalls, pending)
	}
	if s, _ := spanAt([][2]int64{{50000, 59000}, {60000, 69000}}, 0.5); s != [2]int64{60000, 69000} {
		t.Errorf("the middle: %v", s)
	}
	if !IsThumbName("t1c12") || !IsThumbName("t3") || IsThumbName("t0c1") || IsThumbName("backdrop") || IsThumbName("t1c1/../x") {
		t.Error("IsThumbName")
	}
}

// pickyFrames has a picture only where a chapter starts, and none in the chapters listed.
type pickyFrames struct {
	none  map[int64]bool
	calls int
}

func (f *pickyFrames) Frame(_ string, from, _ int64) ([]byte, error) {
	f.calls++
	if from%10000 != 0 || f.none[from] {
		return nil, errors.New("no whole picture there")
	}
	return make([]byte, 5000), nil
}

type galleryLayouts struct{}

// A film whose last chapter is a blink, and extras whose middle is inside a chapter.
func (galleryLayouts) Layout(string) (*domain.DVDLayout, error) {
	return &domain.DVDLayout{Titles: []domain.DVDTitle{
		{N: 1, Duration: 3000.25, Chapters: []float64{0, 600, 1200, 1800, 2400, 3000},
			Spans: [][2]int64{{10000, 19000}, {20000, 29000}, {30000, 39000}, {40000, 49000}, {50000, 59000}, {60000, 60100}}},
		{N: 2, Duration: 40, Spans: [][2]int64{{70000, 79000}}},
		{N: 3, Duration: 40, Spans: [][2]int64{{80000, 81000}, {90000, 99000}}},
	}}, nil
}

func TestThumbsMiddleWithoutPictureAndDamagedChapters(t *testing.T) {
	disc := &domain.Disc{ID: "g", Kind: "dvd", Title: "Gallery", Path: "/m/gallery.iso"}
	cat := NewCatalog(discsScanner{disc})
	cat.Get(true)
	// chapters 2 to 4 are damaged: three failures in a row, and the rest of the disc is still tried
	frames := &pickyFrames{none: map[int64]bool{20000: true, 30000: true, 40000: true}}
	covers := &memCovers{}
	th := NewThumbs(frames, galleryLayouts{}, covers, cat)
	layout, _ := galleryLayouts{}.Layout("")
	if _, pending := th.OfDisc(disc, layout); pending != 7 {
		t.Fatalf("%d stills wanted, not 7: the blink at the end has none", pending)
	}
	th.disc(disc)
	made, pending := th.OfDisc(disc, layout)
	if len(made) != 4 || pending != 0 {
		t.Fatalf("made: %v, %d pending", made, pending)
	}
	for _, name := range []string{"t1c1", "t1c5", "t2", "t3"} {
		if made[name] == nil {
			t.Errorf("no still %s", name)
		}
	}
	// after a restart the damaged ones are tried again, all of them: the disc has stills
	frames.calls = 0
	NewThumbs(frames, galleryLayouts{}, covers, cat).disc(disc)
	if frames.calls != 3 {
		t.Errorf("%d tries after a restart, not 3", frames.calls)
	}
}
