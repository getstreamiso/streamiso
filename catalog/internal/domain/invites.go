package domain

import "time"

// Invite is a link an administrator sends to someone who has no account yet. It opens the sign-up with the
// rights already chosen and, if the administrator gave one, the name; the guest makes the password. It works
// once, and for InviteLife.
type Invite struct {
	ID           int64
	Username     string // the account's username, or "" for the guest to pick
	Name         string // the name shown, or "" for the guest to give
	Admin        bool
	CanEdit      bool
	AllLibraries bool
	Libraries    []string
	Kids         bool
	By           int64  // the administrator who made it
	ByName       string // and their name
	Created      int64
	Expires      int64
}

// InviteLife is how long an invitation can be used.
const InviteLife = 7 * 24 * time.Hour

// User is the account the invitation makes, before its name and creation time are set.
func (i *Invite) User() *User {
	return &User{Admin: i.Admin, CanEdit: i.CanEdit, AllLibraries: i.AllLibraries, Libraries: append([]string{}, i.Libraries...),
		Kids: i.Kids && !i.Admin}
}
