package app

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

type countingPlayer struct {
	ports.Player
	reads, pauses, plays int
	state                string
}

func (p *countingPlayer) Status() (map[string]any, error) {
	p.reads++
	return map[string]any{"state": p.state}, nil
}
func (p *countingPlayer) Playback(bool) (map[string]any, error) {
	return map[string]any{"state": p.state}, nil
}
func (p *countingPlayer) Pause() error { p.pauses++; return nil }
func (p *countingPlayer) Play() error  { p.plays++; return nil }

type openState struct{ ports.PlayerState }

func (openState) Read() string    { return "/m/x.iso" }
func (openState) Has(string) bool { return false }

type noScan struct{}

func (noScan) Scan() *domain.Catalog { return domain.NewCatalog() }

func TestStatusIsShared(t *testing.T) {
	player := &countingPlayer{state: "playing"}
	p := NewPlayback(player, openState{}, nil, nil, nil, NewCatalog(noScan{}), nil)
	p.ShareStatus(time.Hour)
	for range 5 { // five viewers
		st, err := p.Status()
		if err != nil || st["state"] != "playing" {
			t.Fatal(st, err)
		}
		st["state"] = "changed by the caller"
	}
	if player.reads != 1 {
		t.Errorf("the player was asked %d times", player.reads)
	}
	if err := p.Command(map[string]any{"action": "pause"}); err != nil || player.pauses != 1 {
		t.Errorf("pause: %d, %v", player.pauses, err)
	}
	player.state = "paused"
	if st, _ := p.Status(); st["state"] != "paused" { // the state from before the command is not given
		t.Errorf("after pausing: %v", st)
	}
	if _ = p.Command(map[string]any{"action": "pause"}); player.pauses != 1 {
		t.Error("pausing what is paused played it")
	}
	if _ = p.Command(map[string]any{"action": "play"}); player.plays != 1 {
		t.Error("play did not play")
	}
}

// A player that hangs: who asks meanwhile gets its answer, and does not wait in line for one more each.
type hungPlayer struct {
	ports.Player
	reads atomic.Int32
}

func (p *hungPlayer) Status() (map[string]any, error) {
	p.reads.Add(1)
	time.Sleep(200 * time.Millisecond)
	return nil, errors.New("no answer")
}

func TestStatusOfAPlayerThatHangs(t *testing.T) {
	player := &hungPlayer{}
	p := NewPlayback(player, openState{}, nil, nil, nil, NewCatalog(noScan{}), nil)
	p.ShareStatus(time.Millisecond)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := p.Status(); err == nil {
				t.Error("no error")
			}
		})
	}
	wg.Wait()
	if n := player.reads.Load(); n > 3 {
		t.Errorf("asked %d times", n)
	}
}
