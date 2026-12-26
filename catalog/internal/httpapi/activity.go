package httpapi

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	"streamiso/internal/app"
	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// UseActivity gives the server the activity log, which its handlers write and GET /api/activity reads.
func (s *Server) UseActivity(l *app.ActivityLog) { s.activity = l }

// record writes a line of the activity log for what the request's user did.
func (s *Server) record(r *http.Request, kind string, d *domain.Disc, detail string) {
	s.activity.Record(userOf(r), kind, d, detail, client(r, ""))
}

func (s *Server) recordWatched(r *http.Request, d *domain.Disc, watched bool) {
	if watched {
		s.record(r, domain.ActivityWatched, d, "")
	} else {
		s.record(r, domain.ActivityUnwatched, d, "")
	}
}

// handleActivity reads the activity log, newest first: ?before=<id> for older lines, ?user=<id> and ?kind=
// to filter, ?limit= (at most 200). Gives {"lines": [...], "more": bool, "kinds": [...]}; a line's title is the
// disc's title now, while the disc is still in the libraries.
func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	num := func(k string) int64 { n, _ := strconv.ParseInt(q.Get(k), 10, 64); return n }
	kind := q.Get("kind")
	if kind != "" && !slices.Contains(domain.ActivityKinds, kind) {
		jsonError(w, 400, "bad_kind", "No such kind of activity")
		return
	}
	if s.activity == nil {
		writeJSON(w, 200, map[string]any{"lines": []any{}, "more": false, "kinds": domain.ActivityKinds})
		return
	}
	lines, more, err := s.activity.Lines(domain.ActivityFilter{Before: num("before"), UserID: num("user"), Kind: kind,
		Limit: int(num("limit"))})
	if err != nil {
		panic(err)
	}
	uid := userOf(r).ID
	for i, a := range lines {
		if a.Disc == "" || s.catalog == nil {
			continue
		}
		if d := s.catalog.Get(false).Get(a.Disc); d != nil {
			if title := compat.Str(s.library.View(d, uid)["title"]); title != "" {
				lines[i].Title = title
			}
		}
	}
	writeJSON(w, 200, map[string]any{"lines": lines, "more": more, "kinds": domain.ActivityKinds})
}

// handleStats gives the statistics (see app.Stats): ?days= one of app.StatsPeriods (30 by default), ?tz= the
// viewer's offset from UTC in minutes (as JavaScript's getTimezoneOffset). A disc's title is its title now,
// while it is still in the libraries.
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	days := 30
	if v := q.Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || !slices.Contains(app.StatsPeriods, n) {
			jsonError(w, 400, "bad_period", "No such period")
			return
		}
		days = n
	}
	tz, _ := strconv.Atoi(q.Get("tz"))
	if tz < -14*60 || tz > 14*60 {
		tz = 0
	}
	if s.activity == nil {
		jsonError(w, 404, "no_stats", "No statistics")
		return
	}
	st, err := s.activity.Stats(days, tz, time.Now())
	if err != nil {
		panic(err)
	}
	uid := userOf(r).ID
	for i, d := range st.Discs {
		if s.catalog == nil {
			break
		}
		if disc := s.catalog.Get(false).Get(d.Disc); disc != nil {
			if title := compat.Str(s.library.View(disc, uid)["title"]); title != "" {
				st.Discs[i].Title = title
			}
		}
	}
	writeJSON(w, 200, map[string]any{"stats": st, "periods": app.StatsPeriods})
}
