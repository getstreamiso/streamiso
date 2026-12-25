// The people who use StreamISO: their accounts, what they may do, and their passwords.

package domain

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The kinds of disc a user may be given access to.
const (
	KindDVD    = "dvd"
	KindBluray = "bluray"
	KindCD     = "cd"
)

// AllKinds is every kind of disc, the access a new user gets.
var AllKinds = []string{KindDVD, KindBluray, KindCD}

// User is an account. An administrator may do everything; anyone else may edit the discs' details only with
// CanEdit, and sees only the kinds of disc in Kinds.
type User struct {
	ID      int64
	Name    string
	Admin   bool
	CanEdit bool
	Kinds   []string
	Lang    string // the interface's language ("en", "pt-BR"), or "" for the browser's
	Created int64
	// JellyfinID links the account to a Jellyfin user, whose password it logs in with ("" for an account of
	// StreamISO's own, with its own password).
	JellyfinID string
	Avatar     string // the id of the avatar the user chose (domain.Avatar), or "" for none
}

// AccessKind is the kind a disc counts as for access: a Blu-ray apart from DVDs.
func AccessKind(d *Disc) string {
	switch {
	case d.Kind == "cd":
		return KindCD
	case d.Format == "bluray":
		return KindBluray
	}
	return KindDVD
}

// CanSee tells whether the user may see and play the disc.
func (u *User) CanSee(d *Disc) bool {
	if u.Admin {
		return true
	}
	k := AccessKind(d)
	for _, x := range u.Kinds {
		if x == k {
			return true
		}
	}
	return false
}

// MayEdit tells whether the user may change the discs' details and covers.
func (u *User) MayEdit() bool { return u.Admin || u.CanEdit }

// CleanKinds keeps the known kinds, once each, in their usual order.
func CleanKinds(kinds []string) []string {
	out := []string{}
	for _, k := range AllKinds {
		for _, x := range kinds {
			if x == k {
				out = append(out, k)
				break
			}
		}
	}
	return out
}

// Langs are the interface's languages.
var Langs = []string{"en", "pt-BR"}

// CleanLang is a known language, or "" (the browser's).
func CleanLang(l string) string {
	for _, x := range Langs {
		if x == l {
			return l
		}
	}
	return ""
}

// CheckUserName is the name, trimmed, or a ValueError.
func CheckUserName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.ContainsAny(name, "\x00\r\n\t") {
		return "", &ValueError{Code: "bad_user_name", Msg: "Use a name of 1 to 64 characters"}
	}
	return name, nil
}

// CheckPassword returns a ValueError for a password that cannot be used.
func CheckPassword(pw string) error {
	if len(pw) < 4 || len(pw) > 256 {
		return &ValueError{Code: "bad_password", Msg: "Use a password of 4 to 256 characters"}
	}
	return nil
}

// ---------------------------------------------------------------------------------- passwords

// pbkdf2Rounds is OWASP's advice for PBKDF2-HMAC-SHA256. A stored hash names its own count, so it can grow.
const pbkdf2Rounds = 600_000

// HashPassword is the password as stored: "pbkdf2-sha256$rounds$salt$key", with a random salt.
func HashPassword(pw string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	return hashWith(pw, salt, pbkdf2Rounds)
}

func hashWith(pw string, salt []byte, rounds int) string {
	key, err := pbkdf2.Key(sha256.New, pw, salt, rounds, 32)
	if err != nil {
		panic(err) // only for parameters outside FIPS limits, which these are not
	}
	enc := base64.RawStdEncoding
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", rounds, enc.EncodeToString(salt), enc.EncodeToString(key))
}

// PasswordMatches tells whether the password is the one a stored hash was made from.
func PasswordMatches(pw, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	rounds, err := strconv.Atoi(parts[1])
	if err != nil || rounds < 1 || rounds > 10_000_000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hashWith(pw, salt, rounds)), []byte(stored)) == 1
}

// NewToken is a random secret for a login session, and the form it is stored in (its SHA-256), so the
// database alone does not let anyone in.
func NewToken() (token, stored string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, TokenHash(token)
}

// TokenHash is how a token is stored and looked up.
func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
