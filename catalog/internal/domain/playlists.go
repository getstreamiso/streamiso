package domain

import (
	"strings"
	"unicode/utf8"
)

// A Playlist is a user's own list of things to play one after the other: whole discs, a DVD's titles (an episode,
// an extra), a title from one of its chapters, a CD's tracks, from any disc. Nobody else sees it.
type Playlist struct {
	ID      int64
	UserID  int64
	Name    string
	Created int64
	Updated int64
	Items   []PlaylistItem
}

// A PlaylistItem is one thing a playlist plays: a disc (by its ID), and where in it.
type PlaylistItem struct {
	Disc    string
	Title   int64 // a DVD's title, from 1: it plays to the title's end; 0 for the whole disc
	Chapter int64 // the chapter of that title it starts at, from 1; 0 for the title's start
	Track   int64 // a CD's track, from 1: that track alone; 0 for the whole disc
}

// Whole says the item is a whole disc, played as Play plays it (from its first episode or its film, to its end).
func (it PlaylistItem) Whole() bool { return it.Title == 0 && it.Track == 0 }

// Limits of a playlist.
const (
	MaxPlaylistName  = 100
	MaxPlaylistItems = 500
	MaxPlaylists     = 200 // a user's
)

// CleanPlaylistName is a playlist's name as kept: trimmed, one line. The error says it is empty or too long.
func CleanPlaylistName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	switch {
	case name == "":
		return "", &ValueError{Code: "playlist_name_missing", Msg: "Give the playlist a name"}
	case utf8.RuneCountInString(name) > MaxPlaylistName:
		return "", &ValueError{Code: "playlist_name_too_long", Msg: "The playlist's name is too long",
			Params: map[string]any{"max": MaxPlaylistName}}
	}
	return name, nil
}

// CheckItem says what is wrong with an item, if anything, for the disc it names (nil: no such disc).
func CheckItem(it PlaylistItem, d *Disc) error {
	bad := func(msg string) error { return &ValueError{Code: "bad_playlist_item", Msg: msg} }
	switch {
	case d == nil:
		return &ValueError{Code: "no_such_disc", Msg: "No such disc"}
	case it.Title < 0 || it.Chapter < 0 || it.Track < 0 || it.Title > 999 || it.Chapter > 999 || it.Track > 999:
		return bad("A title, chapter or track out of range")
	case it.Track > 0 && (d.Kind != "cd" || it.Title > 0 || it.Chapter > 0):
		return bad("Only a CD has tracks")
	case it.Track > 0 && int(it.Track) > len(d.Tracks):
		return bad("The CD has no such track")
	case it.Title > 0 && (d.Kind != "dvd" || d.Format == "bluray"):
		return bad("Only a DVD has titles to play")
	case it.Chapter > 0 && it.Title == 0:
		return bad("A chapter needs its title")
	}
	return nil
}
