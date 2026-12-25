package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

type memTasks struct {
	mu       sync.Mutex
	triggers map[string][]domain.TaskTrigger
	runs     map[string]domain.TaskRun
}

func newMemTasks() *memTasks {
	return &memTasks{triggers: map[string][]domain.TaskTrigger{}, runs: map[string]domain.TaskRun{}}
}

func (m *memTasks) TaskState(id string) ([]domain.TaskTrigger, bool, *domain.TaskRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tr, custom := m.triggers[id]
	var last *domain.TaskRun
	if r, ok := m.runs[id]; ok {
		last = &r
	}
	return tr, custom, last, nil
}
func (m *memTasks) SaveTaskTriggers(id string, tr []domain.TaskTrigger) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if tr == nil {
		delete(m.triggers, id)
	} else {
		m.triggers[id] = tr
	}
	return nil
}
func (m *memTasks) SaveTaskRun(id string, r domain.TaskRun) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[id] = r
	return nil
}
func (m *memTasks) Backup(context.Context, string, int) (string, error) { return "b.db", nil }
func (m *memTasks) Optimize(context.Context) (int64, error)             { return 0, nil }
func (m *memTasks) run(id string) domain.TaskRun {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runs[id]
}

func TestScheduler(t *testing.T) {
	store := newMemTasks()
	s := NewScheduler(store)
	clock := time.Date(2026, 12, 25, 10, 0, 0, 0, time.Local)
	var clockMu sync.Mutex
	s.now = func() time.Time { clockMu.Lock(); defer clockMu.Unlock(); return clock }
	advance := func(d time.Duration) { clockMu.Lock(); clock = clock.Add(d); clockMu.Unlock() }

	counts := map[string]int{}
	var mu sync.Mutex
	count := func(id string) TaskFunc {
		return func(ctx context.Context, progress func(float64)) (map[string]any, error) {
			mu.Lock()
			counts[id]++
			mu.Unlock()
			progress(1)
			return map[string]any{"n": 1}, nil
		}
	}
	release := make(chan struct{})
	s.Add(TaskDef{ID: "boot", Triggers: []domain.TaskTrigger{{Kind: domain.TriggerStartup}}, Run: count("boot")})
	s.Add(TaskDef{ID: "hourly", Triggers: []domain.TaskTrigger{{Kind: domain.TriggerInterval, Hours: 1}}, Run: count("hourly")})
	s.Add(TaskDef{ID: "scan", Triggers: []domain.TaskTrigger{{Kind: domain.TriggerAfterScan}}, Run: count("scan")})
	s.Add(TaskDef{ID: "slow", Run: func(ctx context.Context, progress func(float64)) (map[string]any, error) {
		progress(0.5)
		select {
		case <-ctx.Done():
		case <-release:
		}
		return nil, nil
	}})
	s.Add(TaskDef{ID: "bad", Run: func(context.Context, func(float64)) (map[string]any, error) { return nil, errors.New("offline") }})
	s.Add(TaskDef{ID: "panics", Run: func(context.Context, func(float64)) (map[string]any, error) { panic("oops") }})

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	s.Start(ctx)
	s.Wait()
	if counts["boot"] != 1 || counts["hourly"] != 0 {
		t.Fatalf("at start: %v", counts)
	}
	if r := store.run("boot"); r.Result != domain.TaskOK || r.Details["n"] != 1 || r.Start == 0 {
		t.Errorf("boot's run: %+v", r)
	}
	// the hour after the server started
	advance(59 * time.Minute)
	s.Due()
	s.Wait()
	if counts["hourly"] != 0 {
		t.Fatalf("too early: %v", counts)
	}
	advance(time.Minute)
	s.Due()
	s.Wait()
	s.Due() // not again: an hour from the end of that run
	s.Wait()
	if counts["hourly"] != 1 {
		t.Fatalf("hourly: %v", counts)
	}
	s.AfterScan()
	s.Wait()
	if counts["scan"] != 1 {
		t.Errorf("after a scan: %v", counts)
	}

	// running: listed with its progress, once only, then cancelled
	if err := s.Run("slow"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	_ = s.Run("slow")
	var item map[string]any
	for _, x := range s.List() {
		if x["id"] == "slow" {
			item = x
		}
	}
	if item["running"] != true || item["progress"] != 50 {
		t.Errorf("running: %v", item)
	}
	_ = s.Cancel("slow")
	s.Wait()
	if r := store.run("slow"); r.Result != domain.TaskCancelled {
		t.Errorf("cancelled: %+v", r)
	}

	_ = s.Run("bad")
	_ = s.Run("panics")
	s.Wait()
	if r := store.run("bad"); r.Result != domain.TaskFailed || r.Error != "offline" {
		t.Errorf("failed: %+v", r)
	}
	if r := store.run("panics"); r.Result != domain.TaskFailed {
		t.Errorf("panicked: %+v", r)
	}
	if !errors.Is(s.Run("nope"), ErrUnknownTask) {
		t.Error("an unknown task ran")
	}

	// triggers: checked, changed, and back to the task's own
	if err := s.SetTriggers("hourly", []domain.TaskTrigger{{Kind: domain.TriggerInterval}}); err == nil {
		t.Error("an interval of 0 hours")
	}
	if err := s.SetTriggers("hourly", []domain.TaskTrigger{{Kind: domain.TriggerDaily, At: "03:00", Hours: 9}}); err != nil {
		t.Fatal(err)
	}
	for _, x := range s.List() {
		if x["id"] == "hourly" {
			tr := x["triggers"].([]domain.TaskTrigger)
			if x["custom"] != true || len(tr) != 1 || tr[0].Hours != 0 || x["next"].(int64) == 0 {
				t.Errorf("changed: %v", x)
			}
		}
	}
	_ = s.SetTriggers("hourly", nil)
	if _, custom, _, _ := store.TaskState("hourly"); custom {
		t.Error("not back to its own")
	}
	close(release)
}

type memArt struct{ files []ports.ArtFile }

func (a *memArt) ArtFiles() ([]ports.ArtFile, error) { return a.files, nil }
func (a *memArt) RemoveArtFile(f ports.ArtFile) error {
	var left []ports.ArtFile // a new list: the task goes on through the one it was given
	for _, x := range a.files {
		if x.Path() != f.Path() {
			left = append(left, x)
		}
	}
	a.files = left
	return nil
}

func TestCleanupTask(t *testing.T) {
	good := &domain.Disc{ID: "g", Kind: "dvd", Title: "Good", Path: "/m/good.iso"}
	cat := NewCatalog(discsScanner{good})
	cat.Get(true)
	art := &memArt{}
	for _, f := range [][2]string{
		{"g", ""}, {"g", "backdrop"}, {"g", "t1c1"}, {"g", "t3"}, {"g", "t3c1"}, // t3c1: a still t3 no longer gets
		{"gone", ""}, {"gone", "logo"}, // a disc no longer in the libraries
		{"person-7", "photo"}, {"person-8", "photo"}, // 8 is on no disc's page
		{"avatar-tvdb-1", "image"}, {"avatar-tvdb-9", "image"}, // 9 is no longer in the gallery
	} {
		art.files = append(art.files, ports.NewArtFile(f[0], f[1], f[0]+"."+f[1], 10))
	}
	meta := &memMeta{m: map[string]map[string]any{"g": {"people": []any{map[string]any{"id": 7}}}}}
	deps := TaskDeps{Catalog: cat, DVD: thumbLayouts{}, Meta: meta, Art: art,
		Gallery: &memAvatars{list: []domain.Avatar{{ID: "tvdb-1", Origin: "tv:1"}}}}
	ready := false
	deps.LibrariesReady = func() bool { return ready }
	if out, _ := deps.cleanup(context.Background(), func(float64) {}); out["skipped"] != "libraries_unavailable" || len(art.files) != 11 {
		t.Fatalf("a library away: %v, %d files", out, len(art.files))
	}
	ready = true
	out, err := deps.cleanup(context.Background(), func(float64) {})
	if err != nil || out["files"] != 5 || out["bytes"] != int64(50) {
		t.Fatalf("cleanup: %v %v", out, err)
	}
	left := map[string]bool{}
	for _, f := range art.files {
		left[f.ID+"."+f.Name] = true
	}
	for _, k := range []string{"g.", "g.backdrop", "g.t1c1", "g.t3", "person-7.photo", "avatar-tvdb-1.image"} {
		if !left[k] {
			t.Errorf("%s was deleted", k)
		}
	}
}
