package playerapi

import "testing"

func TestParseBluray(t *testing.T) {
	// the longest is an extra with no subtitles; the film has more languages
	l, err := parseBluray([]byte(`{"titles":[
		{"playlist":10,"duration":2919,"angles":1,"chapters":[0,305],"audio":[{"lang":"eng"}],"subtitles":[]},
		{"playlist":800,"duration":2885,"angles":1,"chapters":[0,305.5],"audio":[{"codec":"DTS-HD MA","channels":6,"lang":"eng"}],"subtitles":[{"lang":"por"},{"lang":"spa"}]},
		{"playlist":451,"duration":1809,"clips":18,"chapters":[0,93],"audio":[{"lang":"eng"}],"subtitles":[{"lang":"por"},{"lang":"spa"}]},
		{"playlist":801,"duration":2656,"angles":1,"chapters":[0,300],"audio":[{"lang":"eng"}],"subtitles":[{"lang":"por"},{"lang":"spa"}]},
		{"playlist":802,"duration":2656.2,"angles":1,"chapters":[0,300],"audio":[{"lang":"eng"}],"subtitles":[{"lang":"por"},{"lang":"spa"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if m := l.MainTitle(); m != 2 {
		t.Errorf("main title %d", m)
	}
	if e := l.EpisodeTitles(0); len(e) != 3 || e[0] != 2 || e[1] != 4 || e[2] != 5 {
		t.Errorf("episodes %v", e)
	}
	if s := l.Titles[1].Spans[1]; s != [2]int64{800*playlistSpan + 305500, 800*playlistSpan + 2885000} {
		t.Errorf("span %v", s)
	}
	if l.Sets[2].Subtitles[0].Lang != "pt" {
		t.Errorf("language %q", l.Sets[2].Subtitles[0].Lang)
	}
	if _, err := parseBluray([]byte(`{"titles":[]}`)); err == nil {
		t.Error("no titles, no error")
	}
}
