//go:build !linux

package fswatch

import "time"

// Watcher does nothing where there is no inotify.
type Watcher struct{}

// New answers ErrUnsupported: the scheduled scan alone finds what changed.
func New(changed func(), quiet time.Duration) (*Watcher, error) { return nil, ErrUnsupported }

func (w *Watcher) Set(roots []string) {}

func (w *Watcher) Close() {}

func (w *Watcher) Partial() bool { return true }
