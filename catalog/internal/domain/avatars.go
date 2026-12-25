package domain

import "regexp"

// Avatar is a picture a user may take as theirs, found for a film or series of the library (see app.Avatars): one of
// its main characters (cartoons, anime), or one of its first actors (films and series with actors).
type Avatar struct {
	ID     string // the source and its id: "tmdb-17419", "tvdb-7240", "anilist-40", "fanart-123"
	Name   string // the character's or the actor's name; "" for a picture with no name (fanart.tv's)
	Role   string // the character an actor plays; "" for a character's own picture
	Title  string // the film or series it was found for, as the library names it
	Origin string // that title, as TMDB knows it: "movie:603", "tv:456"
	Order  int    // its place among the title's
}

// MaxAvatarsPerTitle is how many avatars a title gives at most: its main characters, or its first actors.
const MaxAvatarsPerTitle = 8

var avatarIDRE = regexp.MustCompile(`^(tmdb|tvdb|anilist|fanart)-[0-9a-z]{1,40}$`)

// ValidAvatarID tells whether id can be an avatar's (and so the name of its file).
func ValidAvatarID(id string) bool { return avatarIDRE.MatchString(id) }
