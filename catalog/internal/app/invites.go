package app

// Invitations: an administrator makes a link, with the new account's rights and maybe its name; whoever opens it
// makes the password (and the name, if none was given), and is logged in.

import (
	"log"
	"strings"
	"time"

	"streamiso/internal/domain"
)

// Invite makes an invitation with the rights of the change (an ordinary user who sees every library, if none
// are given) and its username and name, if they are. The token is shown only now: it is what the link carries.
func (a *Accounts) Invite(by *domain.User, c UserChange) (*domain.Invite, string, error) {
	inv := &domain.Invite{AllLibraries: true, By: by.ID, ByName: by.Name}
	if c.Username != nil && strings.TrimSpace(*c.Username) != "" {
		n, err := a.freeUsername(*c.Username)
		if err != nil {
			return nil, "", err
		}
		inv.Username = n
	}
	if c.Name != nil && strings.TrimSpace(*c.Name) != "" {
		n, err := domain.CheckDisplayName(*c.Name)
		if err != nil {
			return nil, "", asFailure(err)
		}
		inv.Name = n
	}
	u := inv.User()
	a.apply(u, c)
	inv.Admin, inv.CanEdit, inv.AllLibraries, inv.Libraries, inv.Kids = u.Admin, u.CanEdit, u.AllLibraries, u.Libraries, u.Kids
	inv.Created = now()
	inv.Expires = inv.Created + int64(domain.InviteLife/time.Second)
	token, hash := domain.NewToken()
	if err := a.users.CreateInvite(hash, inv); err != nil {
		return nil, "", err
	}
	return inv, token, nil
}

// Invites lists the invitations that can still be used.
func (a *Accounts) Invites() ([]domain.Invite, error) { return a.users.ListInvites(now()) }

// RevokeInvite deletes an invitation, so its link no longer works.
func (a *Accounts) RevokeInvite(id int64) error {
	ok, err := a.users.DeleteInvite(id)
	if err == nil && !ok {
		err = fail(404, "no_such_invite", "There is no such invitation")
	}
	return err
}

func badInvite() error {
	return fail(404, "invalid_invite", "This invitation cannot be used: it was used already, removed, or it lapsed")
}

// InviteFor is the invitation of a link's token.
func (a *Accounts) InviteFor(token string) (*domain.Invite, error) {
	if token == "" {
		return nil, badInvite()
	}
	inv, err := a.users.InviteByToken(domain.TokenHash(token), now())
	if err == nil && inv == nil {
		err = badInvite()
	}
	return inv, err
}

// AcceptInvite makes the invitation's account, with its username or else the one given, and the name given or
// else its own, and logs the browser in.
func (a *Accounts) AcceptInvite(token, username, name, password, lang string, c Client) (*domain.User, string, error) {
	a.mu.Lock() // one account at a time, as the setup: two guests may not take one name
	defer a.mu.Unlock()
	inv, err := a.InviteFor(token)
	if err != nil {
		return nil, "", err
	}
	if inv.Username != "" {
		username = inv.Username
	}
	if strings.TrimSpace(name) == "" {
		name = inv.Name
	}
	u := inv.User()
	u.Lang = domain.CleanLang(lang)
	hash, err := a.newAccount(u, username, name, password)
	if err != nil {
		return nil, "", err
	}
	ok, err := a.users.AcceptInvite(domain.TokenHash(token), now(), u, hash)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, "", badInvite()
	}
	log.Printf("%q made an account with %q's invitation", u.Name, inv.ByName)
	a.activity.Record(u, domain.ActivityInviteAccepted, nil, inv.ByName, c)
	session, _, err := a.newSession(u.ID, domain.SessionWeb, c)
	return u, session, err
}
