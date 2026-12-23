package app

// Accounts: the first-run setup, logging in and out, each user's profile, and the administrator's management
// of the accounts.

import (
	"errors"
	"log"
	"sync"
	"time"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// SessionIdle is how long a session lasts unused.
const SessionIdle = 90 * 24 * time.Hour

// The login throttle: after this many wrong passwords from one address within the window, it waits.
const (
	maxFailures   = 5
	failureWindow = 10 * time.Minute
)

type Accounts struct {
	users ports.Users

	mu       sync.Mutex // one setup at a time
	failMu   sync.Mutex
	failures map[string][]time.Time // by client address
}

func NewAccounts(users ports.Users) *Accounts {
	return &Accounts{users: users, failures: map[string][]time.Time{}}
}

// SetupNeeded tells whether there is no account yet: everything leads to the setup.
func (a *Accounts) SetupNeeded() bool {
	n, err := a.users.CountUsers()
	if err != nil {
		panic(err)
	}
	return n == 0
}

// Setup makes the first account, an administrator, and logs it in. It fails once there is an account.
func (a *Accounts) Setup(name, password, lang, device string) (*domain.User, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.SetupNeeded() {
		return nil, "", fail(409, "setup_done", "StreamISO is already set up")
	}
	u := &domain.User{Admin: true, CanEdit: true, Kinds: domain.AllKinds, Lang: domain.CleanLang(lang)}
	if err := a.create(u, name, password); err != nil {
		return nil, "", err
	}
	log.Printf("Set up: %q is the administrator", u.Name)
	token, err := a.newSession(u.ID, device)
	return u, token, err
}

func (a *Accounts) create(u *domain.User, name, password string) error {
	var err error
	if u.Name, err = domain.CheckUserName(name); err != nil {
		return asFailure(err)
	}
	if err := domain.CheckPassword(password); err != nil {
		return asFailure(err)
	}
	if other, _, err := a.users.UserByName(u.Name); err != nil {
		return err
	} else if other != nil {
		return fail(409, "user_exists", "There is already a user with that name")
	}
	u.Created = now()
	return a.users.CreateUser(u, domain.HashPassword(password))
}

func (a *Accounts) newSession(uid int64, device string) (string, error) {
	token, hash := domain.NewToken()
	if len(device) > 200 {
		device = device[:200]
	}
	return token, a.users.CreateSession(hash, uid, device, now())
}

// Login checks a name and password and opens a session; from is the client's address, for the throttle.
func (a *Accounts) Login(name, password, device, from string) (*domain.User, string, error) {
	if a.SetupNeeded() {
		return nil, "", fail(409, "setup_required", "StreamISO is not set up yet")
	}
	if a.throttled(from) {
		return nil, "", fail(429, "too_many_attempts", "Too many wrong passwords: try again in a few minutes")
	}
	u, hash, err := a.users.UserByName(name)
	if err != nil {
		return nil, "", err
	}
	if u == nil {
		domain.PasswordMatches(password, dummyHash()) // the same time as a wrong password
	}
	if u == nil || !domain.PasswordMatches(password, hash) {
		a.failed(from)
		return nil, "", fail(401, "wrong_login", "Wrong name or password")
	}
	token, err := a.newSession(u.ID, device)
	return u, token, err
}

// dummyHash is checked against for a name that has no account, made on first use.
var dummyHash = sync.OnceValue(func() string { return domain.HashPassword("not a password") })

func (a *Accounts) throttled(from string) bool {
	a.failMu.Lock()
	defer a.failMu.Unlock()
	cut := time.Now().Add(-failureWindow)
	kept := a.failures[from][:0]
	for _, t := range a.failures[from] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(a.failures, from)
	} else {
		a.failures[from] = kept
	}
	return len(kept) >= maxFailures
}

func (a *Accounts) failed(from string) {
	a.failMu.Lock()
	a.failures[from] = append(a.failures[from], time.Now())
	a.failMu.Unlock()
}

// SessionUser is the user of a session token, or nil.
func (a *Accounts) SessionUser(token string) *domain.User {
	if token == "" {
		return nil
	}
	t := now()
	u, err := a.users.SessionUser(domain.TokenHash(token), t, t-int64(SessionIdle/time.Second))
	if err != nil {
		panic(err)
	}
	return u
}

// AppUser is who a call with the API key acts as, until the apps log in themselves: the first administrator.
func (a *Accounts) AppUser() *domain.User {
	u, err := a.users.FirstAdmin()
	if err != nil {
		panic(err)
	}
	return u
}

