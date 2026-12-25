package domain

// Scheduled tasks, as Jellyfin's: work the server does on its own (scan the libraries, refresh the metadata, back
// up the database...), each with the triggers that start it, which the administrator can change, and its last run.

import (
	"fmt"
	"regexp"
	"time"
)

// The kinds of trigger.
const (
	TriggerInterval  = "interval"   // every Hours hours, from the end of the last run
	TriggerDaily     = "daily"      // every day at At ("03:00", the server's time)
	TriggerStartup   = "startup"    // when the server starts
	TriggerAfterScan = "after_scan" // after each scan of the libraries that found a change
)

// TaskTrigger is one of the times a task starts.
type TaskTrigger struct {
	Kind  string `json:"kind"`
	Hours int    `json:"hours,omitempty"` // interval
	At    string `json:"at,omitempty"`    // daily, HH:MM
}

var dailyRE = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// Check says what is wrong with the trigger, or nil.
func (t TaskTrigger) Check() *ValueError {
	switch t.Kind {
	case TriggerInterval:
		if t.Hours < 1 || t.Hours > 24*30 {
			return badSetting("hours", "use from 1 to 720 hours")
		}
	case TriggerDaily:
		if !dailyRE.MatchString(t.At) {
			return badSetting("at", "use a time such as 03:00")
		}
	case TriggerStartup, TriggerAfterScan:
	default:
		return badSetting("kind", "use interval, daily, startup or after_scan")
	}
	return nil
}

// CheckTriggers checks a task's triggers: each one, at most 10, and none twice.
func CheckTriggers(list []TaskTrigger) *ValueError {
	if len(list) > 10 {
		return badSetting("triggers", "use at most 10 triggers")
	}
	seen := map[TaskTrigger]bool{}
	for _, t := range list {
		if ve := t.Check(); ve != nil {
			return ve
		}
		norm := t.normal()
		if seen[norm] {
			return badSetting("triggers", "the same trigger twice")
		}
		seen[norm] = true
	}
	return nil
}

// normal keeps only the fields of the trigger's kind.
func (t TaskTrigger) normal() TaskTrigger {
	switch t.Kind {
	case TriggerInterval:
		return TaskTrigger{Kind: t.Kind, Hours: t.Hours}
	case TriggerDaily:
		return TaskTrigger{Kind: t.Kind, At: t.At}
	}
	return TaskTrigger{Kind: t.Kind}
}

// NormalTriggers are the triggers with only the fields of each one's kind.
func NormalTriggers(list []TaskTrigger) []TaskTrigger {
	out := make([]TaskTrigger, 0, len(list))
	for _, t := range list {
		out = append(out, t.normal())
	}
	return out
}

// Next is when the trigger starts the task next: the first time it comes after since (when the last run ended,
// or for a task never run when the server started). Zero for a trigger that is not about the time (startup,
// after a scan). A time already past is due: the server was off then, or busy with the task.
func (t TaskTrigger) Next(since time.Time) time.Time {
	switch t.Kind {
	case TriggerInterval:
		return since.Add(time.Duration(t.Hours) * time.Hour)
	case TriggerDaily:
		var h, m int
		if _, err := fmt.Sscanf(t.At, "%d:%d", &h, &m); err != nil {
			return time.Time{}
		}
		at := time.Date(since.Year(), since.Month(), since.Day(), h, m, 0, 0, since.Location())
		if !at.After(since) {
			at = at.AddDate(0, 0, 1)
		}
		return at
	}
	return time.Time{}
}

// TaskRun is the last run of a task.
type TaskRun struct {
	Start   int64          `json:"start"`             // Unix seconds
	End     int64          `json:"end"`               // Unix seconds
	Result  string         `json:"result"`            // ok, failed, cancelled
	Details map[string]any `json:"details,omitempty"` // what it found (each task its own: files removed, the latest version...)
	Error   string         `json:"error,omitempty"`   // why it failed
}

// Task run results.
const (
	TaskOK        = "ok"
	TaskFailed    = "failed"
	TaskCancelled = "cancelled"
)

// NewerVersion says whether version a ("0.8.0", "1.0.0-beta") is newer than b, by its numbers; a version
// that is not one is never newer.
func NewerVersion(a, b string) bool {
	pa, okA := versionParts(a)
	pb, okB := versionParts(b)
	if !okA || !okB {
		return false
	}
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

var versionRE = regexp.MustCompile(`^v?(\d+)\.(\d+)(?:\.(\d+))?`)

func versionParts(v string) ([3]int, bool) {
	m := versionRE.FindStringSubmatch(v)
	if m == nil {
		return [3]int{}, false
	}
	var out [3]int
	for i := 0; i < 3; i++ {
		if m[i+1] != "" {
			fmt.Sscanf(m[i+1], "%d", &out[i])
		}
	}
	return out, true
}
