package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"streamiso/internal/app"
	"streamiso/internal/domain"
)

// UseTasks gives the server the scheduled tasks (GET /api/tasks...).
func (s *Server) UseTasks(tasks *app.Scheduler) { s.tasks = tasks }

func (s *Server) taskAnswer(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		writeJSON(w, 200, map[string]any{"tasks": s.tasks.List()})
	case errors.Is(err, app.ErrUnknownTask):
		jsonError(w, 404, "unknown_task", "No such task")
	default:
		answerError(w, err)
	}
}

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	if s.tasks == nil {
		writeJSON(w, 200, map[string]any{"tasks": []any{}})
		return
	}
	s.taskAnswer(w, nil)
}

func (s *Server) handleTaskRun(w http.ResponseWriter, r *http.Request) {
	if s.tasks == nil {
		s.taskAnswer(w, app.ErrUnknownTask)
		return
	}
	err := s.tasks.Run(r.PathValue("task"))
	if err == nil {
		s.record(r, domain.ActivityTaskRun, nil, r.PathValue("task"))
	}
	s.taskAnswer(w, err)
}

func (s *Server) handleTaskCancel(w http.ResponseWriter, r *http.Request) {
	if s.tasks == nil {
		s.taskAnswer(w, app.ErrUnknownTask)
		return
	}
	s.taskAnswer(w, s.tasks.Cancel(r.PathValue("task")))
}

// handleTaskTriggers changes a task's triggers ({"triggers": [...]}, [] for none: only by hand); DELETE gives
// it back its own.
func (s *Server) handleTaskTriggers(w http.ResponseWriter, r *http.Request) {
	if s.tasks == nil {
		s.taskAnswer(w, app.ErrUnknownTask)
		return
	}
	if r.Method == http.MethodDelete {
		s.taskAnswer(w, s.tasks.SetTriggers(r.PathValue("task"), nil))
		return
	}
	var body struct {
		Triggers []domain.TaskTrigger `json:"triggers"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body); err != nil || body.Triggers == nil {
		jsonError(w, 400, "invalid_json", "Invalid JSON")
		return
	}
	s.taskAnswer(w, s.tasks.SetTriggers(r.PathValue("task"), body.Triggers))
}
