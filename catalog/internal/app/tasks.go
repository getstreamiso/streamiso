package app

// The scheduled tasks, as Jellyfin's: work the server does on its own, each started by its triggers (every few
// hours, at a time of day, when the server starts, after a scan that found a change) or by the administrator, at
// most one run of a task at a time. Each keeps its last run, with what it found.

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// TaskFunc does a task: it says how far it got (0 to 1) with progress, stops when ctx is done, and returns what
// it found (each task its own details, shown with the last run).
type TaskFunc func(ctx context.Context, progress func(float64)) (map[string]any, error)

// TaskDef is a task: its id (the API's, and the name the web shows it by), its own triggers and its work.
type TaskDef struct {
	ID       string
	Triggers []domain.TaskTrigger
	Run      TaskFunc
}

type taskSlot struct {
	def      TaskDef
	running  bool
	start    int64
	progress float64
	cancel   context.CancelFunc
}

// Scheduler runs the tasks.
type Scheduler struct {
	store ports.TaskStore
	now   func() time.Time

	mu      sync.Mutex
	tasks   []*taskSlot
	started time.Time // when the server started: the start of the wait of a task never run
	wg      sync.WaitGroup
}

// tickEvery is how often the scheduler looks for a task whose time has come.
const tickEvery = 30 * time.Second

func NewScheduler(store ports.TaskStore) *Scheduler {
	return &Scheduler{store: store, now: time.Now}
}

// Add adds a task (before Start).
func (s *Scheduler) Add(def TaskDef) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks = append(s.tasks, &taskSlot{def: def})
}

func (s *Scheduler) slot(id string) *taskSlot {
	for _, t := range s.tasks {
		if t.def.ID == id {
			return t
		}
	}
	return nil
}

// triggers are the task's triggers: the administrator's, else its own.
func (s *Scheduler) triggers(t *taskSlot) (list []domain.TaskTrigger, custom bool, last *domain.TaskRun) {
	list, custom, last, err := s.store.TaskState(t.def.ID)
	if err != nil {
		log.Printf("WARNING: The task %s: %v", t.def.ID, err)
	}
	if !custom {
		list = t.def.Triggers
	}
	return list, custom, last
}

// next is when the task runs next by the time (zero: no trigger about the time).
func (s *Scheduler) next(list []domain.TaskTrigger, last *domain.TaskRun) time.Time {
	since := s.started
	if last != nil && last.End > 0 {
		since = time.Unix(last.End, 0)
	}
	var first time.Time
	for _, tr := range list {
		if at := tr.Next(since); !at.IsZero() && (first.IsZero() || at.Before(first)) {
			first = at
		}
	}
	return first
}

// Start runs the tasks started with the server, then the ones whose time comes, until ctx is done.
func (s *Scheduler) Start(ctx context.Context) {
	s.mu.Lock()
	s.started = s.now()
	s.mu.Unlock()
	s.fire(func(tr domain.TaskTrigger) bool { return tr.Kind == domain.TriggerStartup })
	go func() {
		tick := time.NewTicker(tickEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				s.Due()
			}
		}
	}()
}

// Due starts the tasks whose time has come.
func (s *Scheduler) Due() {
	now := s.now()
	s.mu.Lock()
	var due []*taskSlot
	for _, t := range s.tasks {
		if t.running {
			continue
		}
		list, _, last := s.triggers(t)
		if at := s.next(list, last); !at.IsZero() && !at.After(now) {
			due = append(due, t)
		}
	}
	s.mu.Unlock()
	for _, t := range due {
		s.begin(t)
	}
}

// AfterScan starts the tasks run after a scan that found a change.
func (s *Scheduler) AfterScan() {
	s.fire(func(tr domain.TaskTrigger) bool { return tr.Kind == domain.TriggerAfterScan })
}

