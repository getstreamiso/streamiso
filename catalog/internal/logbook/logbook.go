// Package logbook keeps the catalog's last log lines in memory, with how serious each is, for the settings
// screen's dashboard (its recent problems). Everything written still goes on to the log's own output.
package logbook

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"time"
)

// The levels of a line.
const (
	Info    = "info"
	Warning = "warning"
	Error   = "error"
)

// Line is one line of the log.
type Line struct {
	At    int64  `json:"at"` // Unix seconds
	Level string `json:"level"`
	Text  string `json:"text"` // without the date the log puts first
}

// Book keeps the last lines written to it (a ring) and passes everything on to out.
type Book struct {
	out io.Writer
	now func() time.Time

	mu      sync.Mutex
	lines   []Line
	next    int
	full    bool
	partial []byte // a line not ended yet
}

func New(size int, out io.Writer) *Book {
	return &Book{out: out, now: time.Now, lines: make([]Line, size)}
}

func (b *Book) Write(p []byte) (int, error) {
	n, err := b.out.Write(p)
	b.mu.Lock()
	defer b.mu.Unlock()
	data := append(b.partial, p...)
	for {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		b.add(string(data[:i]))
		data = data[i+1:]
	}
	b.partial = append([]byte(nil), data...)
	return n, err
}

// add keeps a line. b.mu is held.
func (b *Book) add(text string) {
	text = strings.TrimRight(text, "\r")
	// the standard log's "2006/01/02 15:04:05 " prefix: the line keeps its own time instead
	if len(text) > 20 && text[4] == '/' && text[7] == '/' && text[10] == ' ' && text[13] == ':' && text[19] == ' ' {
		text = text[20:]
	}
	if text == "" {
		return
	}
	b.lines[b.next] = Line{At: b.now().Unix(), Level: level(text), Text: text}
	b.next = (b.next + 1) % len(b.lines)
	if b.next == 0 {
		b.full = true
	}
}

// level is how serious a line is: the catalog starts its warnings with "WARNING:"; a panic or an error the
// server could not get past is an error.
func level(text string) string {
	switch {
	case strings.HasPrefix(text, "WARNING"):
		return Warning
	case strings.HasPrefix(text, "ERROR"), strings.Contains(text, "panic"), strings.HasPrefix(text, "http: "):
		return Error
	}
	return Info
}

// Lines are the lines kept, newest first: all of them, or with min Warning only the warnings and the errors.
func (b *Book) Lines(min string) []Line {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := b.next
	if b.full {
		n = len(b.lines)
	}
	out := []Line{}
	for i := 0; i < n; i++ {
		l := b.lines[(b.next-1-i+len(b.lines))%len(b.lines)]
		if min == Warning && l.Level == Info {
			continue
		}
		out = append(out, l)
	}
	return out
}
