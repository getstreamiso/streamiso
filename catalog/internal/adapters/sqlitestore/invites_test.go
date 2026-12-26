package sqlitestore

import (
	"testing"

	"streamiso/internal/domain"
)

func TestInvites(t *testing.T) {
	s := open(t, files(t))
	ana := addUser(t, s, "Ana", true)
	bia := &domain.Invite{Username: "bia", Name: "Bia", CanEdit: true, Libraries: []string{"0000000c"}, Kids: true, By: ana.ID, Created: 100, Expires: 200}
	old := &domain.Invite{By: ana.ID, AllLibraries: true, Created: 10, Expires: 50}
	for h, inv := range map[string]*domain.Invite{"hb": bia, "ho": old} {
		if err := s.CreateInvite(h, inv); err != nil || inv.ID == 0 {
			t.Fatalf("CreateInvite: %v (id %d)", err, inv.ID)
		}
	}
	if inv, _ := s.InviteByToken("hb", 150); inv == nil || inv.Username != "bia" || inv.Name != "Bia" || !inv.CanEdit || !inv.Kids ||
		inv.ByName != "Ana" || inv.AllLibraries || len(inv.Libraries) != 1 || inv.Libraries[0] != "0000000c" {
		t.Errorf("InviteByToken(hb) = %+v", inv)
	}
	if inv, _ := s.InviteByToken("ho", 150); inv != nil {
		t.Error("a lapsed invitation was found")
	}
	if list, _ := s.ListInvites(150); len(list) != 1 || list[0].ID != bia.ID {
		t.Errorf("ListInvites = %+v, want Bia's only", list)
	}
	if ok, _ := s.DeleteInvite(old.ID); ok {
		t.Error("the lapsed invitation was not deleted by the listing")
	}

	u := &domain.User{Username: "bia", Name: "Bia", CanEdit: true, Libraries: []string{"0000000c"}, Kids: true, Created: 160}
	if ok, err := s.AcceptInvite("hb", 160, u, testHash()); !ok || err != nil || u.ID == 0 {
		t.Fatalf("AcceptInvite = %v, %v (id %d)", ok, err, u.ID)
	}
	if got, _ := s.UserByID(u.ID); got == nil || got.Username != "bia" || got.Name != "Bia" || !got.CanEdit || !got.Kids || len(got.Libraries) != 1 {
		t.Errorf("the account made: %+v", got)
	}
	if ok, _ := s.AcceptInvite("hb", 160, &domain.User{Username: "eve", Name: "Eve", Created: 160}, testHash()); ok {
		t.Error("an invitation was used twice")
	}
	if got, _, _ := s.UserByUsername("eve"); got != nil {
		t.Error("a spent invitation made an account")
	}

	// a name taken keeps the invitation
	cid := &domain.Invite{By: ana.ID, AllLibraries: true, Created: 100, Expires: 200}
	_ = s.CreateInvite("hc", cid)
	if ok, err := s.AcceptInvite("hc", 160, &domain.User{Username: "ana", Name: "Ana 2", Created: 160}, testHash()); ok || err == nil {
		t.Errorf("an invitation made a second Ana: %v %v", ok, err)
	}
	if inv, _ := s.InviteByToken("hc", 160); inv == nil {
		t.Error("a failed sign-up spent the invitation")
	}

	// the administrator's account gone, their invitations go too
	_ = s.DeleteUser(ana.ID)
	if inv, _ := s.InviteByToken("hc", 160); inv != nil {
		t.Error("an invitation outlived the administrator who made it")
	}
}
