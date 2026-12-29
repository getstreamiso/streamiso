package httpapi

import (
	"encoding/json"
	"io"
	"testing"
	"time"

	"streamiso/internal/app"
	"streamiso/internal/config"
	"streamiso/internal/domain"
	"streamiso/internal/logbook"
)

func TestActivityLog(t *testing.T) {
	s, db := newAuthServerDB(t, config.Config{})
	activity := app.NewActivityLog(db, db, func() int { return s.settings.Get().ActivityDays })
	s.accounts.UseActivity(activity)
	s.UseActivity(activity)
	h := s.Handler()
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"ana","name":"Ana","password":"secret-longer"}`, "")
	call(h, "POST", "/api/users", `{"username":"bia","name":"Bia","password":"pass1-longer"}`, admin)
	call(h, "POST", "/api/auth/login", `{"username":"bia","password":"wrong"}`, "")
	_, _, bia := call(h, "POST", "/api/auth/login", `{"username":"bia","password":"pass1-longer"}`, "")
	call(h, "PUT", "/api/settings", `{"activity_days":30}`, admin)

	read := func(query, cookie string) (int, []domain.Activity, bool) {
		code, body, _ := call(h, "GET", "/api/activity"+query, "", cookie)
		var out struct {
			Lines []domain.Activity `json:"lines"`
			More  bool              `json:"more"`
		}
		_ = json.Unmarshal([]byte(body), &out)
		return code, out.Lines, out.More
	}
	if code, _, _ := read("", bia); code != 403 {
		t.Errorf("Bia reading the log: %d", code)
	}
	_, lines, _ := read("", admin)
	kinds := []string{}
	for _, a := range lines {
		kinds = append(kinds, a.Kind+":"+a.User+":"+a.Detail)
	}
	want := []string{"settings:Ana:", "login:Bia:web", "login_failed:bia:web", "user_created:Ana:Bia", "login:Ana:web"}
	if len(kinds) != len(want) {
		t.Fatalf("lines %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Errorf("line %d: %s, want %s", i, kinds[i], want[i])
		}
	}
	if lines[2].UserID != 0 || lines[1].UserID == 0 || lines[1].Addr == "" {
		t.Errorf("who: %+v %+v", lines[2], lines[1])
	}
	// a page, then the older lines; a filter by kind and by user
	_, page, more := read("?limit=2", admin)
	_, older, _ := read("?limit=2&before="+itoa(page[1].ID), admin)
	if len(page) != 2 || !more || len(older) != 2 || older[0].Kind != "login_failed" {
		t.Errorf("pages: %v %v %v", page, more, older)
	}
	if _, got, _ := read("?kind=login", admin); len(got) != 2 {
		t.Errorf("logins: %v", got)
	}
	if _, got, _ := read("?user="+itoa(lines[1].UserID), admin); len(got) != 1 {
		t.Errorf("Bia's: %v", got)
	}
	if code, _, _ := read("?kind=nonsense", admin); code != 400 {
		t.Errorf("a made-up kind: %d", code)
	}
	// the task keeps the settings' days
	got, err := activity.Task(t.Context(), func(float64) {})
	if err != nil || got["days"] != 30 || got["deleted"] != int64(0) {
		t.Errorf("task: %v %v", got, err)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestStats(t *testing.T) {
	s, db := newAuthServerDB(t, config.Config{})
	activity := app.NewActivityLog(db, db, func() int { return 90 })
	s.accounts.UseActivity(activity)
	s.UseActivity(activity)
	h := s.Handler()
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"ana","name":"Ana","password":"secret-longer"}`, "")
	ana, _ := db.UserByID(1)
	activity.Record(ana, domain.ActivityPlay, &domain.Disc{ID: "heat", Title: "HEAT"}, "", app.Client{})
	activity.Record(ana, domain.ActivityFinished, &domain.Disc{ID: "heat", Title: "HEAT"}, "", app.Client{})

	code, body, _ := call(h, "GET", "/api/stats?days=7&tz=180", "", admin)
	var out struct {
		Stats   app.Stats `json:"stats"`
		Periods []int     `json:"periods"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	if code != 200 || out.Stats.Plays != 1 || out.Stats.Finished != 1 || len(out.Stats.ByDay) != 7 ||
		out.Stats.ByDay[6].Plays != 1 || len(out.Stats.Discs) != 1 || out.Stats.Discs[0].Title != "HEAT" || len(out.Periods) != 3 {
		t.Errorf("%d %s", code, body)
	}
	if code, _, _ := call(h, "GET", "/api/stats?days=5", "", admin); code != 400 {
		t.Errorf("a made-up period: %d", code)
	}
}

func TestDashboard(t *testing.T) {
	s, _ := newAuthServerDB(t, config.Config{DataDir: t.TempDir()})
	book := logbook.New(10, io.Discard)
	book.Write([]byte("WARNING: The task updates failed: HTTP Error 403\nall well\n"))
	s.UseDashboard(book, time.Now().Add(-time.Hour))
	h := s.Handler()
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"ana","name":"Ana","password":"secret-longer"}`, "")
	code, body, _ := call(h, "GET", "/api/dashboard", "", admin)
	var out struct {
		Uptime   int64          `json:"uptime"`
		Problems []logbook.Line `json:"problems"`
		Discs    map[string]int `json:"discs"`
		Backups  struct {
			Count int `json:"count"`
		} `json:"backups"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	if code != 200 || out.Uptime < 3599 || len(out.Problems) != 1 || out.Problems[0].Level != "warning" || out.Discs["dvd"] != 0 {
		t.Errorf("%d %s", code, body)
	}
}

func TestLogs(t *testing.T) {
	s, _ := newAuthServerDB(t, config.Config{DataDir: t.TempDir()})
	book := logbook.New(10, io.Discard)
	book.Write([]byte("WARNING: The task updates failed\nall well\n"))
	s.UseDashboard(book, time.Now())
	s.UsePlayerLog(func() ([]logbook.Line, error) {
		return []logbook.Line{{At: 1, Level: "error", Text: "encoder: ffmpeg failed"}, {At: 1, Level: "info", Text: "web on port 8080"}}, nil
	})
	h := s.Handler()
	_, _, admin := call(h, "POST", "/api/setup", `{"username":"ana","name":"Ana","password":"secret-longer"}`, "")
	for path, want := range map[string]int{"/api/logs": 2, "/api/logs?min=warning": 1, "/api/logs?source=player": 2,
		"/api/logs?source=player&min=warning": 1} {
		code, body, _ := call(h, "GET", path, "", admin)
		var out struct {
			Lines []logbook.Line `json:"lines"`
		}
		_ = json.Unmarshal([]byte(body), &out)
		if code != 200 || len(out.Lines) != want {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	if code, _, _ := call(h, "GET", "/api/logs?source=vlc", "", admin); code != 400 {
		t.Errorf("a made-up log: %d", code)
	}
}
