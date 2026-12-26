// Package fswatch tells when the libraries' folders change: a file written or moved in, or one moved out or
// deleted, anywhere below them. On Linux it uses inotify; elsewhere New answers ErrUnsupported and the scheduled
// scan alone finds what changed.
//
// inotify only sees the changes made through this machine's kernel: a file copied into a network share (SMB, NFS)
// from another computer, or into a Docker Desktop folder from Windows or macOS, sends no event.
package fswatch

import (
	"errors"
	"sync"
	"time"
)

// ErrUnsupported is New's error where there is no inotify.
var ErrUnsupported = errors.New("watching folders is not supported here")

// Quiet is how long the folders stay still after a change before Changed is called: a copy of several files
// is one change, and a file is only seen once it is closed.
const Quiet = 5 * time.Second

// debounce calls fn once, quiet after the last of the calls to the function it returns.
type debounce struct {
	mu    sync.Mutex
	quiet time.Duration
	fn    func()
	timer *time.Timer
}

func (d *debounce) poke() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.timer != nil {
		d.timer.Stop()
	}
	d.timer = time.AfterFunc(d.quiet, d.fn)
}

func (d *debounce) stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.timer != nil {
		d.timer.Stop()
	}
}

// ignored is a name the libraries never hold: hidden files, such as the partial files of a copy or rsync.
func ignored(name string) bool { return name == "" || name[0] == '.' }
