package domain

import (
	"testing"
	"time"
)

func TestTaskTriggers(t *testing.T) {
	good := []TaskTrigger{{Kind: TriggerInterval, Hours: 6}, {Kind: TriggerDaily, At: "03:00"}, {Kind: TriggerStartup}, {Kind: TriggerAfterScan}}
	if ve := CheckTriggers(good); ve != nil {
		t.Errorf("good triggers: %v", ve)
	}
	for _, bad := range [][]TaskTrigger{
		{{Kind: TriggerInterval}}, {{Kind: TriggerInterval, Hours: 721}}, {{Kind: TriggerDaily, At: "24:00"}},
		{{Kind: TriggerDaily, At: "3:00"}}, {{Kind: "weekly"}},
		{{Kind: TriggerStartup}, {Kind: TriggerStartup, Hours: 3}}, // the same twice (hours means nothing here)
	} {
		if CheckTriggers(bad) == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	if got := NormalTriggers([]TaskTrigger{{Kind: TriggerStartup, Hours: 3, At: "01:00"}}); got[0] != (TaskTrigger{Kind: TriggerStartup}) {
		t.Errorf("normal: %v", got)
	}

	at := func(s string) time.Time { v, _ := time.ParseInLocation("2006-01-02 15:04", s, time.Local); return v }
	cases := []struct {
		tr    TaskTrigger
		since string
		want  string
	}{
		{TaskTrigger{Kind: TriggerInterval, Hours: 6}, "2026-12-25 10:00", "2026-12-25 16:00"},
		{TaskTrigger{Kind: TriggerDaily, At: "03:00"}, "2026-12-25 02:00", "2026-12-25 03:00"},
		{TaskTrigger{Kind: TriggerDaily, At: "03:00"}, "2026-12-25 03:00", "2026-12-26 03:00"},
		{TaskTrigger{Kind: TriggerDaily, At: "03:00"}, "2026-12-25 03:05", "2026-12-26 03:00"},
	}
	for _, c := range cases {
		if got := c.tr.Next(at(c.since)); !got.Equal(at(c.want)) {
			t.Errorf("%v after %s: %v, want %s", c.tr, c.since, got, c.want)
		}
	}
	if !(TaskTrigger{Kind: TriggerStartup}).Next(at("2026-12-25 10:00")).IsZero() {
		t.Error("startup has a time")
	}
}

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.8.0", "0.7.0", true}, {"0.7.0", "0.7.0", false}, {"0.7.1", "0.7.0", true}, {"0.10.0", "0.9.9", true},
		{"v1.0", "0.9.0", true}, {"0.6.9", "0.7.0", false}, {"", "0.7.0", false}, {"next", "0.7.0", false},
	} {
		if got := NewerVersion(c.a, c.b); got != c.want {
			t.Errorf("NewerVersion(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
