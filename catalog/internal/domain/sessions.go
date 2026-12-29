// How a user stays logged in: the sessions of browsers and apps, the API keys of scripts, and the short media
// tokens that let <img> and <video> load covers and the plain video, which send no header.

package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"time"
)

// The kinds of session.
const (
	SessionWeb = "web" // a browser, known by its cookie
	SessionApp = "app" // an app (TV, phone), which keeps its token and sends it as "Authorization: Bearer"
	SessionKey = "key" // an API key an administrator made for a script; it never lapses
)

// Session is a login: one browser, one app on one device, or one API key.
type Session struct {
	ID      int64
	UserID  int64
	Kind    string
	Name    string // what the app called its device ("Living room TV"), or the API key's name
	Agent   string // the User-Agent it logged in with
	Addr    string // the address it was last used from
	Created int64
	Seen    int64
	Quality string // the most a disc opened from this device plays at (Qualities); "": its user's
}

// Idle is how long a session of this kind lasts unused; 0 is for ever.
func (s *Session) Idle() time.Duration {
	switch s.Kind {
	case SessionWeb:
		return 90 * 24 * time.Hour
	case SessionApp:
		return 365 * 24 * time.Hour
	}
	return 0
}

// Lapsed tells whether the session went unused too long, at the time now (Unix seconds).
func (s *Session) Lapsed(now int64) bool {
	idle := s.Idle()
	return idle > 0 && now-s.Seen > int64(idle/time.Second)
}

// CleanDeviceName is an app's name for its device, trimmed to 64 characters without control characters.
func CleanDeviceName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	if r := []rune(name); len(r) > 64 {
		name = string(r[:64])
	}
	return name
}

// ---------------------------------------------------------------------------------- media tokens

// MediaTokenLife is how long a media token works. Clients get a new one with the library (GET /api/discs).
const MediaTokenLife = 24 * time.Hour

// StreamTokenLife is how long a stream's token opens it: longer than any film with its pauses, as a page or a TV that
// lost the stream opens it again with the same one.
const StreamTokenLife = 12 * time.Hour

// StreamToken lets a viewer open the stream of one of the player's sessions until expires (Unix seconds):
// "v1.<session>.<expires>.<signature>", signed with the player's admin password (ViewerTokens.cs in streamiso-player).
func StreamToken(admin, session string, expires int64) string {
	body := "v1." + session + "." + strconv.FormatInt(expires, 10)
	m := hmac.New(sha256.New, []byte(admin))
	m.Write([]byte("viewer." + body))
	return body + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// MediaToken lets the user's <img> and <video> load covers and the plain video until expires (Unix seconds):
// "<user>.<expires>.<signature>", signed with the server's secret. It opens nothing else.
func MediaToken(secret []byte, uid, expires int64) string {
	body := strconv.FormatInt(uid, 10) + "." + strconv.FormatInt(expires, 10)
	return body + "." + mediaSignature(secret, body)
}

// MediaTokenUser is the user a media token was made for, or 0 when it is not valid at the time now.
func MediaTokenUser(secret []byte, token string, now int64) int64 {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return 0
	}
	body := parts[0] + "." + parts[1]
	if !hmac.Equal([]byte(parts[2]), []byte(mediaSignature(secret, body))) {
		return 0
	}
	uid, err1 := strconv.ParseInt(parts[0], 10, 64)
	expires, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || uid <= 0 || now > expires {
		return 0
	}
	return uid
}

func mediaSignature(secret []byte, body string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("media:" + body))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
