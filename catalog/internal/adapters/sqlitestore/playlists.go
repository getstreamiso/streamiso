package sqlitestore

import (
	"database/sql"
	"errors"

	"streamiso/internal/domain"
)

// ---------------------------------------------------------------------------------- playlists

// Playlists is a user's playlists, newest change first, each with its items.
func (s *Store) Playlists(uid int64) ([]domain.Playlist, error) {
	rows, err := s.db.Query("SELECT id, user_id, name, created, updated FROM playlists WHERE user_id = ? ORDER BY updated DESC, id DESC", uid)
	if err != nil {
		return nil, err
	}
	out := []domain.Playlist{}
	for rows.Next() {
		var p domain.Playlist
		if err := rows.Scan(&p.ID, &p.UserID, &p.Name, &p.Created, &p.Updated); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Items, err = s.playlistItems(out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Playlist is a playlist by its id, with its items; nil when there is none.
func (s *Store) Playlist(id int64) (*domain.Playlist, error) {
	var p domain.Playlist
	err := s.db.QueryRow("SELECT id, user_id, name, created, updated FROM playlists WHERE id = ?", id).
		Scan(&p.ID, &p.UserID, &p.Name, &p.Created, &p.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if p.Items, err = s.playlistItems(id); err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) playlistItems(id int64) ([]domain.PlaylistItem, error) {
	rows, err := s.db.Query("SELECT disc, title, chapter, track FROM playlist_items WHERE playlist_id = ? ORDER BY pos", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.PlaylistItem{}
	for rows.Next() {
		var it domain.PlaylistItem
		if err := rows.Scan(&it.Disc, &it.Title, &it.Chapter, &it.Track); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// CountPlaylists is how many playlists a user has.
func (s *Store) CountPlaylists(uid int64) (int, error) {
	var n int
	err := s.db.QueryRow("SELECT count(*) FROM playlists WHERE user_id = ?", uid).Scan(&n)
	return n, err
}

// SavePlaylist stores a playlist and its items, all at once: a new one (ID 0) gets its ID set.
func (s *Store) SavePlaylist(p *domain.Playlist) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if p.ID == 0 {
		res, err := tx.Exec("INSERT INTO playlists (user_id, name, created, updated) VALUES (?, ?, ?, ?)", p.UserID, p.Name, p.Created, p.Updated)
		if err != nil {
			return err
		}
		if p.ID, err = res.LastInsertId(); err != nil {
			return err
		}
	} else {
		if _, err := tx.Exec("UPDATE playlists SET name = ?, updated = ? WHERE id = ?", p.Name, p.Updated, p.ID); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM playlist_items WHERE playlist_id = ?", p.ID); err != nil {
			return err
		}
	}
	for i, it := range p.Items {
		if _, err := tx.Exec("INSERT INTO playlist_items (playlist_id, pos, disc, title, chapter, track) VALUES (?, ?, ?, ?, ?, ?)",
			p.ID, i, it.Disc, it.Title, it.Chapter, it.Track); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeletePlaylist removes a playlist and its items; false when there was none.
func (s *Store) DeletePlaylist(id int64) (bool, error) {
	res, err := s.db.Exec("DELETE FROM playlists WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