func (a *Accounts) Logout(token string) {
	if token != "" {
		_ = a.users.DeleteSession(domain.TokenHash(token))
	}
}

// ---------------------------------------------------------------------------------- one's own profile

// UpdateProfile changes one's own name and language (a nil leaves it).
func (a *Accounts) UpdateProfile(u *domain.User, name, lang *string) (*domain.User, error) {
	changed := *u
	if name != nil {
		n, err := domain.CheckUserName(*name)
		if err != nil {
			return nil, asFailure(err)
		}
		if other, _, err := a.users.UserByName(n); err != nil {
			return nil, err
		} else if other != nil && other.ID != u.ID {
			return nil, fail(409, "user_exists", "There is already a user with that name")
		}
		changed.Name = n
	}
	if lang != nil {
		changed.Lang = domain.CleanLang(*lang)
	}
	if err := a.users.UpdateUser(&changed); err != nil {
		return nil, err
	}
	return &changed, nil
}

// ChangePassword changes one's own password, given the current one, and closes one's other sessions.
func (a *Accounts) ChangePassword(u *domain.User, current, next, keepToken string) error {
	_, hash, err := a.users.UserByName(u.Name)
	if err != nil {
		return err
	}
	if !domain.PasswordMatches(current, hash) {
		return fail(403, "wrong_password", "The current password is wrong")
	}
	if err := domain.CheckPassword(next); err != nil {
		return asFailure(err)
	}
	if err := a.users.SetPasswordHash(u.ID, domain.HashPassword(next)); err != nil {
		return err
	}
	keep := ""
	if keepToken != "" {
		keep = domain.TokenHash(keepToken)
	}
	return a.users.DeleteUserSessions(u.ID, keep)
}

// ---------------------------------------------------------------------------------- the administrator's

// UserChange is what an administrator sets on an account; nil fields stay as they are.
type UserChange struct {
	Name     *string
	Password *string
	Admin    *bool
	CanEdit  *bool
	Kinds    *[]string
}

func (a *Accounts) List() ([]domain.User, error) { return a.users.ListUsers() }

// Create makes an account; with no rights given, an ordinary user who sees every kind of disc.
func (a *Accounts) Create(c UserChange) (*domain.User, error) {
	if c.Name == nil || c.Password == nil {
		return nil, fail(400, "bad_user_name", "Give a name and a password")
	}
	u := &domain.User{Kinds: domain.AllKinds}
	apply(u, c)
	if err := a.create(u, *c.Name, *c.Password); err != nil {
		return nil, err
	}
	return u, nil
}

func apply(u *domain.User, c UserChange) {
	if c.Admin != nil {
		u.Admin = *c.Admin
	}
	if c.CanEdit != nil {
		u.CanEdit = *c.CanEdit
	}
	if c.Kinds != nil {
		u.Kinds = domain.CleanKinds(*c.Kinds)
	}
}

// Update changes an account. An administrator cannot take away their own rights, so there is always one.
func (a *Accounts) Update(by *domain.User, id int64, c UserChange) (*domain.User, error) {
	u, err := a.users.UserByID(id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, fail(404, "no_such_user", "There is no such user")
	}
	if id == by.ID && c.Admin != nil && !*c.Admin {
		return nil, fail(409, "own_admin", "You cannot take away your own administrator rights")
	}
	if c.Name != nil {
		if u, err = a.UpdateProfile(u, c.Name, nil); err != nil {
			return nil, err
		}
	}
	apply(u, c)
	if err := a.users.UpdateUser(u); err != nil {
		return nil, err
	}
	if c.Password != nil {
		if err := domain.CheckPassword(*c.Password); err != nil {
			return nil, asFailure(err)
		}
		if err := a.users.SetPasswordHash(id, domain.HashPassword(*c.Password)); err != nil {
			return nil, err
		}
		if err := a.users.DeleteUserSessions(id, ""); err != nil { // a new password logs them out everywhere
			return nil, err
		}
	}
	return u, nil
}

// Delete removes an account, but not one's own: there is always an administrator.
func (a *Accounts) Delete(by *domain.User, id int64) error {
	if id == by.ID {
		return fail(409, "own_account", "You cannot delete your own account")
	}
	u, err := a.users.UserByID(id)
	if err != nil {
		return err
	}
	if u == nil {
		return fail(404, "no_such_user", "There is no such user")
	}
	return a.users.DeleteUser(id)
}

// asFailure answers a ValueError with 400 (see valueFailure).
func asFailure(err error) error {
	var ve *domain.ValueError
	if errors.As(err, &ve) {
		return valueFailure(ve)
	}
	return err
}
