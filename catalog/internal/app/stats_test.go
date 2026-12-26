package app

import (
	"testing"
	"time"

	"streamiso/internal/domain"
)

func TestCountStats(t *testing.T) {
	zone := time.FixedZone("", -3*3600) // Brasília
	first := time.Date(2026, 12, 20, 0, 0, 0, 0, zone)
	at := func(day, hour int) int64 { return time.Date(2026, 12, day, hour, 30, 0, 0, zone).Unix() }
	lines := []domain.Activity{
		{At: at(20, 21), UserID: 1, User: "Ana", Kind: "play", Disc: "heat", Title: "Heat"},
		{At: at(20, 23), UserID: 1, User: "Ana", Kind: "finished", Disc: "heat", Title: "Heat"},
		{At: at(21, 20), UserID: 2, User: "Bia", Kind: "play", Disc: "heat", Title: "Heat"},
		{At: at(21, 21), UserID: 2, User: "Bia", Kind: "play", Disc: "up", Title: "Up"},
		{At: at(22, 9), UserID: 2, User: "Bia R.", Kind: "play"},         // a playlist: no disc
		{At: at(26, 1), UserID: 1, User: "Ana", Kind: "play", Disc: "x"}, // past the period
	}
	s := countStats(lines, 3, first, zone, 90)
	if s.Plays != 4 || s.Finished != 1 || s.Viewers != 2 || s.Titles != 2 {
		t.Errorf("totals: %+v", s)
	}
	if len(s.ByDay) != 3 || s.ByDay[0] != (StatsDay{"2026-12-20", 1, 1}) || s.ByDay[1].Plays != 2 || s.ByDay[2].Plays != 1 {
		t.Errorf("by day: %+v", s.ByDay)
	}
	if s.ByHour[21] != 2 || s.ByHour[20] != 1 || s.ByHour[9] != 1 || s.ByHour[23] != 0 {
		t.Errorf("by hour: %v", s.ByHour)
	}
	if len(s.Users) != 2 || s.Users[0].User != "Bia R." || s.Users[0].Plays != 3 || s.Users[1].Finished != 1 {
		t.Errorf("users: %+v", s.Users)
	}
	if len(s.Discs) != 2 || s.Discs[0] != (StatsDisc{"heat", "Heat", 2, 1, 2}) || s.Discs[1].Disc != "up" {
		t.Errorf("discs: %+v", s.Discs)
	}
}
