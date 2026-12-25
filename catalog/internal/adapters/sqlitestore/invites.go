package sqlitestore

import (
	"database/sql"
	"errors"
	"strings"

	"streamiso/internal/domain"
)

// ---------------------------------------------------------------------------------- invitations

const inviteCols = "i.id, i.name, i.admin, i.can_edit, i.kinds, i.by_user, u.name, i.created, i.expires"

func scanInvite(row scanner) (*domain.Invite, error) {
	var inv domain.Invite
	var kinds string
	if err := row.Scan(&inv.ID, &inv.Name, &inv.Admin, &inv.CanEdit, &kinds, &inv.By, &inv.ByName, &inv.Created,
		&inv.Expires); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	inv.Kinds = domain.CleanKinds(strings.Split(kinds, ","))
	return &inv, nil
}

// CreateInvite stores an invitation under its token's hash and sets its ID.
func (s *Store) CreateInvite(hash string, inv *domain.Invite) error {
	res, err := s.db.Exec("INSERT INTO invites (token, name, admin, can_edit, kinds, by_user, created, expires) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		hash, inv.Name, inv.Admin, inv.CanEdit, strings.Join(domain.CleanKinds(inv.Kinds), ","), inv.By, inv.Created, inv.Expires)
	if err != nil {
		return err
	}
	inv.ID, err = res.LastInsertId()
	return err
}

// InviteByToken is the invitation of that token's hash, or nil when there is none or it has lapsed.
func (s *Store) InviteByToken(hash string, now int64) (*domain.Invite, error) {
	return scanInvite(s.db.QueryRow("SELECT "+inviteCols+" FROM invites i JOIN users u ON u.id = i.by_user WHERE i.token = ? AND i.expires > ?",
		hash, now))
}

// ListInvites is the invitations that can still be used, newest first. The lapsed ones are deleted.
func (s *Store) ListInvites(now int64) ([]domain.Invite, error) {
	if _, err := s.db.Exec("DELETE FROM invites WHERE expires <= ?", now); err != nil {
		return nil, err
	}
	rows, err := s.db.Query("SELECT " + inviteCols + " FROM invites i JOIN users u ON u.id = i.by_user ORDER BY i.created DESC, i.id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Invite{}
	for rows.Next() {
		inv, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *inv)
	}
	return out, rows.Err()
}

// DeleteInvite removes an invitation; false when there was none.
func (s *Store) DeleteInvite(id int64) (bool, error) {
	res, err := s.db.Exec("DELETE FROM invites WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// AcceptInvite spends the invitation and makes its account (and sets its ID) at once: false, with nothing
// made, when the invitation is gone or has lapsed.
func (s *Store) AcceptInvite(hash string, now int64, u *domain.User, passwordHash string) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.Exec("DELETE FROM invites WHERE token = ? AND expires > ?", hash, now)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	res, err = tx.Exec("INSERT INTO users (name, password, admin, can_edit, kinds, lang, created) VALUES (?, ?, ?, ?, ?, ?, ?)",
		u.Name, passwordHash, u.Admin, u.CanEdit, strings.Join(domain.CleanKinds(u.Kinds), ","), u.Lang, u.Created)
	if err != nil {
		return false, err
	}
	if u.ID, err = res.LastInsertId(); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