// fire starts the tasks with a trigger that match says yes to.
func (s *Scheduler) fire(match func(domain.TaskTrigger) bool) {
	s.mu.Lock()
	var hit []*taskSlot
	for _, t := range s.tasks {
		list, _, _ := s.triggers(t)
		for _, tr := range list {
			if match(tr) {
				hit = append(hit, t)
				break
			}
		}
	}
	s.mu.Unlock()
	for _, t := range hit {
		s.begin(t)
	}
}

// ErrUnknownTask is the error of a task id that is not one.
var ErrUnknownTask = errors.New("unknown task")

// Run starts a task now, unless it is running.
func (s *Scheduler) Run(id string) error {
	s.mu.Lock()
	t := s.slot(id)
	s.mu.Unlock()
	if t == nil {
		return ErrUnknownTask
	}
	s.begin(t)
	return nil
}

// Cancel stops a task that is running.
func (s *Scheduler) Cancel(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.slot(id)
	if t == nil {
		return ErrUnknownTask
	}
	if t.running && t.cancel != nil {
		t.cancel()
	}
	return nil
}

// SetTriggers changes a task's triggers; nil goes back to its own.
func (s *Scheduler) SetTriggers(id string, list []domain.TaskTrigger) error {
	s.mu.Lock()
	t := s.slot(id)
	s.mu.Unlock()
	if t == nil {
		return ErrUnknownTask
	}
	if list != nil {
		if ve := domain.CheckTriggers(list); ve != nil {
			return valueFailure(ve)
		}
		list = domain.NormalTriggers(list)
	}
	return s.store.SaveTaskTriggers(id, list)
}

// begin runs a task in the background, unless it is running.
func (s *Scheduler) begin(t *taskSlot) {
	s.mu.Lock()
	if t.running {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.running, t.start, t.progress, t.cancel = true, s.now().Unix(), 0, cancel
	start := t.start
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		details, err := s.safeRun(ctx, t)
		run := domain.TaskRun{Start: start, End: s.now().Unix(), Result: domain.TaskOK, Details: details}
		switch {
		case ctx.Err() != nil:
			run.Result = domain.TaskCancelled
		case err != nil:
			run.Result, run.Error = domain.TaskFailed, err.Error()
			log.Printf("WARNING: The task %s failed: %v", t.def.ID, err)
		}
		if err := s.store.SaveTaskRun(t.def.ID, run); err != nil {
			log.Printf("WARNING: The task %s: %v", t.def.ID, err)
		}
		s.mu.Lock()
		t.running, t.cancel = false, nil
		s.mu.Unlock()
	}()
}

// safeRun runs the task's work, a panic in it failing the run instead of the server.
func (s *Scheduler) safeRun(ctx context.Context, t *taskSlot) (details map[string]any, err error) {
	defer func() {
		if r := recover(); r != nil {
			details, err = nil, errors.New("the task stopped unexpectedly")
			log.Printf("WARNING: The task %s panicked: %v", t.def.ID, r)
		}
	}()
	return t.def.Run(ctx, func(f float64) {
		s.mu.Lock()
		t.progress = min(max(f, 0), 1)
		s.mu.Unlock()
	})
}

// Wait waits for the runs started so far to end (for the tests).
func (s *Scheduler) Wait() { s.wg.Wait() }

// List is every task as the API gives it: its id, whether it runs and how far it got, its triggers (custom:
// changed by the administrator), its last run and the next time it runs by its triggers (0: none).
func (s *Scheduler) List() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []map[string]any{}
	for _, t := range s.tasks {
		list, custom, last := s.triggers(t)
		item := map[string]any{"id": t.def.ID, "running": t.running, "triggers": list, "custom": custom,
			"defaults": t.def.Triggers, "last": last, "next": int64(0)}
		if list == nil {
			item["triggers"] = []domain.TaskTrigger{}
		}
		if t.running {
			item["progress"] = int(t.progress * 100)
			item["started"] = t.start
		} else if at := s.next(list, last); !at.IsZero() {
			item["next"] = at.Unix()
		}
		out = append(out, item)
	}
	return out
}
