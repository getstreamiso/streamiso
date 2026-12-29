// Package app holds the catalog's use cases: the catalog of discs (Catalog), the user's library and its
// edits (Library), the lookups on TMDB and MusicBrainz (Metadata) and playback (Playback). They work through
// the interfaces in ports only, so they know nothing about files, HTTP or VLC.
package app

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// Failure is a use case that could not be done, with what the API answers: the HTTP status, a code the pages
// translate (docs/API.md), the values the translation needs, and the message in English.
type Failure struct {
	Status int
	Code   string
	Msg    string
	Params map[string]any
}

func (f *Failure) Error() string { return f.Msg }

func fail(status int, code, msg string) error { return &Failure{Status: status, Code: code, Msg: msg} }

func failParams(status int, code, msg string, params map[string]any) error {
	return &Failure{Status: status, Code: code, Msg: msg, Params: params}
}

// failDetail is a failure whose message ends with the cause (an outside service's error), also given as
// the "detail" value.
func failDetail(status int, code, msg, detail string) error {
	return &Failure{Status: status, Code: code, Msg: msg + detail, Params: map[string]any{"detail": detail}}
}

// valueFailure answers a bad value with 400, keeping its code ("invalid_value" when it has none).
func valueFailure(ve *domain.ValueError) error {
	code := ve.Code
	if code == "" {
		code = "invalid_value"
	}
	return &Failure{Status: 400, Code: code, Msg: ve.Msg, Params: ve.Params}
}

// ErrText describes an error for the user, naming the status of an outside service's error answer.
func ErrText(err error) string {
	var h *ports.HTTPError
	if errors.As(err, &h) {
		return fmt.Sprintf("HTTP Error %d: %s", h.Code, http.StatusText(h.Code))
	}
	return err.Error()
}

// now is the time stored in meta and resume entries, in seconds.
func now() int64 { return time.Now().Unix() }

// libRec is the user's edits of one disc (an empty map when there are none).
func libRec(lib map[string]any, fp string) map[string]any {
	if rec, ok := lib[fp].(map[string]any); ok {
		return rec
	}
	return map[string]any{}
}

// ---------------------------------------------------------------------------------- catalog

// RescanTTL is the time between automatic rescans.
const RescanTTL = 30 * time.Second

// WatchedRescanTTL is the time between them while the folders are watched (adapters/fswatch), which finds most
// changes at once: they are only for what it cannot see, such as another machine's changes on a network share.
const WatchedRescanTTL = 5 * time.Minute

// Catalog is the last scan of the media folders, done again when it is older than 30 seconds.
type Catalog struct {
	scanner ports.MediaScanner

	mu        sync.Mutex
	cat       *domain.Catalog
	scannedAt time.Time
	scanning  bool // a rescan runs in the background
	ttl       time.Duration

	scanMu sync.Mutex // one scan at a time

	// OnScan runs in the background after each scan (the lookups of what is new); changed says whether the scan
	// found a disc added, removed or changed since the one before (always, for the first).
	OnScan func(changed bool)
}

func NewCatalog(scanner ports.MediaScanner) *Catalog {
	return &Catalog{scanner: scanner, cat: domain.NewCatalog(), ttl: RescanTTL}
}

// Get is the catalog. The first call, or a forced one, scans the folders and waits for it. Later, once the last
// scan is older than RescanTTL, the folders are scanned again in the background and Get answers with the last
// scan meanwhile: a scan opens every new image, which on a large library or a network share takes a while, and
// the player's status, asked every second, must not wait for it.
func (c *Catalog) Get(force bool) *domain.Catalog {
	c.mu.Lock()
	if force || c.scannedAt.IsZero() {
		c.mu.Unlock()
		return c.scan(force)
	}
	cat := c.cat
	if time.Since(c.scannedAt) > c.ttl && !c.scanning {
		c.scanning = true
		go c.scan(false)
	}
	c.mu.Unlock()
	return cat
}

// SetRescan changes the time between automatic rescans.
func (c *Catalog) SetRescan(ttl time.Duration) {
	c.mu.Lock()
	c.ttl = ttl
	c.mu.Unlock()
}

// Rescan scans the folders now, unless the last scan ended less than that long ago.
func (c *Catalog) Rescan(atMost time.Duration) *domain.Catalog {
	c.mu.Lock()
	recent, cat := !c.scannedAt.IsZero() && time.Since(c.scannedAt) < atMost, c.cat
	c.mu.Unlock()
	if recent {
		return cat
	}
	return c.Get(true)
}

// scan reads the folders, unless a scan that ended while this one waited for its turn is recent enough.
func (c *Catalog) scan(force bool) *domain.Catalog {
	c.scanMu.Lock()
	defer c.scanMu.Unlock()
	defer func() {
		c.mu.Lock()
		c.scanning = false
		c.mu.Unlock()
	}()
	c.mu.Lock()
	if !force && !c.scannedAt.IsZero() && time.Since(c.scannedAt) <= c.ttl {
		cat := c.cat
		c.mu.Unlock()
		return cat
	}
	c.mu.Unlock()

	cat := c.scanner.Scan()
	c.mu.Lock()
	changed := c.scannedAt.IsZero() || !sameDiscs(c.cat, cat)
	c.cat, c.scannedAt = cat, time.Now()
	c.mu.Unlock()
	if c.OnScan != nil {
		go c.OnScan(changed)
	}
	return cat
}

// sameDiscs says whether two scans found the same discs, in the same libraries.
func sameDiscs(a, b *domain.Catalog) bool {
	if a.Len() != b.Len() {
		return false
	}
	for _, d := range b.Values() {
		o := a.Get(d.ID)
		if o == nil || o.FP != d.FP || o.Path != d.Path || !slices.Equal(o.Libraries, d.Libraries) {
			return false
		}
	}
	return true
}

// Disc finds a disc by id (nil if there is none).
func (c *Catalog) Disc(id string) *domain.Disc { return c.Get(false).Get(id) }

// Current is the catalog as last scanned, without scanning.
func (c *Catalog) Current() []*domain.Disc {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cat.Values()
}
