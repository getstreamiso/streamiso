package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"streamiso/internal/adapters/sqlitestore"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

type oneBluray struct{}

func (oneBluray) Scan() *domain.Catalog {
	c := domain.NewCatalog()
	c.Put(&domain.Disc{ID: "b1", FP: "fpb", Kind: "dvd", Format: "bluray", Title: "Film", Path: "/media/f.iso"})
	return c
}

// A player that answers from its try number from on.
type lateLayout struct{ tries, from int }

func (l *lateLayout) Layout(string) (*domain.DVDLayout, error) {
	if l.tries++; l.tries < l.from {
		return nil, &ports.Unavailable{Msg: "connection refused"}
	}
	return &domain.DVDLayout{Bluray: true, Titles: []domain.DVDTitle{{N: 1, Set: 1, Duration: 6000, Chapters: []float64{0, 3000, 5700}}},
		Sets: map[int]domain.DVDSet{}}, nil
}

type noSound struct{}

func (noSound) Sound(string, [][2]int64, float64, int) ([]int16, error) { return nil, nil }

// The search of a Blu-ray waits for a player still starting, and leaves the disc for the next run when it stays away.
func TestSegmentsWaitForThePlayer(t *testing.T) {
	defer func(w, n time.Duration) { playerWait, playerTry = w, n }(playerWait, playerTry)
	playerWait, playerTry = 5*time.Millisecond, time.Millisecond
	for _, c := range []struct {
		from    int
		version int
	}{{3, segmentsVersion}, {100, 0}} {
		db, err := sqlitestore.Open(filepath.Join(t.TempDir(), "s.db"))
		if err != nil {
			t.Fatal(err)
		}
		catalog := NewCatalog(oneBluray{})
		catalog.Get(false)
		s := NewSegments(catalog, &lateLayout{from: c.from}, noSound{}, noMeta{}, db)
		if _, err := s.Task(context.Background(), func(float64) {}); err != nil {
			t.Fatal(err)
		}
		if v, _ := db.SegmentsVersion("b1"); v != c.version {
			t.Errorf("a player there from try %d: version %d, want %d", c.from, v, c.version)
		}
		if g, ok := s.For("b1", 1); ok != (c.version > 0) || (ok && g.Credits != 5700) {
			t.Errorf("a player there from try %d: %+v, %v", c.from, g, ok)
		}
		db.Close()
	}
}
