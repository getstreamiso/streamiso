package app

// The queue of a session: a playlist playing, one item after the other (see Playlists.Queue). The status polls
// follow the item playing to its end (watchQueue), and the next one then plays: in the same disc, the player
// jumps to it; another disc opens in its place and starts by itself, as the next disc of a season does.

import (
	"log"
	"time"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// QueueItem is an item of the playlist playing, with its place in the playlist (Pos, from 0).
type QueueItem struct {
	domain.PlaylistItem
	Pos int
}

// Queue is what a session plays of a playlist.
type Queue struct {
	Playlist int64
	Name     string
	Items    []QueueItem
	Mix      map[string]any // a mix or radio (see Library.Mix): {by, value, radio}; nil for a playlist

	at   int  // the item playing
	seen bool // the item was seen playing (its end is when it no longer is)
	busy bool // moving to another item
}

var errNoQueue = fail(409, "no_playlist", "No playlist is playing")

// queueView is the playlist playing, for the status: its id, name, the item playing (index in the queue, and
// pos in the playlist) and how many it plays. Nil when none.
func (p *Playback) queueView() map[string]any {
	p.qMu.Lock()
	defer p.qMu.Unlock()
	q := p.queue
	if q == nil {
		return nil
	}
	out := map[string]any{"id": q.Playlist, "name": q.Name, "index": q.at, "pos": q.Items[q.at].Pos, "count": len(q.Items)}
	if q.Mix != nil {
		out["mix"] = q.Mix
	}
	return out
}

func (p *Playback) clearQueue() {
	p.qMu.Lock()
	p.queue = nil
	p.qMu.Unlock()
}

// PlayQueue plays a playlist from its first item that can be played, for a user. Like Play, the disc opens
// paused, for the page to start it.
func (p *Playback) PlayQueue(q *Queue, uid int64) (map[string]any, error) {
	p.clearQueue()
	var last error = errNoQueue
	for i, it := range q.Items {
		d := p.catalog.Disc(it.Disc)
		if d == nil {
			continue
		}
		out, err := p.openItem(d, it, uid)
		if err != nil {
			last = err
			continue
		}
		p.qMu.Lock()
		q.at, q.seen, q.busy = i, false, false
		p.queue = q
		p.qMu.Unlock()
		out["playlist"] = p.queueView()
		return out, nil
	}
	return nil, last
}

// openItem opens an item's disc where the item starts.
func (p *Playback) openItem(d *domain.Disc, it QueueItem, uid int64) (map[string]any, error) {
	switch {
	case it.Track > 0:
		if int(it.Track) > len(d.Tracks) {
			return nil, errNoSuchTitle
		}
		return p.open(d, &resumeAt{Time: int64(d.Tracks[it.Track-1].Start), Asked: true}, uid)
	case it.Title > 0:
		return p.play(d, false, &StartAt{Title: it.Title, Chapter: it.Chapter}, uid)
	}
	var start *StartAt // a whole DVD: from its first episode or its film, past the menu
	if isDVD(d) {
		if n := p.library.FirstPart(d); n > 0 {
			start = &StartAt{Title: n}
		}
	}
	return p.play(d, false, start, uid)
}

// jump goes to an item in the disc already open.
func (p *Playback) jump(d *domain.Disc, it QueueItem) error {
	switch {
	case d.Kind == "cd":
		at := int64(0)
		if it.Track > 0 && int(it.Track) <= len(d.Tracks) {
			at = int64(d.Tracks[it.Track-1].Start)
		}
		return p.player.SeekTo(at)
	case !isDVD(d):
		return p.player.SeekTo(0)
	}
	start := &StartAt{Title: it.Title, Chapter: it.Chapter}
	if it.Whole() {
		if start.Title = p.library.FirstPart(d); start.Title == 0 {
			start.Title = 1
		}
	}
	chapter, _, err := p.startAt(d, start)
	if err != nil {
		return err
	}
	if err := p.player.SetTitle(start.Title); err != nil {
		return err
	}
	if chapter == 0 {
		return nil
	}
	for i := 0; i < 20; i++ { // until the player is in that title: a jump made before it is lost
		if n, err := p.player.Title(); err == nil && n == start.Title {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond)
	return p.player.SetChapter(chapter)
}

// moveTo plays the queue's item to (or the next one that can be played), when the item playing is still from:
// the status polls and the end of a disc may both see an item end. Past the last item, the playlist is over and
// the disc stays as it is.
func (p *Playback) moveTo(from, to int) bool {
	p.qMu.Lock()
	q := p.queue
	if q == nil || q.busy || q.at != from {
		p.qMu.Unlock()
		return false
	}
	q.busy = true
	p.qMu.Unlock()
	go func() {
		cur := p.Playing()
		uid := p.owner.Load()
		for ; to >= 0 && to < len(q.Items); to++ {
			it := q.Items[to]
			d := p.catalog.Disc(it.Disc)
			if d == nil {
				continue
			}
			var err error
			// A Blu-ray opens again at each of its titles: it stops at the end of one (see blurayAt).
			if cur != nil && cur.ID == d.ID && !(d.Format == "bluray" && it.Title > 0) {
				err = p.jump(d, it)
			} else if _, err = p.openItem(d, it, uid); err == nil {
				p.autoStart.Store(true)
			}
			if err != nil {
				log.Printf("WARNING: Playing item %d of the playlist '%s' failed: %v", it.Pos+1, q.Name, err)
				continue
			}
			p.qMu.Lock()
			if p.queue == q {
				q.at, q.seen, q.busy = to, false, false
			}
			p.qMu.Unlock()
			return
		}
		p.qMu.Lock()
		if p.queue == q {
			p.queue = nil
		}
		p.qMu.Unlock()
	}()
	return true
}

// skip plays the item after (by +1) or before (-1) the one playing.
func (p *Playback) skip(by int) error {
	p.qMu.Lock()
	q, at := p.queue, 0
	if q != nil {
		at = q.at
	}
	p.qMu.Unlock()
	if q == nil {
		return errNoQueue
	}
	if at+by < 0 || at+by >= len(q.Items) {
		return fail(409, "playlist_edge", "There is no item there in the playlist")
	}
	if !p.moveTo(at, at+by) {
		return fail(409, "playlist_busy", "The playlist is moving to another item")
	}
	return nil
}

// watchQueue follows the item playing, from a status poll: once it was seen playing and no longer is (another
// title, another track, the disc stopped), the next item plays. A whole DVD ends as watchEnd sees it (finished).
func (p *Playback) watchQueue(d *domain.Disc, st map[string]any) {
	if wait, _, ok := p.pendingFor(d); ok && wait {
		return
	}
	p.qMu.Lock()
	q := p.queue
	if q == nil || q.busy || q.Items[q.at].Disc != d.ID {
		p.qMu.Unlock()
		return
	}
	it, at := q.Items[q.at], q.at
	running := st["state"] == "playing" || st["state"] == "paused"
	var on bool
	switch {
	case d.Kind == "cd" && it.Track > 0:
		on = running && compat.Int(st["track"]) == it.Track-1
	case !isDVD(d) && it.Title == 0: // a whole CD or Blu-ray: to its end
		on = running
	case it.Whole():
		p.qMu.Unlock()
		return // see endOfDisc
	default:
		on = running && compat.Int(compat.GetOr(st, "title", int64(0))) == it.Title
	}
	if on {
		q.seen = true
	}
	ended := q.seen && !on
	p.qMu.Unlock()
	if ended {
		p.moveTo(at, at+1)
	}
}

// endOfDisc is a DVD played to its end while a playlist plays: the next item plays if this one was the disc.
// False when no playlist plays (the next disc of the season may then play).
func (p *Playback) endOfDisc(d *domain.Disc) bool {
	p.qMu.Lock()
	q := p.queue
	if q == nil {
		p.qMu.Unlock()
		return false
	}
	at, it := q.at, q.Items[q.at]
	p.qMu.Unlock()
	if it.Disc == d.ID && it.Whole() {
		p.moveTo(at, at+1)
	}
	return true
}
