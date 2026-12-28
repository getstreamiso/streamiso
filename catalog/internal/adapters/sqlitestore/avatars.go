package sqlitestore

import (
	"database/sql"
	"errors"

	"streamiso/internal/domain"
)

// ---------------------------------------------------------------------------------- avatars (ports.Avatars)

const avatarCols = "id, name, role, title, origin, ord"

func scanAvatar(row scanner) (*domain.Avatar, error) {
	var a domain.Avatar
	if err := row.Scan(&a.ID, &a.Name, &a.Role, &a.Title, &a.Origin, &a.Order); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &a, nil
}

// ListAvatars is the gallery, by title and then in each title's order.
func (s *Store) ListAvatars() ([]domain.Avatar, error) {
	rows, err := s.db.Query("SELECT " + avatarCols + " FROM avatars ORDER BY title COLLATE NOCASE, origin, ord, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Avatar{}
	for rows.Next() {
		a, err := scanAvatar(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// Avatar is one avatar of the gallery, or nil.
func (s *Store) Avatar(id string) (*domain.Avatar, error) {
	return scanAvatar(s.db.QueryRow("SELECT "+avatarCols+" FROM avatars WHERE id = ? ORDER BY origin LIMIT 1", id))
}

// ReplaceAvatars makes list a title's avatars (origin's); the other titles keep theirs, the same actors included.
// Those it had and no longer has go, but for the ones a user chose that no other title has, which stay in the gallery.
func (s *Store) ReplaceAvatars(origin string, list []domain.Avatar) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	keep := map[string]bool{}
	for _, a := range list {
		keep[a.ID] = true
		if _, err := tx.Exec("INSERT INTO avatars ("+avatarCols+") VALUES (?, ?, ?, ?, ?, ?) "+
			"ON CONFLICT (id, origin) DO UPDATE SET name = excluded.name, role = excluded.role, title = excluded.title, "+
			"ord = excluded.ord", a.ID, a.Name, a.Role, a.Title, origin, a.Order); err != nil {
			return err
		}
	}
	rows, err := tx.Query("SELECT id FROM avatars WHERE origin = ? AND (id NOT IN (SELECT avatar FROM users) "+
		"OR id IN (SELECT id FROM avatars WHERE origin <> ?))", origin, origin)
	if err != nil {
		return err
	}
	var gone []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		if !keep[id] {
			gone = append(gone, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range gone {
		if _, err := tx.Exec("DELETE FROM avatars WHERE id = ? AND origin = ?", id, origin); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// AvatarOrigins are the titles the gallery has avatars for.
func (s *Store) AvatarOrigins() ([]string, error) {
	rows, err := s.db.Query("SELECT DISTINCT origin FROM avatars ORDER BY origin")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var o string
		if err := rows.Scan(&o); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// SetUserAvatar sets the avatar a user chose ("" for none).
func (s *Store) SetUserAvatar(uid int64, id string) error {
	_, err := s.db.Exec("UPDATE users SET avatar = ? WHERE id = ?", id, uid)
	return err
}
