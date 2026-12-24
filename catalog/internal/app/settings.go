package app

// Settings: what the administrator sets on the settings screen. The first start stores the values of .env;
// from then on the screen decides. Each change is stored, handed to the player (which takes it with the next
// disc it opens) and passed to whoever asked to know (OnChange).

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

type Settings struct {
	store  ports.SettingsStore
	player ports.PlayerSettings

	mu        sync.RWMutex
	cur       domain.Settings
	listeners []func(old, cur domain.Settings)
}

// NewSettings loads the stored settings. With none stored yet it stores initial (from .env), keeping the default
// of any value there that is not valid. It also writes the player's copy, which may be missing or older.
func NewSettings(store ports.SettingsStore, player ports.PlayerSettings, initial domain.Settings) (*Settings, error) {
	s := &Settings{store: store, player: player}
	cur := domain.DefaultSettings()
	saved, err := store.LoadSettings(&cur)
	if err != nil {
		return nil, err
	}
	if !saved {
		cur = validOnly(initial)
		if err := store.SaveSettings(cur); err != nil {
			return nil, err
		}
	} else if err := cur.Clean(); err != nil {
		log.Printf("WARNING: A stored setting is not valid (%v): its default is used", err)
		cur = validOnly(cur)
	}
	s.cur = cur
	if err := player.WriteSettings(cur.ForPlayer()); err != nil {
		log.Printf("WARNING: The player's settings file: %v", err)
	}
	return s, nil
}

// validOnly puts back the default of each value that is not valid.
func validOnly(s domain.Settings) domain.Settings {
	def := domain.DefaultSettings()
	for range 32 { // more than there are settings
		err := s.Clean()
		var ve *domain.ValueError
		if err == nil || !errors.As(err, &ve) {
			return s
		}
		field, _ := ve.Params["field"].(string)
		if ve.Code == "bad_host" {
			field = "allowed_hosts"
		}
		log.Printf("WARNING: Setting %s: %s; its default is used", field, ve.Msg)
		if !resetField(&s, def, field) {
			break
		}
	}
	return def
}

// resetField sets one setting, by its JSON name, to its value in def.
func resetField(s *domain.Settings, def domain.Settings, field string) bool {
	data, _ := json.Marshal(def)
	var all map[string]json.RawMessage
	if json.Unmarshal(data, &all) != nil || all[field] == nil {
		return false
	}
	one, _ := json.Marshal(map[string]json.RawMessage{field: all[field]})
	return json.Unmarshal(one, s) == nil
}

// Get is a copy of the settings as they are now.
func (s *Settings) Get() domain.Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := s.cur
	c.AllowedHosts = append([]string{}, s.cur.AllowedHosts...)
	return c
}

// OnChange calls f after each change, with the settings before and after it.
func (s *Settings) OnChange(f func(old, cur domain.Settings)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listeners = append(s.listeners, f)
}

// Update changes the settings named in body (a JSON object, as Get gives them); the others stay.
func (s *Settings) Update(body []byte) (domain.Settings, error) {
	s.mu.Lock()
	old := s.cur
	next := old
	next.AllowedHosts = append([]string{}, old.AllowedHosts...)
	if err := json.Unmarshal(body, &next); err != nil {
		s.mu.Unlock()
		return old, fail(http.StatusBadRequest, "invalid_json", "Invalid JSON")
	}
	if err := next.Clean(); err != nil {
		s.mu.Unlock()
		var ve *domain.ValueError
		errors.As(err, &ve)
		return old, valueFailure(ve)
	}
	if err := s.store.SaveSettings(next); err != nil {
		s.mu.Unlock()
		return old, err
	}
	s.cur = next
	listeners := append([]func(old, cur domain.Settings){}, s.listeners...)
	s.mu.Unlock()

	if err := s.player.WriteSettings(next.ForPlayer()); err != nil {
		log.Printf("WARNING: The player's settings file: %v", err)
	}
	for _, f := range listeners {
		f(old, next)
	}
	return s.Get(), nil
}
