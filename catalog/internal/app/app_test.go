package app

import (
	"sync/atomic"
	"testing"
	"time"

	"streamiso/internal/domain"
)

// slowScanner counts its scans, and each one waits for release (or not at all when release is nil).
type slowScanner struct {
	scans   atomic.Int32
	release chan struct{}
}

func (s *slowScanner) Scan() *domain.Catalog {
	n := s.scans.Add(1)
	if s.release != nil && n > 1 {
		<-s.release
	}
	c := domain.NewCatalog()
	c.Put(&domain.Disc{ID: string(rune('a' + n - 1))})
	return c
}

func TestCatalogRescansInTheBackground(t *testing.T) {
	scanner := &slowScanner{release: make(chan struct{})}
	c := NewCatalog(scanner)

	// The first scan is waited for: there is nothing to answer with before it.
	if first := c.Get(false); first.Get("a") == nil {
		t.Fatal("the first Get must answer with the first scan")
	}

	// An old scan: Get answers at once with it, while a rescan starts (and blocks in the scanner).
	c.mu.Lock()
	c.scannedAt = time.Now().Add(-2 * RescanTTL)
	c.mu.Unlock()
	done := make(chan *domain.Catalog)
	go func() { done <- c.Get(false) }()
	select {
	case got := <-done:
		if got.Get("a") == nil {
			t.Fatal("while rescanning, Get must answer with the last scan")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Get waited for the rescan")
	}

	// More calls meanwhile start no other scan.
	for i := 0; i < 5; i++ {
		c.Get(false)
	}
	close(scanner.release)
	deadline := time.Now().Add(2 * time.Second)
	for c.Get(false).Get("b") == nil {
		if time.Now().After(deadline) {
			t.Fatal("the background rescan never replaced the catalog")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := scanner.scans.Load(); n != 2 {
		t.Fatalf("%d scans, want 2", n)
	}

	// A forced scan is waited for.
	if got := c.Get(true); got.Get("c") == nil {
		t.Fatal("a forced Get must answer with a new scan")
	}
}
