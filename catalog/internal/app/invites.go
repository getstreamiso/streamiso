package app

// Invitations: an administrator makes a link, with the new account's rights and maybe its name; whoever opens it
// makes the password (and the name, if none was given), and is logged in.

import (
	"log"
	"time"

	"streamiso/internal/domain"
)

// Invite makes an invitation with the rights of the change (an ordinary user who sees every kind of disc, if none
// are given) and its name, if one is. The token is shown only now: it is what the link carries.
func (a *Accounts) Invite(by *domain.User, c UserChange) (*domain.Invite, string, error) {
	inv := &domain.Invite{Kinds: domain.AllKinds, By: by.ID, ByName: by.Name}
	if c.Name != nil && *c.Name != "" {
		n, err := a.freeName(*c.Name)
		if err != nil {
			return nil, "", err
		}
		inv.Name = n
	}
	u := inv.User()
	apply(u, c)
	inv.Admin, inv.CanEdit, inv.Kinds = u.Admin, u.CanEdit, u.Kinds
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

// AcceptInvite makes the invitation's account, with its name or else the one given, and logs the browser in.
func (a *Accounts) AcceptInvite(token, name, password, lang string, c Client) (*domain.User, string, error) {
	a.mu.Lock() // one account at a time, as the setup: two guests may not take one name
	defer a.mu.Unlock()
	inv, err := a.InviteFor(token)
	if err != nil {
		return nil, "", err
	}
	if inv.Name != "" {
		name = inv.Name
	}
	u := inv.User()
	u.Lang = domain.CleanLang(lang)
	hash, err := a.newAccount(u, name, password)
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
	session, _, err := a.newSession(u.ID, domain.SessionWeb, c)
	return u, session, err
}
