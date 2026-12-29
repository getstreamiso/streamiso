package app

// Accounts: the first-run setup, logging in and out (browsers, apps, API keys), each user's profile and
// connected devices, and the administrator's management of the accounts.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// SessionIdle is how long a browser's session lasts unused.
var SessionIdle = (&domain.Session{Kind: domain.SessionWeb}).Idle()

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
	swept    time.Time              // when the old failures of every address were last dropped
	checking chan struct{}          // the passwords being checked: each takes a CPU for a good part of a second

	mediaSecret func() []byte
	serverID    func() string

	qcMu         sync.Mutex
	quickConnect map[string]*quickConnect // by secret (quickconnect.go)

	activity *ActivityLog           // the logins, and the wrong passwords
	jellyfin ports.Jellyfin         // nil: no login with Jellyfin accounts (jellyfin.go)
	settings func() domain.Settings // where the Jellyfin settings are
}

// Client is who logs in: the User-Agent, the address, and the name an app gives its device.
type Client struct {
	Agent, Addr, Name string
}

func NewAccounts(users ports.Users) *Accounts {
	a := &Accounts{users: users, failures: map[string][]time.Time{}, quickConnect: map[string]*quickConnect{},
		checking: make(chan struct{}, 2)}
	a.mediaSecret = sync.OnceValue(func() []byte {
		v, err := users.Secret("media", func() []byte {
			b := make([]byte, 32)
			_, _ = rand.Read(b)
			return b
		})
		if err != nil {
			panic(err)
		}
		return v
	})
	a.serverID = sync.OnceValue(func() string {
		v, err := users.Secret("server-id", func() []byte {
			b := make([]byte, 16)
			_, _ = rand.Read(b)
			return []byte(hex.EncodeToString(b))
		})
		if err != nil {
			panic(err)
		}
		return string(v)
	})
	return a
}

