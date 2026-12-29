package app

// Quick Connect: an app logs in without typing a password on a TV remote. It asks for a code (6 digits) and
// shows it; someone logged in elsewhere (a phone, a computer) types the code in StreamISO, which logs the app
// in as them. The app learns it by asking, with a secret only it knows, until the code is used or expires.
//
// The requests live in memory: a restart forgets them, and the app asks for a new code. A code works for
// QuickConnectLife. Six digits can be guessed, so each user may type a wrong code only a few times (the login
// throttle); and there are at most maxQuickConnect requests waiting at once.

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"math/big"
	"strconv"
	"time"

	"streamiso/internal/domain"
)

// QuickConnectLife is how long a code works.
const QuickConnectLife = 5 * time.Minute

const (
	maxQuickConnect     = 50 // waiting at once
	maxQuickConnectAddr = 10 // of them, from one address: one device cannot keep every other out
)

type quickConnect struct {
	code, secret string
	client       Client
	expires      time.Time
	userID       int64  // who let it in; 0 while it waits
	token        string // the app's login, made then, until the app takes it
}

// QuickConnectRequest is what an app gets when it asks for a code.
type QuickConnectRequest struct {
	Code, Secret string
	Expires      int64 // Unix seconds
}

// QuickConnectAnswer is what an app learns when it asks about its code: it waits, or it is let in (then the
// token is there, and the request is gone).
type QuickConnectAnswer struct {
	User  *domain.User
	Token string
}

// sweepQuickConnect drops the expired requests. a.qcMu is held.
func (a *Accounts) sweepQuickConnect(t time.Time) {
	for k, q := range a.quickConnect {
		if !t.Before(q.expires) {
			delete(a.quickConnect, k)
		}
	}
}

// StartQuickConnect gives an app a code to show and the secret it asks with.
func (a *Accounts) StartQuickConnect(c Client) (*QuickConnectRequest, error) {
	if a.SetupNeeded() {
		return nil, fail(409, "setup_required", "StreamISO is not set up yet")
	}
	a.qcMu.Lock()
	defer a.qcMu.Unlock()
	t := time.Now()
	a.sweepQuickConnect(t)
	if len(a.quickConnect) >= maxQuickConnect {
		return nil, fail(429, "quick_connect_busy", "Too many devices are waiting for Quick Connect: try again in a few minutes")
	}
	same := 0
	for _, q := range a.quickConnect {
		if q.client.Addr == c.Addr {
			same++
		}
	}
	if same >= maxQuickConnectAddr {
		return nil, fail(429, "quick_connect_busy", "Too many devices are waiting for Quick Connect: try again in a few minutes")
	}
	q := &quickConnect{client: c, expires: t.Add(QuickConnectLife)}
	for q.code == "" || a.codeTaken(q.code) {
		n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
		if err != nil {
			return nil, err
		}
		q.code = fmt.Sprintf("%06d", n.Int64())
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	q.secret = base64.RawURLEncoding.EncodeToString(b)
	a.quickConnect[q.secret] = q
	return &QuickConnectRequest{Code: q.code, Secret: q.secret, Expires: q.expires.Unix()}, nil
}

func (a *Accounts) codeTaken(code string) bool {
	for _, q := range a.quickConnect {
		if q.code == code {
			return true
		}
	}
	return false
}

// PollQuickConnect tells an app whether its code was used. Once it was, the app is logged in (an app's
// session, as the user who typed the code) and the request is gone. 404 no_such_request for a secret that is
// unknown or expired: the app asks for a new code.
func (a *Accounts) PollQuickConnect(secret string) (*QuickConnectAnswer, error) {
	a.qcMu.Lock()
	a.sweepQuickConnect(time.Now())
	found := a.quickConnect[secret]
	var q quickConnect // a copy: AuthorizeQuickConnect may change it once the lock is given back
	if found != nil {
		if q = *found; q.userID != 0 {
			delete(a.quickConnect, secret)
		}
	}
	a.qcMu.Unlock()
	if found == nil {
		return nil, fail(404, "no_such_request", "This code expired: ask for a new one")
	}
	if q.userID == 0 {
		return &QuickConnectAnswer{}, nil
	}
	u, err := a.users.UserByID(q.userID)
	if err != nil {
		return nil, err
	}
	if u == nil { // deleted meanwhile, with its sessions
		return nil, fail(404, "no_such_request", "This code expired: ask for a new one")
	}
	return &QuickConnectAnswer{User: u, Token: q.token}, nil
}

// QuickConnectDevice is the app showing a code, for whoever typed it to see what it is before letting it in: a link
// can bring someone else's code. A wrong code counts, as in AuthorizeQuickConnect.
func (a *Accounts) QuickConnectDevice(by *domain.User, code string) (Client, error) {
	who := "quick-connect:" + strconv.FormatInt(by.ID, 10)
	if a.throttled(who) {
		return Client{}, tooManyCodes()
	}
	a.qcMu.Lock()
	defer a.qcMu.Unlock()
	a.sweepQuickConnect(time.Now())
	for _, q := range a.quickConnect {
		if q.code == code && q.userID == 0 {
			c := q.client
			c.Name = domain.CleanDeviceName(c.Name)
			return c, nil
		}
	}
	a.failed(who)
	return Client{}, badCode()
}

func tooManyCodes() error {
	return fail(429, "too_many_attempts", "Too many wrong codes: try again in a few minutes")
}

func badCode() error {
	return fail(404, "bad_code", "There is no device showing this code: check it, or ask the device for a new one")
}

// AuthorizeQuickConnect lets in, as by, the app showing the code, and gives the name of its device. The app's
// login is made now, so that it is in the list of devices at once (and can be logged out); the app takes its
// token when it next asks, within QuickConnectLife. A wrong code counts as a wrong password of by's (the login
// throttle), so that codes cannot be tried one by one.
func (a *Accounts) AuthorizeQuickConnect(by *domain.User, code string) (string, error) {
	who := "quick-connect:" + strconv.FormatInt(by.ID, 10)
	if a.throttled(who) {
		return "", tooManyCodes()
	}
	a.qcMu.Lock()
	defer a.qcMu.Unlock()
	t := time.Now()
	a.sweepQuickConnect(t)
	for _, q := range a.quickConnect {
		if q.code == code && q.userID == 0 {
			token, _, err := a.newSession(by.ID, domain.SessionApp, q.client)
			if err != nil {
				return "", err
			}
			q.userID, q.token, q.expires = by.ID, token, t.Add(QuickConnectLife)
			name := domain.CleanDeviceName(q.client.Name)
			if name == "" {
				name = "an app"
			}
			return name, nil
		}
	}
	a.failed(who)
	return "", badCode()
}
