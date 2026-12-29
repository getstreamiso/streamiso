//go:build linux

package fswatch

import (
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// What a folder's watch reports: a file closed after writing, moved in or out, deleted, and the folders made
// (to watch them too) and the folder itself going away.
const mask = unix.IN_CLOSE_WRITE | unix.IN_MOVED_TO | unix.IN_MOVED_FROM | unix.IN_DELETE | unix.IN_CREATE |
	unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_ONLYDIR

// Watcher watches every folder below the ones Set gives.
type Watcher struct {
	f  *os.File
	fd int
	d  *debounce

	mu     sync.Mutex
	dirs   map[int]string // the folder of each watch
	warned bool           // the limit of watches was reported
}

// New watches nothing yet; changed is called, quiet after the last change, once the folders changed.
func New(changed func(), quiet time.Duration) (*Watcher, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, err
	}
	// a non-blocking descriptor in an os.File waits in Go's poller, and Close ends the Read that waits
	w := &Watcher{f: os.NewFile(uintptr(fd), "inotify"), fd: fd, d: &debounce{quiet: quiet, fn: changed}, dirs: map[int]string{}}
	go w.read()
	return w, nil
}

// Set watches the folders roots and every folder below them, and no other.
func (w *Watcher) Set(roots []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for wd, dir := range w.dirs {
		if !below(dir, roots) {
			_, _ = unix.InotifyRmWatch(w.fd, uint32(wd))
			delete(w.dirs, wd)
		}
	}
	for _, r := range roots {
		w.addTree(filepath.Clean(r))
	}
}

// Partial says some folders are not watched: the system's limit was reached.
func (w *Watcher) Partial() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.warned
}

// Close stops watching.
func (w *Watcher) Close() {
	w.d.stop()
	_ = w.f.Close()
}

// below says whether dir is one of roots or inside one.
func below(dir string, roots []string) bool {
	for _, r := range roots {
		r = filepath.Clean(r)
		if dir == r || strings.HasPrefix(dir, r+"/") {
			return true
		}
	}
	return false
}

// addTree watches dir and the folders below it, but hidden ones. Called with mu held.
func (w *Watcher) addTree(dir string) {
	_ = filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || !e.IsDir() {
			return nil
		}
		if p != dir && ignored(e.Name()) {
			return filepath.SkipDir
		}
		wd, err := unix.InotifyAddWatch(w.fd, p, mask)
		if err != nil {
			if err == unix.ENOSPC && !w.warned {
				w.warned = true
				log.Printf("WARNING: Too many folders to watch for new files (raise fs.inotify.max_user_watches): " +
					"the scheduled scan still finds them")
			}
			return nil
		}
		w.dirs[wd] = p
		return nil
	})
}

// forget stops watching dir and the folders below it (moved out). Called with mu held.
func (w *Watcher) forget(dir string) {
	for wd, d := range w.dirs {
		if below(d, []string{dir}) {
			_, _ = unix.InotifyRmWatch(w.fd, uint32(wd))
			delete(w.dirs, wd)
		}
	}
}

func (w *Watcher) read() {
	buf := make([]byte, 64*1024)
	for {
		n, err := w.f.Read(buf)
		if err != nil {
			return // closed
		}
		for off := 0; off+unix.SizeofInotifyEvent <= n; {
			ev := (*unix.InotifyEvent)(unsafe.Pointer(&buf[off]))
			start := off + unix.SizeofInotifyEvent
			name := strings.TrimRight(string(buf[start:start+int(ev.Len)]), "\x00")
			off = start + int(ev.Len)
			w.event(int(ev.Wd), ev.Mask, name)
		}
	}
}

func (w *Watcher) event(wd int, m uint32, name string) {
	if m&unix.IN_Q_OVERFLOW != 0 { // events were lost: something changed
		w.d.poke()
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	dir, ok := w.dirs[wd]
	if m&unix.IN_IGNORED != 0 {
		delete(w.dirs, wd)
		return
	}
	if !ok || (name != "" && ignored(name)) {
		return
	}
	path := filepath.Join(dir, name)
	isDir := m&unix.IN_ISDIR != 0
	switch {
	case isDir && m&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0:
		w.addTree(path) // a folder made or moved in: watched too, and what it holds already is new
	case isDir && m&unix.IN_MOVED_FROM != 0:
		w.forget(path)
	case m&unix.IN_CREATE != 0:
		return // a file begun: it counts once closed
	}
	w.d.poke()
}
