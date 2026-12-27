package domain

import "testing"

func TestOpening(t *testing.T) {
	chapters := []float64{0, 80.6, 371.2, 489.8, 990.5, 1267.4, 1375}
	// The Simpsons, season 4, disc 1, title 1: the pieces its comparisons found
	s, e, ok := Opening([][2]float64{{43.2, 80.5}, {0.8, 26.1}}, chapters)
	if !ok || s != 0 || e != 80.6 {
		t.Errorf("joined: %v-%v %v", s, e, ok)
	}
	if _, _, ok := Opening([][2]float64{{100, 110}}, chapters); ok {
		t.Error("too short")
	}
	if _, _, ok := Opening(nil, chapters); ok {
		t.Error("nothing")
	}
	// two far apart: the longer one
	s, e, _ = Opening([][2]float64{{120, 150}, {400, 470}}, nil)
	if s != 400 || e != 470 {
		t.Errorf("the longer: %v-%v", s, e)
	}
}

func TestCreditsAt(t *testing.T) {
	chapters := []float64{0, 80.1, 225.6, 482.2, 1029.6, 1289.3, 1379.8}
	if c, ok := CreditsAt([][2]float64{{1346.6, 1364.0}}, chapters, 1380, false); !ok || c != 1346.6 {
		t.Errorf("by sound: %v %v", c, ok)
	}
	// no sound found: the last chapter, 90 s (the mark at the very end left out)
	if c, ok := CreditsAt(nil, chapters, 1380, false); !ok || c != 1289.3 {
		t.Errorf("by chapter: %v %v", c, ok)
	}
	if _, ok := CreditsAt(nil, []float64{0, 600, 1000}, 1380, false); ok {
		t.Error("a long last chapter is no credits")
	}
	if c, ok := CreditsAt(nil, []float64{0, 1200, 3600, 6900}, 7200, true); !ok || c != 6900 {
		t.Errorf("a film: %v %v", c, ok)
	}
	if _, ok := CreditsAt(nil, []float64{0, 1200, 3600, 7190}, 7200, true); ok {
		t.Error("a film's 10 s chapter")
	}
}
