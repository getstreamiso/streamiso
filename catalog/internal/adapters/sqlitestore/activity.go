package sqlitestore

import (
	"strings"

	"streamiso/internal/domain"
)

// The activity log (domain.Activity).

func (s *Store) AddActivity(a *domain.Activity) error {
	res, err := s.db.Exec(`INSERT INTO activity (at, user_id, user, kind, disc, title, detail, device, addr)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, a.At, a.UserID, a.User, a.Kind, a.Disc, a.Title, a.Detail, a.Device, a.Addr)
	if err != nil {
		return err
	}
	a.ID, err = res.LastInsertId()
	return err
}

// Activity is the lines f picks, newest first, and whether there are older ones.
func (s *Store) Activity(f domain.ActivityFilter) ([]domain.Activity, bool, error) {
	where, args := []string{"1"}, []any{}
	if f.Before > 0 {
		where, args = append(where, "id < ?"), append(args, f.Before)
	}
	if f.UserID != 0 {
		where, args = append(where, "user_id = ?"), append(args, f.UserID)
	}
	if f.Kind != "" {
		where, args = append(where, "kind = ?"), append(args, f.Kind)
	}
	limit := f.Limit
	if limit <= 0 || limit > domain.MaxActivityPage {
		limit = domain.MaxActivityPage
	}
	rows, err := s.db.Query(`SELECT id, at, user_id, user, kind, disc, title, detail, device, addr FROM activity WHERE `+
		strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []domain.Activity{}
	for rows.Next() {
		var a domain.Activity
		if err := rows.Scan(&a.ID, &a.At, &a.UserID, &a.User, &a.Kind, &a.Disc, &a.Title, &a.Detail, &a.Device, &a.Addr); err != nil {
			return nil, false, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if len(out) > limit {
		return out[:limit], true, nil
	}
	return out, false, nil
}

// DeleteActivityBefore deletes the lines older than at.
func (s *Store) DeleteActivityBefore(at int64) (int64, error) {
	res, err := s.db.Exec("DELETE FROM activity WHERE at < ?", at)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ActivitySince is the lines of those kinds from at on, oldest first.
func (s *Store) ActivitySince(at int64, kinds []string) ([]domain.Activity, error) {
	if len(kinds) == 0 {
		return []domain.Activity{}, nil
	}
	args := []any{at}
	for _, k := range kinds {
		args = append(args, k)
	}
	rows, err := s.db.Query(`SELECT id, at, user_id, user, kind, disc, title, detail, device, addr FROM activity
		WHERE at >= ? AND kind IN (?`+strings.Repeat(", ?", len(kinds)-1)+`) ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Activity{}
	for rows.Next() {
		var a domain.Activity
		if err := rows.Scan(&a.ID, &a.At, &a.UserID, &a.User, &a.Kind, &a.Disc, &a.Title, &a.Detail, &a.Device, &a.Addr); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
