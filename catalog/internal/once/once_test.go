package once

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadsAKeyOnce(t *testing.T) {
	var c Cache[int]
	var reads atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := c.Get("a", func() (int, error) { reads.Add(1); time.Sleep(10 * time.Millisecond); return 7, nil })
			if v != 7 || err != nil {
				t.Errorf("got %d, %v", v, err)
			}
		}()
	}
	wg.Wait()
	if reads.Load() != 1 {
		t.Errorf("read %d times", reads.Load())
	}
}

func TestASlowKeyDoesNotHoldTheOthers(t *testing.T) {
	var c Cache[int]
	started, release := make(chan bool), make(chan bool)
	go func() { _, _ = c.Get("slow", func() (int, error) { close(started); <-release; return 1, nil }) }()
	<-started
	defer close(release)
	got := make(chan int, 1)
	go func() { v, _ := c.Get("other", func() (int, error) { return 2, nil }); got <- v }()
	select {
	case v := <-got:
		if v != 2 {
			t.Errorf("got %d", v)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the other key waited for the slow one")
	}
}

func TestAnErrorIsReadAgain(t *testing.T) {
	var c Cache[int]
	if _, err := c.Get("a", func() (int, error) { return 0, errors.New("away") }); err == nil {
		t.Fatal("no error")
	}
	if v, err := c.Get("a", func() (int, error) { return 3, nil }); v != 3 || err != nil {
		t.Errorf("got %d, %v", v, err)
	}
}
