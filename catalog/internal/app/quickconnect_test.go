package app

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"streamiso/internal/adapters/sqlitestore"
)

func TestQuickConnectExpires(t *testing.T) {
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a := NewAccounts(db)
	u, _, err := a.Setup("ana", "Ana", "secret-longer", "", Client{})
	if err != nil {
		t.Fatal(err)
	}
	q, err := a.StartQuickConnect(Client{Name: "TV"})
	if err != nil {
		t.Fatal(err)
	}
	a.qcMu.Lock()
	a.quickConnect[q.Secret].expires = time.Now().Add(-time.Second)
	a.qcMu.Unlock()
	if _, err := a.AuthorizeQuickConnect(u, q.Code); err == nil {
		t.Error("an expired code was let in")
	}
	if _, err := a.PollQuickConnect(q.Secret); err == nil {
		t.Error("an expired request still answers")
	}
	if len(a.quickConnect) != 0 {
		t.Errorf("%d requests kept after they expired", len(a.quickConnect))
	}
}

func TestQuickConnectLimit(t *testing.T) {
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a := NewAccounts(db)
	if _, _, err := a.Setup("ana", "Ana", "secret-longer", "", Client{}); err != nil {
		t.Fatal(err)
	}
	codes := map[string]bool{}
	for range maxQuickConnect {
		q, err := a.StartQuickConnect(Client{Addr: strconv.Itoa(len(codes) / maxQuickConnectAddr)})
		if err != nil {
			t.Fatal(err)
		}
		if codes[q.Code] {
			t.Fatalf("the code %s was given twice", q.Code)
		}
		codes[q.Code] = true
	}
	if _, err := a.StartQuickConnect(Client{Addr: strconv.Itoa(len(codes) / maxQuickConnectAddr)}); err == nil {
		t.Errorf("more than %d requests waiting at once", maxQuickConnect)
	}
}

func TestQuickConnectShowsTheDevice(t *testing.T) {
	db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a := NewAccounts(db)
	u, _, err := a.Setup("ana", "Ana", "secret-longer", "", Client{})
	if err != nil {
		t.Fatal(err)
	}
	var q *QuickConnectRequest
	for range maxQuickConnectAddr {
		if q, err = a.StartQuickConnect(Client{Name: "TV", Addr: "10.0.0.9"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.StartQuickConnect(Client{Addr: "10.0.0.9"}); err == nil {
		t.Error("one address has every request")
	}
	if _, err := a.StartQuickConnect(Client{Addr: "10.0.0.8"}); err != nil {
		t.Errorf("another address is kept out: %v", err)
	}
	c, err := a.QuickConnectDevice(u, q.Code)
	if err != nil || c.Name != "TV" || c.Addr != "10.0.0.9" {
		t.Errorf("the device: %+v, %v", c, err)
	}
	if ans, err := a.PollQuickConnect(q.Secret); err != nil || ans.User != nil {
		t.Errorf("looking at the device let it in: %v", err)
	}
	for range maxFailures {
		if _, err := a.QuickConnectDevice(u, "none"); err == nil {
			t.Fatal("a wrong code gives a device")
		}
	}
	if _, err := a.QuickConnectDevice(u, q.Code); err == nil {
		t.Error("the codes can be tried one by one")
	}
}
