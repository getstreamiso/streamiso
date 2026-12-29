// The people who use StreamISO: their accounts, what they may do, and their passwords.

package domain

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// User is an account. An administrator may do everything; anyone else may edit the discs' details only with
// CanEdit, and sees the discs of every library (AllLibraries) or of those in Libraries. A Kids account sees,
// of those, only what is rated for children (KidsMayWatch).
type User struct {
	ID           int64
	Username     string // what it logs in with: a code of lowercase letters and digits (CleanUsername)
	Name         string // the name shown
	Admin        bool
	CanEdit      bool
	AllLibraries bool     // every library, the ones made later too
	Libraries    []string // else the ids of the libraries it sees (Library.ID)
	Kids         bool
	Lang         string // the interface's language ("en", "pt-BR"), or "" for the browser's
	Created      int64
	// JellyfinID links the account to a Jellyfin user, whose password it logs in with ("" for an account of
	// StreamISO's own, with its own password).
	JellyfinID string
	Avatar     string // the id of the avatar the user chose (domain.Avatar), or "" for none
	Quality    string // the most the user's discs play at (Qualities), unless a device asks for its own
}

// CanSee tells whether the user may see and play the disc, given the libraries and the disc's age rating.
func (u *User) CanSee(d *Disc, libraries []Library, ageRating string) bool {
	if u.Admin {
		return true
	}
	if u.Kids && !KidsMayWatch(d, ageRating) {
		return false
	}
	if u.AllLibraries {
		return true
	}
	for _, l := range libraries {
		if slices.Contains(u.Libraries, l.ID) && slices.Contains(d.Libraries, l.Name) {
			return true
		}
	}
	return false
}

// KidsMaxAge is the oldest age rating a Kids account sees.
const KidsMaxAge = 12

// KidsMayWatch tells whether a Kids account sees the disc: a CD, or a film or series rated for KidsMaxAge or
// younger. One with no rating, or one not known, is not seen.
func KidsMayWatch(d *Disc, ageRating string) bool {
	if d.Kind == "cd" {
		return true
	}
	age, ok := MinAge(ageRating)
	return ok && age <= KidsMaxAge
}

// The ratings with no age in them: Brazil's, the United States' (films and TV) and others TMDB gives.
var ratingAges = map[string]int{"L": 0, "AL": 0, "LIVRE": 0, "ER": 0, "G": 0, "U": 0, "TP": 0, "ALL": 0,
	"TV-Y": 0, "TV-G": 0, "PG": 10, "TV-PG": 10, "R": 17, "TV-MA": 17, "X": 18}

var ratingNumber = regexp.MustCompile(`\d+`)

// MinAge is the age a rating is for ("12", "A14", "PG-13", "TV-Y7", "PG"); false for none, or one not known.
func MinAge(rating string) (int, bool) {
	r := strings.ToUpper(strings.TrimSpace(rating))
	if age, ok := ratingAges[r]; ok {
		return age, true
	}
	if n := ratingNumber.FindString(r); n != "" {
		age, err := strconv.Atoi(n)
		return age, err == nil && age <= 21
	}
	return 0, false
}

// MayEdit tells whether the user may change the discs' details and covers.
func (u *User) MayEdit() bool { return u.Admin || u.CanEdit }

// CleanLibraryIDs keeps the ids of libraries there are, once each, in the libraries' order.
func CleanLibraryIDs(ids []string, libraries []Library) []string {
	out := []string{}
	for _, l := range libraries {
		if slices.Contains(ids, l.ID) {
			out = append(out, l.ID)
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

var usernameChars = regexp.MustCompile(`^[a-z0-9]{3,32}$`)

// CleanUsername is the username in lower case, or a ValueError: 3 to 32 letters (a to z) and digits, with no
// spaces, accents or symbols.
func CleanUsername(name string) (string, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !usernameChars.MatchString(name) {
		return "", &ValueError{Code: "bad_username", Msg: "Use 3 to 32 letters (a to z) and digits, with no spaces, accents or symbols"}
	}
	return name, nil
}

// CheckDisplayName is the name shown, trimmed, or a ValueError.
func CheckDisplayName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.ContainsAny(name, "\x00\r\n\t") {
		return "", &ValueError{Code: "bad_display_name", Msg: "Use a name of 1 to 64 characters"}
	}
	return name, nil
}

// The letters with accents a username is made from, without them.
var plainLetters = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "å", "a", "é", "e", "è", "e",
	"ê", "e", "ë", "e", "í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n", "ý", "y", "ÿ", "y")

// UsernameFrom makes a username from a name (a Jellyfin user's): its letters and digits, without accents, in
// lower case, and a number after it when taken says the name is someone's.
func UsernameFrom(name string, taken func(string) bool) string {
	var b strings.Builder
	for _, r := range plainLetters.Replace(strings.ToLower(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	base := b.String()
	if len(base) > 28 {
		base = base[:28]
	}
	if len(base) < 3 {
		base = "user" + base
	}
	u := base
	for i := 2; taken(u); i++ {
		u = base + strconv.Itoa(i)
	}
	return u
}

// CheckPassword returns a ValueError for a new password that cannot be used. The ones set before, when 4 characters
// were enough, still log in.
func CheckPassword(pw string) error {
	if utf8.RuneCountInString(pw) < 8 || len(pw) > 256 {
		return &ValueError{Code: "bad_password", Msg: "Use a password of 8 to 256 characters"}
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