// ServerID tells this server apart from others, the same at every address it is reached by and across
// restarts: an app that finds it on the network and by its Tailscale name knows it is one server.
func (a *Accounts) ServerID() string {
	return a.serverID()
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
func (a *Accounts) Setup(username, name, password, lang string, c Client) (*domain.User, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.SetupNeeded() {
		return nil, "", fail(409, "setup_done", "StreamISO is already set up")
	}
	u := &domain.User{Admin: true, CanEdit: true, AllLibraries: true, Lang: domain.CleanLang(lang)}
	if err := a.create(u, username, name, password); err != nil {
		return nil, "", err
	}
	log.Printf("Set up: %q is the administrator", u.Name)
	token, _, err := a.newSession(u.ID, domain.SessionWeb, c)
	return u, token, err
}

func (a *Accounts) create(u *domain.User, username, name, password string) error {
	hash, err := a.newAccount(u, username, name, password)
	if err != nil {
		return err
	}
	return a.users.CreateUser(u, hash)
}

// newAccount checks the username, name and password of an account about to be made, and sets its names and
// creation time: it gives the password's hash. With no name, the username is shown.
func (a *Accounts) newAccount(u *domain.User, username, name, password string) (string, error) {
	var err error
	if u.Username, err = a.freeUsername(username); err != nil {
		return "", err
	}
	if strings.TrimSpace(name) == "" {
		name = u.Username
	}
	if u.Name, err = domain.CheckDisplayName(name); err != nil {
		return "", asFailure(err)
	}
	if err := domain.CheckPassword(password); err != nil {
		return "", asFailure(err)
	}
	u.Created = now()
	return domain.HashPassword(password), nil
}

// freeUsername is the username, cleaned, if it can be an account's and no account has it.
func (a *Accounts) freeUsername(name string) (string, error) {
	n, err := domain.CleanUsername(name)
	if err != nil {
		return "", asFailure(err)
	}
	if other, _, err := a.users.UserByUsername(n); err != nil {
		return "", err
	} else if other != nil {
		return "", fail(409, "user_exists", "There is already a user with that username")
	}
	return n, nil
}

func (a *Accounts) newSession(uid int64, kind string, c Client) (string, *domain.Session, error) {
	token, hash := domain.NewToken()
	agent := c.Agent
	if len(agent) > 200 {
		agent = agent[:200]
	}
	t := now()
	ss := &domain.Session{UserID: uid, Kind: kind, Name: domain.CleanDeviceName(c.Name), Agent: agent, Addr: c.Addr,
		Created: t, Seen: t}
	if err := a.users.CreateSession(hash, ss); err != nil {
		return "", nil, err
	}
	if kind != domain.SessionKey && a.activity != nil { // a key is made by its own line (key_created)
		if u, _ := a.users.UserByID(uid); u != nil {
			a.activity.Record(u, domain.ActivityLogin, nil, kind, c)
		}
	}
	return token, ss, nil
}

// UseActivity gives the accounts the activity log.
func (a *Accounts) UseActivity(l *ActivityLog) { a.activity = l }

// User is the account of an id, or nil.
func (a *Accounts) User(id int64) *domain.User {
	u, _ := a.users.UserByID(id)
	return u
}

// UserName is the name a user shows ("" for none).
func (a *Accounts) UserName(id int64) string {
	if u, _ := a.users.UserByID(id); u != nil {
		return userName(u)
	}
	return ""
}

// Login checks a username and password and opens a session of that kind (a browser's or an app's). The client's
// address counts the wrong passwords.
func (a *Accounts) Login(name, password, kind string, c Client) (*domain.User, string, error) {
	from := c.Addr
	if a.SetupNeeded() {
		return nil, "", fail(409, "setup_required", "StreamISO is not set up yet")
	}
	right, ok := a.attempt(from)
	if !ok {
		return nil, "", fail(429, "too_many_attempts", "Too many wrong passwords: try again in a few minutes")
	}
	u, hash, err := a.users.UserByUsername(strings.ToLower(strings.TrimSpace(name)))
	if err != nil {
		right()
		return nil, "", err
	}
	switch {
	case u != nil && u.JellyfinID == "": // StreamISO's own account
		if !a.matches(password, hash) {
			u = nil
		}
	case a.jellyfinOn():
		if u, err = a.jellyfinLogin(name, password); err != nil {
			right() // Jellyfin's failure, not a wrong password
			return nil, "", err
		}
	default:
		a.matches(password, dummyHash()) // the same time as a wrong password
		u = nil
	}
	if u == nil {
		tried := strings.TrimSpace(name)
		if len(tried) > 64 {
			tried = tried[:64]
		}
		a.activity.Record(&domain.User{Username: tried}, domain.ActivityLoginFailed, nil, kind, c)
		return nil, "", fail(401, "wrong_login", "Wrong name or password")
	}
	right()
	token, _, err := a.newSession(u.ID, kind, c)
	return u, token, err
}

// matches is domain.PasswordMatches, two at a time: many logins at once, from many addresses, leave the CPU to the
// discs playing.
func (a *Accounts) matches(password, hash string) bool {
	a.checking <- struct{}{}
	defer func() { <-a.checking }()
	return domain.PasswordMatches(password, hash)
}

// dummyHash is checked against for a name that has no account, made on first use.
var dummyHash = sync.OnceValue(func() string { return domain.HashPassword("not a password") })

// attempt counts a password as wrong before it is checked, so that many sent at once do not all pass the count;
// right takes it back. ok is false after too many.
func (a *Accounts) attempt(from string) (right func(), ok bool) {
	a.failMu.Lock()
	defer a.failMu.Unlock()
	if a.tooMany(from) {
		return nil, false
	}
	at := time.Now()
	a.failures[from] = append(a.failures[from], at)
	return func() {
		a.failMu.Lock()
		defer a.failMu.Unlock()
		list := a.failures[from]
		for i, t := range list {
			if t.Equal(at) {
				a.failures[from] = append(list[:i:i], list[i+1:]...)
				return
			}
		}
	}, true
}

func (a *Accounts) throttled(from string) bool {
	a.failMu.Lock()
	defer a.failMu.Unlock()
	return a.tooMany(from)
}

// tooMany is throttled, with failMu held.
func (a *Accounts) tooMany(from string) bool {
	cut := time.Now().Add(-failureWindow)
	if time.Since(a.swept) > failureWindow { // the addresses that never came back
		a.swept = time.Now()
		for k, list := range a.failures {
			if len(list) == 0 || !list[len(list)-1].After(cut) {
				delete(a.failures, k)
			}
		}
	}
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

// Who is the user and session of a token, or nils. A cookie (bearer false) holds a browser's session; the
// Authorization header (bearer true) an app's or an API key. A session unused too long ends here. Its last
// use is written at most once a minute, so the status poll does not write every second.
func (a *Accounts) Who(token string, bearer bool, addr string) (*domain.User, *domain.Session) {
	if token == "" {
		return nil, nil
	}
	ss, u, err := a.users.SessionByToken(domain.TokenHash(token))
	if err != nil {
		panic(err)
	}
	if ss == nil || (ss.Kind == domain.SessionWeb) == bearer {
		return nil, nil
	}
	t := now()
	if ss.Lapsed(t) {
		_ = a.users.DeleteSessionByID(ss.ID)
		return nil, nil
	}
	if t-ss.Seen >= 60 || ss.Addr != addr {
		_ = a.users.TouchSession(ss.ID, t, addr)
		ss.Seen, ss.Addr = t, addr
	}
	return u, ss
}

// MediaToken is a token for the user's covers and plain video, for a day (domain.MediaToken). It is the same all through
// an hour: the covers' addresses carry it, and with a new one at each answer a TV loaded every cover again.
func (a *Accounts) MediaToken(uid int64) string {
	const hour = 3600
	return domain.MediaToken(a.mediaSecret(), uid, (now()/hour+1)*hour+int64(domain.MediaTokenLife/time.Second))
}

// MediaUser is the user of a media token, or nil.
func (a *Accounts) MediaUser(token string) *domain.User {
	uid := domain.MediaTokenUser(a.mediaSecret(), token, now())
	if uid == 0 {
		return nil
	}
	u, err := a.users.UserByID(uid)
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

// ---------------------------------------------------------------------------------- devices and API keys

// Sessions lists the logins of a user (of everyone for uid 0), or with keys the API keys.
func (a *Accounts) Sessions(uid int64, keys bool) ([]domain.Session, error) {
	return a.users.ListSessions(uid, keys)
}

// Revoke ends a login (keys false) or deletes an API key (keys true). Anyone may end their own logins; an
// administrator, anyone's.
func (a *Accounts) Revoke(by *domain.User, id int64, keys bool) error {
	ss, err := a.users.SessionByID(id)
	if err != nil {
		return err
	}
	if ss == nil || (ss.Kind == domain.SessionKey) != keys || (!by.Admin && ss.UserID != by.ID) {
		return fail(404, "no_such_device", "There is no such device or key")
	}
	return a.users.DeleteSessionByID(id)
}

// CreateKey makes an API key, which acts as the administrator who made it. The token is shown only now.
func (a *Accounts) CreateKey(by *domain.User, name string) (*domain.Session, string, error) {
	name = domain.CleanDeviceName(name)
	if name == "" {
		return nil, "", fail(400, "bad_key_name", "Give the key a name")
	}
	token, ss, err := a.newSession(by.ID, domain.SessionKey, Client{Name: name})
	return ss, token, err
}

// ---------------------------------------------------------------------------------- one's own profile

// UpdateProfile changes one's own name shown and language (a nil leaves it).
func (a *Accounts) UpdateProfile(u *domain.User, name, lang *string) (*domain.User, error) {
	changed := *u
	if name != nil {
		n, err := domain.CheckDisplayName(*name)
		if err != nil {
			return nil, asFailure(err)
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

// SetQuality sets the quality one's discs play at (domain.Qualities).
func (a *Accounts) SetQuality(u *domain.User, quality string) (*domain.User, error) {
	if err := domain.CheckQuality(quality); err != nil {
		return nil, asFailure(err)
	}
	changed := *u
	changed.Quality = quality
	if err := a.users.UpdateUser(&changed); err != nil {
		return nil, err
	}
	return &changed, nil
}

// SetDeviceQuality sets the quality a device asks for: one's own devices, or anyone's for an administrator.
func (a *Accounts) SetDeviceQuality(by *domain.User, id int64, quality string) (*domain.Session, error) {
	if err := domain.CheckQuality(quality); err != nil {
		return nil, asFailure(err)
	}
	ss, err := a.users.SessionByID(id)
	if err != nil {
		return nil, err
	}
	if ss == nil || ss.Kind == domain.SessionKey || (!by.Admin && ss.UserID != by.ID) {
		return nil, fail(404, "no_such_device", "There is no such device or key")
	}
	if err := a.users.SetSessionQuality(id, quality); err != nil {
		return nil, err
	}
	ss.Quality = quality
	return ss, nil
}

// ChangePassword changes one's own password, given the current one, and ends one's other sessions and
// invitations. One's API keys stay: the scripts that use them know nothing of the password.
func (a *Accounts) ChangePassword(u *domain.User, current, next, keepToken string) error {
	if u.JellyfinID != "" {
		return jellyfinPassword()
	}
	right, ok := a.attempt("password:" + strconv.FormatInt(u.ID, 10))
	if !ok {
		return fail(429, "too_many_attempts", "Too many wrong passwords: try again in a few minutes")
	}
	_, hash, err := a.users.UserByUsername(u.Username)
	if err != nil {
		right()
		return err
	}
	if !a.matches(current, hash) {
		return fail(403, "wrong_password", "The current password is wrong")
	}
	right()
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
	if err := a.users.DeleteUserSessions(u.ID, keep); err != nil {
		return err
	}
	return a.users.DeleteUserAccess(u.ID, false)
}

// ---------------------------------------------------------------------------------- the administrator's

// UserChange is what an administrator sets on an account; nil fields stay as they are.
type UserChange struct {
	Username     *string
	Name         *string
	Password     *string
	Admin        *bool
	CanEdit      *bool
	AllLibraries *bool
	Libraries    *[]string // library ids
	Kids         *bool
}

func (a *Accounts) List() ([]domain.User, error) { return a.users.ListUsers() }

// Create makes an account; with no rights given, an ordinary user who sees every library.
func (a *Accounts) Create(c UserChange) (*domain.User, error) {
	if c.Username == nil || c.Password == nil {
		return nil, fail(400, "bad_username", "Give a username and a password")
	}
	u := &domain.User{AllLibraries: true}
	a.apply(u, c)
	name := ""
	if c.Name != nil {
		name = *c.Name
	}
	if err := a.create(u, *c.Username, name, *c.Password); err != nil {
		return nil, err
	}
	return u, nil
}

// apply sets the rights of the change. An administrator sees everything, so is never a Kids account.
func (a *Accounts) apply(u *domain.User, c UserChange) {
	if c.Admin != nil {
		u.Admin = *c.Admin
	}
	if c.CanEdit != nil {
		u.CanEdit = *c.CanEdit
	}
	if c.AllLibraries != nil {
		u.AllLibraries = *c.AllLibraries
	}
	if c.Libraries != nil {
		var libs []domain.Library
		if a.settings != nil {
			libs = a.settings().Libraries
		}
		u.Libraries = domain.CleanLibraryIDs(*c.Libraries, libs)
	}
	if c.Kids != nil {
		u.Kids = *c.Kids
	}
	if u.Admin {
		u.Kids = false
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
	if c.Password != nil && u.JellyfinID != "" {
		return nil, jellyfinPassword()
	}
	if c.Password != nil { // checked before anything changes
		if err := domain.CheckPassword(*c.Password); err != nil {
			return nil, asFailure(err)
		}
	}
	if c.Username != nil {
		n, err := domain.CleanUsername(*c.Username)
		if err != nil {
			return nil, asFailure(err)
		}
		if n != u.Username {
			if n, err = a.freeUsername(n); err != nil {
				return nil, err
			}
			u.Username = n
		}
	}
	if c.Name != nil {
		if u.Name, err = domain.CheckDisplayName(*c.Name); err != nil {
			return nil, asFailure(err)
		}
	}
	was := u.Admin
	a.apply(u, c)
	if err := a.users.UpdateUser(u); err != nil {
		return nil, err
	}
	// what only an administrator makes, and what someone who had the account may have made
	if (was && !u.Admin) || (c.Password != nil && id != by.ID) {
		if err := a.users.DeleteUserAccess(id, true); err != nil {
			return nil, err
		}
	}
	if c.Password != nil {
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
