package app

import (
	"context"
	"log"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// ActivityLog writes the activity log (domain.Activity). A line that cannot be written is reported, never an
// error of what was done. A nil ActivityLog writes nothing.
type ActivityLog struct {
	store ports.ActivityStore
	users ports.Users // the name of a user known only by id (a disc that ends)
	days  func() int  // how long a line is kept (the settings' ActivityDays)
}

func NewActivityLog(store ports.ActivityStore, users ports.Users, days func() int) *ActivityLog {
	return &ActivityLog{store: store, users: users, days: days}
}

// Record writes a line now. u is who did it (nil: nobody logged in); a disc, when there is one, names it.
func (l *ActivityLog) Record(u *domain.User, kind string, d *domain.Disc, detail string, c Client) {
	if l == nil {
		return
	}
	a := &domain.Activity{At: now(), Kind: kind, Detail: detail, Device: domain.CleanDeviceName(c.Name), Addr: c.Addr}
	if u != nil {
		a.UserID, a.User = u.ID, userName(u)
	}
	if d != nil {
		a.Disc, a.Title = d.ID, d.Title
	}
	if err := l.store.AddActivity(a); err != nil {
		log.Printf("WARNING: Could not write the activity log: %v", err)
	}
}

// RecordFor is Record for a user known by id.
func (l *ActivityLog) RecordFor(uid int64, kind string, d *domain.Disc, detail string) {
	if l == nil || uid == 0 {
		return
	}
	u, err := l.users.UserByID(uid)
	if err != nil || u == nil {
		u = &domain.User{ID: uid}
	}
	l.Record(u, kind, d, detail, Client{})
}

// userName is how the log names a user: the name shown, else the username.
func userName(u *domain.User) string {
	if u.Name != "" {
		return u.Name
	}
	return u.Username
}

// Lines are the lines f picks, newest first, and whether there are older ones.
func (l *ActivityLog) Lines(f domain.ActivityFilter) ([]domain.Activity, bool, error) {
	return l.store.Activity(f)
}

// Task deletes the lines older than the settings' days (the activity task).
func (l *ActivityLog) Task(ctx context.Context, progress func(float64)) (map[string]any, error) {
	days := max(l.days(), 1)
	n, err := l.store.DeleteActivityBefore(now() - int64(days)*86400)
	if err != nil {
		return nil, err
	}
	return map[string]any{"deleted": n, "days": days}, nil
}
