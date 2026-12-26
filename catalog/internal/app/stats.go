package app

import (
	"sort"
	"time"

	"streamiso/internal/domain"
)

// The statistics: what was watched, when and by whom, counted from the activity log's plays (a disc or a
// playlist opened) and finished DVDs. They reach as far back as the log keeps (the settings' ActivityDays).

// StatsPeriods are the periods the statistics can cover, in days.
var StatsPeriods = []int{7, 30, 90}

// statsTop is how many discs the statistics rank.
const statsTop = 10

type StatsDay struct {
	Day      string `json:"day"` // YYYY-MM-DD, in the viewer's time zone
	Plays    int    `json:"plays"`
	Finished int    `json:"finished"`
}

type StatsUser struct {
	UserID   int64  `json:"user_id"`
	User     string `json:"user"`
	Plays    int    `json:"plays"`
	Finished int    `json:"finished"`
}

type StatsDisc struct {
	Disc     string `json:"disc"`
	Title    string `json:"title"`
	Plays    int    `json:"plays"`
	Finished int    `json:"finished"`
	Viewers  int    `json:"viewers"` // how many users played it
}

type Stats struct {
	Days     int         `json:"days"`
	Kept     int         `json:"kept"` // how many days the log keeps: the statistics reach no further
	Plays    int         `json:"plays"`
	Finished int         `json:"finished"`
	Viewers  int         `json:"viewers"` // users who played something
	Titles   int         `json:"titles"`  // discs played
	ByDay    []StatsDay  `json:"by_day"`  // every day of the period, oldest first
	ByHour   [24]int     `json:"by_hour"` // plays by the hour of the day
	Users    []StatsUser `json:"users"`   // most plays first
	Discs    []StatsDisc `json:"discs"`   // most plays first, statsTop at most
}

// Stats counts the last days (one of StatsPeriods) up to now; tz is the viewer's offset from UTC in minutes, as
// JavaScript's getTimezoneOffset gives it (positive west of Greenwich).
func (l *ActivityLog) Stats(days, tz int, at time.Time) (*Stats, error) {
	zone := time.FixedZone("", -tz*60)
	today := at.In(zone)
	first := time.Date(today.Year(), today.Month(), today.Day()-days+1, 0, 0, 0, 0, zone)
	lines, err := l.store.ActivitySince(first.Unix(), []string{domain.ActivityPlay, domain.ActivityFinished})
	if err != nil {
		return nil, err
	}
	return countStats(lines, days, first, zone, max(l.days(), 1)), nil
}

func countStats(lines []domain.Activity, days int, first time.Time, zone *time.Location, kept int) *Stats {
	s := &Stats{Days: days, Kept: kept, ByDay: make([]StatsDay, days), Users: []StatsUser{}, Discs: []StatsDisc{}}
	index := map[string]int{}
	for i := range s.ByDay {
		d := first.AddDate(0, 0, i).Format("2006-01-02")
		s.ByDay[i].Day, index[d] = d, i
	}
	users := map[int64]*StatsUser{}
	discs := map[string]*StatsDisc{}
	viewers := map[string]map[int64]bool{}
	for _, a := range lines {
		t := time.Unix(a.At, 0).In(zone)
		i, ok := index[t.Format("2006-01-02")]
		if !ok {
			continue
		}
		u := users[a.UserID]
		if u == nil {
			u = &StatsUser{UserID: a.UserID}
			users[a.UserID] = u
		}
		u.User = a.User // the newest name
		var d *StatsDisc
		if a.Disc != "" {
			if d = discs[a.Disc]; d == nil {
				d = &StatsDisc{Disc: a.Disc}
				discs[a.Disc], viewers[a.Disc] = d, map[int64]bool{}
			}
			d.Title = a.Title
		}
		if a.Kind == domain.ActivityFinished {
			s.Finished++
			s.ByDay[i].Finished++
			u.Finished++
			if d != nil {
				d.Finished++
			}
			continue
		}
		s.Plays++
		s.ByDay[i].Plays++
		s.ByHour[t.Hour()]++
		u.Plays++
		if d != nil {
			d.Plays++
			viewers[a.Disc][a.UserID] = true
		}
	}
	for _, u := range users {
		if u.Plays > 0 {
			s.Viewers++
		}
		s.Users = append(s.Users, *u)
	}
	sort.Slice(s.Users, func(i, j int) bool {
		a, b := s.Users[i], s.Users[j]
		if a.Plays != b.Plays {
			return a.Plays > b.Plays
		}
		if a.Finished != b.Finished {
			return a.Finished > b.Finished
		}
		return a.User < b.User
	})
	for id, d := range discs {
		d.Viewers = len(viewers[id])
		if d.Plays > 0 {
			s.Titles++
		}
		s.Discs = append(s.Discs, *d)
	}
	sort.Slice(s.Discs, func(i, j int) bool {
		a, b := s.Discs[i], s.Discs[j]
		if a.Plays != b.Plays {
			return a.Plays > b.Plays
		}
		if a.Finished != b.Finished {
			return a.Finished > b.Finished
		}
		return a.Title < b.Title
	})
	if len(s.Discs) > statsTop {
		s.Discs = s.Discs[:statsTop]
	}
	return s
}
