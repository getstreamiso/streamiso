package app

import (
	"path/filepath"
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
	u, _, err := a.Setup("ana", "Ana", "secret", "", Client{})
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
	if _, _, err := a.Setup("ana", "Ana", "secret", "", Client{}); err != nil {
		t.Fatal(err)
	}
	codes := map[string]bool{}
	for range maxQuickConnect {
		q, err := a.StartQuickConnect(Client{})
		if err != nil {
			t.Fatal(err)
		}
		if codes[q.Code] {
			t.Fatalf("the code %s was given twice", q.Code)
		}
		codes[q.Code] = true
	}
	if _, err := a.StartQuickConnect(Client{}); err == nil {
		t.Errorf("more than %d requests waiting at once", maxQuickConnect)
	}
}
