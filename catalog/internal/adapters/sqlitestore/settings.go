package sqlitestore

import (
	"encoding/json"

	"streamiso/internal/domain"
)

// LoadSettings reads the stored settings over into (which holds the defaults): a setting never stored, or one
// this version does not know, keeps what into has. saved is false when nothing was ever stored.
func (s *Store) LoadSettings(into *domain.Settings) (saved bool, err error) {
	rows, err := s.db.Query("SELECT key, value FROM settings")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	stored := map[string]json.RawMessage{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return false, err
		}
		if json.Valid([]byte(value)) {
			stored[key] = json.RawMessage(value)
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	if len(stored) == 0 {
		return false, nil
	}
	// One setting at a time, so a value of the wrong type (written by hand) only loses that one.
	for key, value := range stored {
		one, _ := json.Marshal(map[string]json.RawMessage{key: value})
		next := *into
		if json.Unmarshal(one, &next) == nil {
			*into = next
		}
	}
	return true, nil
}

// SaveSettings stores every setting, replacing what was stored.
func (s *Store) SaveSettings(v domain.Settings) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM settings"); err != nil {
		return err
	}
	for key, value := range fields {
		if _, err := tx.Exec("INSERT INTO settings (key, value) VALUES (?, ?)", key, string(value)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
