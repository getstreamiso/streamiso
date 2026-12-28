package media

import (
	"encoding/json"
	"os"
	"testing"
)

// Prints what a real DVD image's IFO files say (DVD_ISO=/path/to.iso go test -run TestRealDVD -v).
func TestRealDVD(t *testing.T) {
	p := os.Getenv("DVD_ISO")
	if p == "" {
		t.Skip("no DVD_ISO")
	}
	l, err := ReadDVDLayout(p, "pt")
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.MarshalIndent(l, "", " ")
	t.Logf("%s\nmain: %d", out, l.MainTitle())
	for i := range l.Titles {
		ti := &l.Titles[i]
		t.Logf("title %d: %.0f s, spans %v", ti.N, ti.Duration, ti.Spans)
	}
	t.Logf("episodes: %v", l.EpisodeTitles(0))
}
