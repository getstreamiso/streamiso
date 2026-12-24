package app

// Logging in with a Jellyfin account. When the settings allow it, a name that is not one of StreamISO's own
// accounts is checked with the Jellyfin server; the first time it logs in, an account is made for it here, linked
// to the Jellyfin user (by its id, so that a new name in Jellyfin is still the same account). Its password stays
// Jellyfin's: it is never stored here, and every login asks Jellyfin again.
//
// A StreamISO account's name always goes to its own password: a Jellyfin user of the same name cannot take it.

import (
	"errors"
	"log"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// UseJellyfin lets Jellyfin's users log in, when the settings (read each time) say so.
func (a *Accounts) UseJellyfin(j ports.Jellyfin, settings func() domain.Settings) {
	a.jellyfin, a.settings = j, settings
}

func (a *Accounts) jellyfinOn() bool {
	return a.jellyfin != nil && a.settings != nil && a.settings().JellyfinLogin && a.settings().JellyfinURL != ""
}

func jellyfinPassword() error {
	return fail(409, "jellyfin_account", "This account logs in with its Jellyfin password: change it in Jellyfin")
}

// jellyfinLogin checks a name and password with Jellyfin, and gives the account of that Jellyfin user (made now,
// the first time), or nil for a wrong name or password.
func (a *Accounts) jellyfinLogin(name, password string) (*domain.User, error) {
	s := a.settings()
	jf, err := a.jellyfin.Authenticate(s.JellyfinURL, name, password)
	if errors.Is(err, ports.ErrJellyfinLogin) {
		return nil, nil
	}
	if err != nil {
		log.Printf("WARNING: Jellyfin login, %s: %v", s.JellyfinURL, err)
		return nil, fail(502, "jellyfin_unreachable", "The Jellyfin server did not answer: try again in a moment")
	}
	a.mu.Lock() // two first logins at once make one account
	defer a.mu.Unlock()
	u, err := a.users.UserByJellyfinID(jf.ID)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return a.createJellyfinUser(jf, s.JellyfinAdmins)
	}
	if s.JellyfinAdmins && u.Admin != jf.Admin {
		if !jf.Admin && a.lastAdmin(u) {
			log.Printf("Jellyfin login: %q is no longer an administrator in Jellyfin, but stays one here: there is no other", u.Name)
		} else {
			u.Admin = jf.Admin
			if err := a.users.UpdateUser(u); err != nil {
				return nil, err
			}
		}
	}
	return u, nil
}

func (a *Accounts) createJellyfinUser(jf *ports.JellyfinUser, admins bool) (*domain.User, error) {
	name, err := domain.CheckUserName(jf.Name)
	if err != nil {
		return nil, asFailure(err)
	}
	if other, _, err := a.users.UserByName(name); err != nil {
		return nil, err
	} else if other != nil {
		return nil, failParams(409, "jellyfin_name_taken", "A StreamISO account is already called "+name+
			": an administrator can rename it", map[string]any{"name": name})
	}
	u := &domain.User{Name: name, Kinds: domain.AllKinds, Admin: admins && jf.Admin, JellyfinID: jf.ID, Created: now()}
	if err := a.users.CreateUser(u, ""); err != nil {
		return nil, err
	}
	log.Printf("Jellyfin login: made the account %q for the Jellyfin user", u.Name)
	return u, nil
}

// lastAdmin: u is the only administrator.
func (a *Accounts) lastAdmin(u *domain.User) bool {
	list, err := a.users.ListUsers()
	if err != nil {
		return true
	}
	for _, o := range list {
		if o.Admin && o.ID != u.ID {
			return false
		}
	}
	return true
}

// TestJellyfin checks an address the settings screen is about to save: the server's name and version.
func (a *Accounts) TestJellyfin(base string) (string, string, error) {
	s := domain.DefaultSettings()
	s.JellyfinURL = base
	if err := s.Clean(); err != nil {
		return "", "", asFailure(err)
	}
	if s.JellyfinURL == "" || a.jellyfin == nil {
		return "", "", failParams(400, "bad_setting", "jellyfin_url: give the Jellyfin server's address",
			map[string]any{"field": "jellyfin_url"})
	}
	name, version, err := a.jellyfin.Info(s.JellyfinURL)
	if err != nil {
		log.Printf("Jellyfin test, %s: %v", s.JellyfinURL, err)
		return "", "", fail(502, "jellyfin_unreachable", "The Jellyfin server did not answer: check the address")
	}
	return name, version, nil
}
