package logbook

import (
	"bytes"
	"testing"
)

func TestBook(t *testing.T) {
	var out bytes.Buffer
	b := New(3, &out)
	b.Write([]byte("2026/12/26 23:00:00 StreamISO catalog listening\n"))
	b.Write([]byte("2026/12/26 23:00:01 WARNING: The task updates failed: HTTP Error 403\n2026/12/26 23:00:02 half"))
	b.Write([]byte(" a line\n"))
	if out.String() == "" {
		t.Error("nothing passed on")
	}
	all := b.Lines("")
	if len(all) != 3 || all[0].Text != "half a line" || all[1].Level != Warning || all[2].Text != "StreamISO catalog listening" {
		t.Errorf("%+v", all)
	}
	b.Write([]byte("http: panic serving 1.2.3.4: boom\n")) // the oldest goes
	if got := b.Lines(Warning); len(got) != 2 || got[0].Level != Error || got[1].Level != Warning {
		t.Errorf("problems: %+v", got)
	}
	if got := b.Lines(""); len(got) != 3 || got[2].Level != Warning {
		t.Errorf("ring: %+v", got)
	}
}
