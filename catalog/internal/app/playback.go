package app

// Playback: opening and closing discs, the player's state and commands, where a disc was left, and the
// plain video for TVs whose WebRTC cannot connect.

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// resumeAt is where a disc opens: where it was left, or (asked) a title and chapter of a DVD.
type resumeAt struct {
	Title, Time int64
	Chapter     int64 // from 1: the chapter asked for, which the player jumps to by its number (a DVD's time seeks miss)
	Asked       bool  // a title and chapter that were asked for, not where it was left
}

type Playback struct {
	activity *ActivityLog
	player   ports.Player
	state    ports.PlayerState
	resume   ports.UserDiscs
	covers   ports.Covers
	video    ports.PlainVideo
	catalog  *Catalog
	library  *Library

	// The screen the player draws on: a Blu-ray gets its own size, the other discs the usual one (the video
	// quality settings, read when a disc opens).
	screen  ports.Screen
	screens func() (disc, bluray [2]int)
	// where the DVD titles' openings and credits are (Segments.For), for Skip opening and Skip credits
	segments func(disc string, title int) (domain.Segment, bool)
	quality  atomic.Value // string: the quality of whoever opens the next disc (domain.Qualities)

	// audience tells whether the stream reaches anyone (see PlayerSessions.CloseUnwatched); nil: not known apart
	// from who asks for the state.
	audience func() (bool, error)

	// What a DVD's IFO files say (its tracks' languages).
	dvd ports.DVDMenus

	// pending is what the player still has to do for the disc that was just opened. VLC opens
	// paused, so the first seconds are not lost before the viewer's audio and video connect.
	// owner is the user who opened the disc: the position saved is theirs (0 after a restart, until someone
	// opens a disc again).
	owner atomic.Int64

	// startMu: one page at a time jumps to where the disc opens, and starts it. Two at once (two viewers) could start
	// it in the middle of the other's jump, and it played from its beginning.
	startMu sync.Mutex

	// The state, shared by who asks for it within shareFor (see ShareStatus).
	statusMu  sync.Mutex
	shareFor  time.Duration
	status    map[string]any
	statusAt  time.Time
	statusErr error         // what reading it gave, for who waited meanwhile
	statusGen uint64        // the changes when it was read
	changes   atomic.Uint64 // counts the commands and the discs opened: the state from before them is not given

	pendMu  sync.Mutex
	pending struct {
		set    bool
		State  string
		Wait   bool
		Resume *resumeAt
	}

	// The end of a DVD (see watchEnd): the titles that end the disc open, and the one that was near its end at
	// the last poll. autoNext says whether the next disc then plays by itself; autoStart, that the disc just
	// opened plays without waiting for a page to start it.
	endMu sync.Mutex
	end   struct {
		state string
		parts map[int64]bool
		near  int64
	}
	autoNext  func() bool
	autoStart atomic.Bool

	// The playlist playing (queue.go), or nil.
	qMu   sync.Mutex
	queue *Queue
}

// UseAutoNext says whether the next disc plays by itself when a DVD ends (the settings' autoplay_next).
func (p *Playback) UseAutoNext(on func() bool) { p.autoNext = on }

// UseActivity gives the playback the activity log (the discs played to their end).
func (p *Playback) UseActivity(l *ActivityLog) { p.activity = l }

// watchEnd follows a DVD to its end, from the status polls: once the title that ends the disc was near its end
// and then gives way (the disc goes back to its menu, or stops), the disc counts as watched by whoever opened it,
// and the next disc of the season opens in its place (see Library.NextDisc).
func (p *Playback) watchEnd(d *domain.Disc, st map[string]any) {
	if !isDVD(d) {
		return
	}
	if wait, _, ok := p.pendingFor(d); ok && wait {
		return
	}
	p.endMu.Lock()
	if p.end.state != d.State {
		p.end.state, p.end.parts, p.end.near = d.State, p.library.LastPart(d), 0
	}
	title := compat.Int(compat.GetOr(st, "title", int64(0)))
	at, _ := compat.ToFloat(st["time"])
	length, _ := compat.ToFloat(st["length"])
	running := st["state"] == "playing" || st["state"] == "paused"
	near := running && p.end.parts[title] && length >= 300 && at >= length-math.Max(30, length*0.02)
	was := p.end.near
	finished := was != 0 && !near && (!running || title != was)
	if near {
		p.end.near = title
	} else if finished || (running && title == was) {
		p.end.near = 0 // ended, or taken back from the end
	}
	p.endMu.Unlock()
	if finished {
		p.finished(d)
	}
}

// finished is a DVD played to its end: watched, and the next disc opened if the settings say so.
func (p *Playback) finished(d *domain.Disc) {
	uid := p.owner.Load()
	if uid == 0 {
		return
	}
	if err := p.resume.SetWatched(uid, d.FP, true); err != nil {
		log.Printf("WARNING: Marking '%s' watched failed: %v", d.Rel, err)
	}
	p.activity.RecordFor(uid, domain.ActivityFinished, d, "")
	p.resume.SetResume(uid, d.FP, nil)
	if p.endOfDisc(d) { // a playlist plays: its next item, not the season's next disc
		return
	}
	if p.autoNext == nil || !p.autoNext() {
		return
	}
	next := p.library.NextDisc(d)
	if next == nil {
		return
	}
	var start *StartAt // where it was left, else its first episode (or its film), past the menu
	if len(p.resume.Resume(uid, next.FP)) == 0 {
		if n := p.library.FirstPart(next); n > 0 {
			start = &StartAt{Title: n}
		}
	}
	if _, err := p.play(next, true, start, uid); err != nil {
		log.Printf("WARNING: Playing the next disc, '%s', failed: %v", next.Rel, err)
		return
	}
	p.autoStart.Store(true)
}

func NewPlayback(player ports.Player, state ports.PlayerState, resume ports.UserDiscs, covers ports.Covers,
	video ports.PlainVideo, catalog *Catalog, library *Library) *Playback {
	return &Playback{player: player, state: state, resume: resume, covers: covers, video: video, catalog: catalog, library: library}
}

// UseScreen lets Play set the screen size for each disc: screens gives the one for DVDs and CDs and the one for
// Blu-rays (such as 1920x1080).
func (p *Playback) UseScreen(screen ports.Screen, screens func() (disc, bluray [2]int)) {
	p.screen, p.screens = screen, screens
}

// UseAudience says whether the player's stream reaches anyone.
func (p *Playback) UseAudience(watched func() (bool, error)) { p.audience = watched }

// UseDVDMenus lets the player offer each menu a DVD has (see DVDMenus).
func (p *Playback) UseDVDMenus(dvd ports.DVDMenus) { p.dvd = dvd }

// noMenus is the player's option that opens a Blu-ray straight in a title, without its menus.
const noMenus = "menus=off"

// blurayAt is the player's options to open a Blu-ray at res, without its menus (besides its languages). It opens right there: a jump made
// while it is paused, before it plays, leaves it without sound. The last one makes each opening new to the player,
// which otherwise keeps a disc open at the same place as it is.
func blurayAt(res *resumeAt) []string {
	options := []string{noMenus, fmt.Sprintf("title=%d", max(res.Title, 1))}
	if res.Chapter > 1 {
		options = append(options, fmt.Sprintf("chapter=%d", res.Chapter))
	} else if res.Time > 0 {
		options = append(options, fmt.Sprintf("start=%d", res.Time))
	}
	return append(options, fmt.Sprintf("opening=%d", time.Now().UnixNano()))
}

// isDVD: d is a DVD, which VLC plays with its menus (not a Blu-ray).
func isDVD(d *domain.Disc) bool { return d != nil && d.Kind == "dvd" && d.Format != "bluray" }

// rememberLang keeps the language of the track just chosen on a DVD or a Blu-ray (an audio track, else a subtitle one) as the
// one its viewer wants for the disc: it opens with it next time. Nothing is kept in a menu, or for a track whose
// language the disc does not say.
func (p *Playback) rememberLang(d *domain.Disc, audio bool, id int64) {
	uid := p.owner.Load()
	if p.dvd == nil || d == nil || d.Kind != "dvd" || uid == 0 {
		return
	}
	layout, err := p.dvd.Layout(d.Path)
	if err != nil {
		return
	}
	t := p.titlePlaying(d, layout)
	if t == nil {
		return
	}
	lang, ok := layout.Sets[t.Set].TrackLang(audio, id)
	if !ok {
		return
	}
	langs := p.resume.Langs(uid, d.FP)
	if audio {
		langs.Audio = lang
	} else {
		langs.Subtitles = lang
	}
	if err := p.resume.SetLangs(uid, d.FP, langs); err != nil {
		log.Printf("WARNING: Could not keep the languages chosen for a disc: %v", err)
	}
}

// titlePlaying is the title the player is in, nil in a menu or when it cannot tell: a Blu-ray with its menus calls
// every title 1, so its length says which one it is.
func (p *Playback) titlePlaying(d *domain.Disc, layout *domain.DVDLayout) *domain.DVDTitle {
	if d.Format == "bluray" && !p.state.Has(noMenus) {
		length, err := p.player.Length()
		if f, ok := compat.ToFloat(length); err == nil && ok {
			return layout.TitleOfLength(f)
		}
		return nil
	}
	n, err := p.player.Title()
	if err != nil {
		return nil
	}
	return layout.Title(n)
}

// openMenu opens a DVD's main menu: the Title menu (the player's "menu-title", as the Menu button of VLC's own
// window), which opens the main menu on discs whose IFO lists no Title menu too. VLC's menu key would call the
// Root menu first and, on a disc whose film has none, take the menu's number as a chapter and jump inside the
// film. The disc's other menus are not offered (see domain.MenuTitle).
func (p *Playback) openMenu(id string) error {
	if id != "" && id != domain.MenuTitle {
		return &domain.ValueError{Code: "unknown_menu", Msg: "Unknown menu"}
	}
	return p.state.Signal("menu-title")
}

// fitScreen sets the largest picture for the disc about to open. A Blu-ray is 1920x1080, so a bigger size keeps
// detail; a DVD is at most 720x576 and is never scaled up. The player rebuilds its encoding for the new size,
// and the bit rate follows the picture's height (the Blu-ray bit rate above 720 lines).
func (p *Playback) fitScreen(d *domain.Disc) {
	if p.screen == nil {
		return
	}
	size, bd := p.screens()
	if d.Format == "bluray" {
		size = bd
	}
	if size[0] == 0 {
		return
	}
	// the quality of whoever opens it: a smaller picture, and a lower bit rate
	q, _ := p.quality.Load().(string)
	maxHeight, kbps := domain.QualityLimit(q)
	size[0], size[1] = domain.FitHeight(size[0], size[1], maxHeight)
	if err := p.screen.SetScreenSize(size[0], size[1]); err != nil {
		log.Printf("WARNING: Screen size %dx%d: %v", size[0], size[1], err)
	}
	if err := p.screen.SetBitrateCap(kbps); err != nil {
		log.Printf("WARNING: Bit rate at most %d kbit/s: %v", kbps, err)
	}
}

// UseQuality sets the quality the next disc opened plays at (domain.Qualities): the opener's.
func (p *Playback) UseQuality(q string) { p.quality.Store(q) }

func (p *Playback) pendingFor(d *domain.Disc) (wait bool, res *resumeAt, ok bool) {
	p.pendMu.Lock()
	defer p.pendMu.Unlock()
	if d == nil || !p.pending.set || p.pending.State != d.State {
		return false, nil, false
	}
	return p.pending.Wait, p.pending.Resume, true
}

// rememberPosition saves the playback position (from the status poll, about once per second).
func (p *Playback) rememberPosition(d *domain.Disc, pos, length, title any) {
	uid := p.owner.Load()
	if uid == 0 {
		return
	}
	if wait, res, ok := p.pendingFor(d); ok && (wait || res != nil) {
		return // still starting up: the position says nothing yet
	}
	if d.Format == "bluray" && !p.state.Has(noMenus) {
		// With its menus, the disc's own (BD-J) program picks what plays, and VLC reports every playlist as title 1, so a
		// saved time could not be found again: reopening would jump inside the studio logo or a trailer.
		return
	}
	at, ok := compat.ToFloat(pos)
	if !ok {
		return
	}
	isCD := d.Kind == "cd"
	minPos := 30.0
	if isCD {
		minPos = 10
	}
	if at < minPos {
		return
	}
	l, hasLen := compat.ToFloat(length)
	if !hasLen {
		l = 0
	}
	if !isCD && l < 300 {
		return // a menu or a short extra, nothing worth resuming
	}
	if l != 0 {
		margin := 5.0
		if !isCD {
			margin = math.Max(60, l*0.03)
		}
		if at >= l-margin {
			p.resume.SetResume(uid, d.FP, nil) // reached the end: next time starts over
			return
		}
	}
	if last := p.resume.Resume(uid, d.FP); len(last) > 0 {
		t, ok := compat.ToFloat(compat.GetOr(last, "time", int64(-99)))
		if ok && math.Abs(t-at) < 5 {
			return
		}
	}
	var lenOut any
	if l != 0 {
		lenOut = int64(l)
	}
	var titleOut int64
	if t, ok := compat.ToFloat(title); ok && t != 0 {
		titleOut = int64(t)
	}
	p.resume.SetResume(uid, d.FP, map[string]any{"time": int64(at), "length": lenOut, "title": titleOut, "updated": now()})
}

// IsOpen tells whether the player was told to open something.
func (p *Playback) IsOpen() bool { return p.state.Read() != "" }

// Playing is the disc that is open, or nil.
func (p *Playback) Playing() *domain.Disc {
	state := p.state.Read()
	if state == "" {
		return nil
	}
	for _, d := range p.catalog.Get(false).Values() {
		if d.State == state {
			return d
		}
	}
	return nil
}

func cdTracksView(d *domain.Disc) []any {
	out := make([]any, 0, len(d.Tracks))
	for _, t := range d.Tracks {
		var length any
		if t.Length != nil {
			length = compat.Round2(*t.Length)
		}
		out = append(out, map[string]any{"n": t.N, "title": t.Title, "artist": t.Artist, "start": t.Start, "length": length})
	}
	return out
}

// timeOr0 is (value or 0) for a position read from the player.
func timeOr0(v any) int64 {
	if n, ok := v.(int64); ok {
		return n
	}
	return 0
}

// cdStatus is the playback state of an audio CD: time and length relative to the current track.
func (p *Playback) cdStatus(d *domain.Disc) (map[string]any, error) {
	st, err := p.player.Playback(!d.Raw)
	if err != nil {
		return nil, err
	}
	spans := d.Tracks
	if l, ok := compat.ToFloat(st["length"]); !d.Raw && ok && l != 0 { // a single audio file: the last track ends with it
		spans = domain.TrackSpans(domain.SpansTracks(spans), &l)
	}
	pos := timeOr0(st["time"])
	idx := domain.Locate(spans, pos)
	cur := spans[idx]
	start := int64(cur.Start)
	var length any
	if cur.Length != nil {
		length = compat.Round(*cur.Length)
	}
	t := pos - start
	if t < 0 {
		t = 0
	}
	return map[string]any{"state": st["state"], "kind": "cd", "volume": st["volume"], "track": idx,
		"tracks": len(spans), "time": t, "length": length, "abs": pos}, nil
}

// intField reads a number from the payload, clamped to [lo, hi].
func intField(payload map[string]any, key string, lo, hi int64) (int64, error) {
	v := payload[key]
	if _, isBool := v.(bool); isBool {
		return 0, &domain.ValueError{Code: "not_a_number", Msg: fmt.Sprintf("'%s' must be a number", key), Params: map[string]any{"field": key}}
	}
	f, ok := compat.ToFloat(v)
	if !ok {
		return 0, &domain.ValueError{Code: "not_a_number", Msg: fmt.Sprintf("'%s' must be a number", key), Params: map[string]any{"field": key}}
	}
	f = math.Max(float64(lo), math.Min(float64(hi), math.Trunc(f)))
	return int64(f), nil
}

// cdCommand handles the commands that differ for audio CDs; false if the action is not one of them.
func (p *Playback) cdCommand(d *domain.Disc, action any, payload map[string]any) (bool, error) {
	spans := d.Tracks
	a, _ := action.(string)
	switch a {
	case "seek": // seconds from the start of the current track
		t, err := p.player.Time()
		if err != nil {
			return true, err
		}
		cur := spans[domain.Locate(spans, timeOr0(t))]
		v, err := intField(payload, "value", 0, 86400)
		if err != nil {
			return true, err
		}
		return true, p.player.SeekTo(int64(cur.Start) + v)
	case "track_next", "chapter_next":
		t, err := p.player.Time()
		if err != nil {
			return true, err
		}
		idx := domain.Locate(spans, timeOr0(t))
		if idx+1 >= len(spans) {
			return true, &domain.ValueError{Code: "last_track", Msg: "This is the last track"}
		}
		return true, p.player.SeekTo(int64(spans[idx+1].Start))
	case "track_prev", "chapter_prev":
		t, err := p.player.Time()
		if err != nil {
			return true, err
		}
		pos := timeOr0(t)
		idx := domain.Locate(spans, pos)
		// like a CD player: restart the track, or go to the previous one if it just began
		if pos-int64(spans[idx].Start) > 3 || idx == 0 {
			return true, p.player.SeekTo(int64(spans[idx].Start))
		}
		return true, p.player.SeekTo(int64(spans[idx-1].Start))
	case "track": // play track number (index) N
		idx, err := intField(payload, "value", 0, int64(len(spans)-1))
		if err != nil {
			return true, err
		}
		return true, p.player.SeekTo(int64(spans[idx].Start))
	}
	return false, nil
}

// applyResume jumps to the saved position (once). The disc is still paused meanwhile.
func (p *Playback) applyResume(d *domain.Disc) error {
	p.startMu.Lock()
	defer p.startMu.Unlock()
	return p.jumpToResume(d)
}

// jumpToResume is applyResume with startMu held.
func (p *Playback) jumpToResume(d *domain.Disc) error {
	_, res, ok := p.pendingFor(d)
	if !ok || res == nil {
		return nil
	}
	p.pendMu.Lock()
	p.pending.Resume = nil
	p.pendMu.Unlock()
	if d.Kind == "cd" {
		return p.player.SeekTo(res.Time)
	}
	if d.Format == "bluray" {
		return nil // it opened there (see blurayAt)
	}
	// wait until the player has opened the disc: paused (or playing) in whatever it starts with. Not its length,
	// which a DVD's opening part may give as 0 for good.
	for i := 0; i < 40; i++ {
		st, err := p.player.Playback(false)
		if err != nil {
			return err
		}
		if st["state"] == "paused" || st["state"] == "playing" {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if res.Title > 0 {
		if err := p.player.SetTitle(res.Title); err != nil {
			return err
		}
		for i := 0; i < 20; i++ { // until the player is in that title: a jump made before it is lost
			if n, err := p.player.Title(); err == nil && n == res.Title {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if res.Chapter > 0 {
		return p.player.SetChapter(res.Chapter)
	}
	if res.Time > 0 {
		return p.player.SeekTo(res.Time)
	}
	return nil
}

// startPlayback lets a disc that was opened paused start playing (once).
func (p *Playback) startPlayback(d *domain.Disc) error {
	p.startMu.Lock()
	defer p.startMu.Unlock()
	wait, res, ok := p.pendingFor(d)
	waiting := ok && wait
	if ok && res != nil { // the jump was not asked for (a page that missed it): made now, before it plays
		if err := p.jumpToResume(d); err != nil {
			return err
		}
	}
	st, err := p.player.Playback(false)
	if err != nil {
		return err
	}
	if st["state"] == "paused" && (waiting || timeOr0(st["time"]) <= 2) {
		if err := p.player.Play(); err != nil {
			return err
		}
	}
	if waiting {
		p.pendMu.Lock()
		p.pending.Wait = false
		p.pendMu.Unlock()
	}
	return nil
}

// ---------------------------------------------------------------------------------- the use cases

// StartAt is a DVD's title (from 1) and chapter (from 1; 0 for its start) to open the disc at.
type StartAt struct{ Title, Chapter int64 }

var errNoSuchTitle = fail(400, "no_such_title", "The disc has no such title or chapter")

// startAt is where a title's chapter starts, as the disc's IFO files say: the chapter the player jumps to (0: none,
// the title's start) and its time in whole seconds. A title opened at its start skips the stubs it may begin with.
func (p *Playback) startAt(d *domain.Disc, at *StartAt) (chapter, seconds int64, err error) {
	if p.dvd == nil || d.Kind != "dvd" {
		return 0, 0, errNoSuchTitle
	}
	layout, err := p.dvd.Layout(d.Path)
	if err != nil {
		return 0, 0, errNoSuchTitle
	}
	t := layout.Title(at.Title)
	if t == nil || at.Chapter < 0 || int(at.Chapter) > len(t.Chapters) {
		return 0, 0, errNoSuchTitle
	}
	chapter = at.Chapter
	if chapter <= 1 {
		if chapter = t.FirstChapter(); chapter == 1 {
			chapter = 0 // its start, as the title opens
		}
	}
	if chapter == 0 {
		return 0, 0, nil
	}
	return chapter, int64(t.Chapters[chapter-1]), nil
}

// Play opens a disc for a user: at a DVD's title and chapter when start is given, else from where they left it if
// resume is asked (else it starts over). A playlist playing stops there.
func (p *Playback) Play(d *domain.Disc, resume bool, start *StartAt, uid int64) (map[string]any, error) {
	p.clearQueue()
	return p.play(d, resume, start, uid)
}

func (p *Playback) play(d *domain.Disc, resume bool, start *StartAt, uid int64, options ...string) (map[string]any, error) {
	entry := p.resume.Resume(uid, d.FP)
	var res *resumeAt
	if start != nil {
		chapter, at, err := p.startAt(d, start)
		if err != nil {
			return nil, err
		}
		res = &resumeAt{Title: start.Title, Chapter: chapter, Time: at, Asked: true} // opened like a resume
	} else if resume && len(entry) > 0 {
		t := compat.Int(compat.GetOr(entry, "time", int64(0))) - 5
		if t < 0 {
			t = 0
		}
		res = &resumeAt{Title: compat.Int(compat.FirstTruthy(int64(0), entry["title"])), Time: t}
	} else if len(entry) > 0 {
		p.resume.SetResume(uid, d.FP, nil) // started over on purpose
	}
	return p.open(d, res, uid, options...)
}

// open opens a disc for a user, paused, to jump to res (nil: its start) before it plays, with the player's
// options for it besides the languages (see Launcher.cs in streamiso-player).
func (p *Playback) open(d *domain.Disc, res *resumeAt, uid int64, extra ...string) (map[string]any, error) {
	p.autoStart.Store(false)
	p.changes.Add(1)
	defer p.changes.Add(1)
	p.owner.Store(uid)
	p.pendMu.Lock()
	p.pending.set, p.pending.State, p.pending.Wait, p.pending.Resume = true, d.State, true, res
	p.pendMu.Unlock()
	p.fitScreen(d) // before VLC starts, so it opens at the right size
	var options []string
	if d.Kind == "dvd" {
		options = p.resume.Langs(uid, d.FP).PlayerOptions()
	}
	if d.Format == "bluray" && res != nil {
		options = append(options, blurayAt(res)...)
	} else {
		options = append(options, extra...)
	}
	if err := p.state.Write(d.State, options...); err != nil {
		return nil, err
	}
	return map[string]any{"title": p.library.ShownTitle(d), "kind": d.Kind, "format": formatView(d)}, nil
}

// Stop closes the disc, and the plain video if it runs.
func (p *Playback) Stop() error {
	defer p.changes.Add(1)
	p.clearQueue()
	if err := p.state.Write(""); err != nil {
		return err
	}
	go p.video.Stop()
	return nil
}

// Info is what is open: title, kind, the position it resumes from, its cover and, for a CD, its tracks. For the
// splash screen that shows while it opens, also its name, year, season and disc as the library shows them.
func (p *Playback) Info() map[string]any {
	d := p.Playing()
	out := map[string]any{"title": nil, "id": nil, "kind": "dvd", "format": nil}
	if d != nil {
		out["title"] = p.library.ShownTitle(d)
		out["id"] = d.ID
		out["kind"] = d.Kind
		out["format"] = formatView(d)
		_, res, _ := p.pendingFor(d)
		out["resume"] = res != nil
		out["resume_at"] = nil
		if res != nil && !res.Asked { // the player says "continue from" this
			out["resume_at"] = res.Time
		}
		for k, v := range p.library.Shown(d) {
			out[k] = v
		}
		out["cover"] = fmt.Sprintf("/api/cover/%s?v=%d", d.ID, p.covers.Version(d))
		if d.Kind == "cd" {
			out["artist"] = d.Artist
			out["tracks"] = cdTracksView(d)
		}
	}
	return out
}

// nameBlurayTracks gives a Blu-ray's tracks their real languages. With menus, VLC names every track after
// the disc's first clip (often a studio logo in English only) and keeps those names for the film, although
// choosing a track does pick the right one. The player reads the languages of the disc's main title when it
// opens it; they are applied only when their number matches the tracks listed.
func (p *Playback) nameBlurayTracks(d *domain.Disc, st map[string]any) {
	audio, subtitles, ok := p.state.BlurayTracks(d.Path)
	if !ok {
		return
	}
	if tracks, isList := st["audio"].([]map[string]any); isList {
		st["audio"] = domain.RelabelTracks(tracks, audio)
	}
	if tracks, isList := st["subtitles"].([]map[string]any); isList {
		st["subtitles"] = domain.RelabelTracks(tracks, subtitles)
	}
}

// ShareStatus gives the same state to everyone who asks within that long: each viewer asks every second, and each
// time it was read again from the player, with a connection and eight questions.
func (p *Playback) ShareStatus(within time.Duration) { p.shareFor = within }

// Status is the player's state; it also saves where the disc is, for resuming. The map is the caller's to change.
func (p *Playback) Status() (map[string]any, error) {
	if p.shareFor <= 0 {
		return p.readStatus()
	}
	asked := time.Now()
	p.statusMu.Lock()
	defer p.statusMu.Unlock()
	// A player that does not answer takes seconds to say so. Who waited meanwhile gets the same answer: each asking
	// in turn, they would wait for the sum of all.
	if p.statusErr != nil && p.statusAt.After(asked) {
		return nil, p.statusErr
	}
	if p.status != nil && p.statusGen == p.changes.Load() && time.Since(p.statusAt) < p.shareFor {
		return maps.Clone(p.status), nil
	}
	gen := p.changes.Load()
	st, err := p.readStatus()
	p.status, p.statusErr, p.statusGen, p.statusAt = maps.Clone(st), err, gen, time.Now()
	if err != nil {
		return nil, err
	}
	return st, nil
}

func (p *Playback) readStatus() (map[string]any, error) {
	if p.state.Read() == "" {
		return map[string]any{"state": "idle"}, nil
	}
	d := p.Playing()
	var st map[string]any
	var err error
	if d != nil && d.Kind == "cd" {
		st, err = p.cdStatus(d)
		if err == nil && (st["state"] == "playing" || st["state"] == "paused") {
			var dur any
			if d.Duration != nil && *d.Duration != 0 {
				dur = int64(*d.Duration)
			}
			p.rememberPosition(d, st["abs"], dur, nil)
		}
	} else {
		st, err = p.player.Status()
		if err == nil && d != nil && (st["state"] == "playing" || st["state"] == "paused") {
			p.rememberPosition(d, st["time"], st["length"], st["title"])
		}
		if err == nil && d != nil {
			p.watchEnd(d, st)
		}
		if err == nil && d != nil && d.Format == "bluray" && p.state.Has(noMenus) {
			st["menus"] = []string{}
		} else if err == nil && d != nil && d.Format == "bluray" {
			p.nameBlurayTracks(d, st)
			st["menus"] = domain.BlurayMenus
		}
	}
	if err != nil {
		var u *ports.Unavailable
		if errors.As(err, &u) { // the player is still starting (or restarting for a new disc)
			return map[string]any{"state": "offline"}, nil
		}
		return nil, err
	}
	if d != nil && st["state"] == "paused" && p.autoStart.Load() {
		// the next disc, opened by itself: it starts as soon as it is ready, as the page would start it
		if wait, _, ok := p.pendingFor(d); ok && wait {
			p.autoStart.Store(false)
			if err := p.startPlayback(d); err != nil {
				log.Printf("WARNING: Starting '%s' failed: %v", d.Rel, err)
			}
		}
	}
	if d != nil {
		p.watchQueue(d, st)
		if q := p.queueView(); q != nil {
			st["playlist"] = q
		}
		st["disc"] = d.ID // a page shows another disc's state only after it reloads (the next disc opened by itself)
		if g, ok := p.segment(d, st); ok {
			st["skip"] = skipView(g)
		}
	}
	return st, nil
}

// UseSegments gives the openings and credits of the DVD and Blu-ray titles.
func (p *Playback) UseSegments(find func(disc string, title int) (domain.Segment, bool)) {
	p.segments = find
}

// segment is the opening and credits of the title playing, as its status says. A Blu-ray with its menus has none:
// the player does not know which title it is in.
func (p *Playback) segment(d *domain.Disc, st map[string]any) (domain.Segment, bool) {
	if p.segments == nil || d.Kind != "dvd" || (d.Format == "bluray" && !p.state.Has(noMenus)) {
		return domain.Segment{}, false
	}
	title := int(compat.Int(st["title"]))
	if title < 1 {
		return domain.Segment{}, false
	}
	return p.segments(d.ID, title)
}

// skipPart skips the title's opening (to its end) or its credits (to the next episode, else to the title's end,
// where the disc goes on as it would: the next disc may open by itself).
func (p *Playback) skipPart(d *domain.Disc, part string) error {
	if d == nil {
		return fail(409, "nothing_playing", "Nothing is playing")
	}
	st, err := p.player.Status() // the title playing too
	if err != nil {
		return err
	}
	g, ok := p.segment(d, st)
	switch {
	case !ok:
		return fail(409, "nothing_to_skip", "Nothing to skip here")
	case part == "intro" && g.IntroChapter > 0:
		return p.player.SetChapter(int64(g.IntroChapter))
	case part == "intro" && g.IntroEnd > 0:
		return p.player.SeekTo(int64(g.IntroEnd + 0.5))
	case part == "credits" && g.Credits > 0:
		if g.Next > 0 {
			return p.player.SetTitle(int64(g.Next))
		}
		if length := compat.Int(st["length"]); length > 2 {
			return p.player.SeekTo(length - 1)
		}
	}
	return fail(409, "nothing_to_skip", "Nothing to skip here")
}

// Command runs a player command ({"action": ..., "value": ...}, see docs/API.md).
func (p *Playback) Command(payload map[string]any) error {
	if p.state.Read() == "" {
		return fail(409, "nothing_playing", "Nothing is playing")
	}
	if payload == nil {
		return fail(400, "invalid_json", "Invalid JSON")
	}
	defer p.changes.Add(1)
	action := payload["action"]
	d := p.Playing()
	err := func() error {
		switch action {
		case "resume_apply":
			if d != nil {
				return p.applyResume(d)
			}
			return nil
		case "start":
			return p.startPlayback(d)
		case "playlist_next":
			return p.skip(1)
		case "playlist_prev":
			return p.skip(-1)
		case "nav":
			return p.player.Nav(compat.Str(compat.GetOr(payload, "value", "")))
		case "skip": // {"value": "intro" or "credits"}
			return p.skipPart(d, compat.Str(compat.GetOr(payload, "value", "")))
		}
		if d != nil && d.Kind == "cd" {
			if handled, err := p.cdCommand(d, action, payload); handled || err != nil {
				return err
			}
		}
		number := func(lo, hi int64, set func(int64) error) error {
			v, err := intField(payload, "value", lo, hi)
			if err != nil {
				return err
			}
			return set(v)
		}
		switch action {
		case "toggle":
			return p.player.Pause()
		case "play": // whatever it was doing, unlike toggle
			return p.player.Play()
		case "pause":
			st, err := p.player.Playback(false)
			if err != nil || st["state"] != "playing" {
				return err
			}
			return p.player.Pause()
		case "seek":
			return number(0, 86400, p.player.SeekTo)
		case "chapter_next":
			return p.player.NextChapter()
		case "chapter_prev":
			return p.player.PrevChapter()
		case "volume":
			return number(0, 100, p.player.SetVolume)
		case "rate":
			return number(domain.MinRate, domain.MaxRate, p.player.SetRate)
		case "audio", "subtitle":
			set := p.player.SetAudio
			lo := int64(0)
			if action == "subtitle" {
				set, lo = p.player.SetSubtitle, -1
			}
			return number(lo, 1000000, func(id int64) error {
				if err := set(id); err != nil {
					return err
				}
				p.rememberLang(d, action == "audio", id)
				return nil
			})
		case "menu", "return":
			if d != nil && d.Format == "bluray" && p.state.Has(noMenus) {
				return &domain.ValueError{Code: "unknown_menu", Msg: "Unknown menu"}
			}
			if d != nil && d.Format == "bluray" {
				// The disc's own program draws every menu but two: the pop-up menu (the remote's Pop-up key,
				// the default) and the main menu (Top menu), which the player calls as for a DVD (openMenu).
				// VLC's remote-control port has neither, so they go through the state folder.
				if action == "return" {
					return &domain.ValueError{Code: "bluray_use_menu", Msg: "Use the menu button: on a Blu-ray it opens the disc's pop-up menu"}
				}
				switch id, _ := payload["value"].(string); id {
				case "", domain.MenuPopup:
					return p.state.Signal("popup")
				case domain.MenuTitle:
					return p.state.Signal("menu-title")
				}
				return &domain.ValueError{Code: "unknown_menu", Msg: "Unknown menu"}
			}
			if action == "menu" {
				id, _ := payload["value"].(string)
				return p.openMenu(id)
			}
			return p.player.PartMenu()
		}
		return fail(400, "unknown_action", "Unknown action")
	}()
	var ve *domain.ValueError
	var u *ports.Unavailable
	switch {
	case errors.As(err, &ve):
		return valueFailure(ve)
	case errors.As(err, &u):
		return fail(503, "player_not_ready", "Player not ready")
	}
	return err
}

// StartPlainVideo starts the plain video (HLS) if needed, and returns once it can be played.
func (p *Playback) StartPlainVideo() error {
	if !p.video.Available() {
		return fail(501, "hls_not_set", "Plain video is not set up on this server: see HLS in the README")
	}
	if err := p.video.Start(); err != nil {
		log.Printf("WARNING: Plain video: %v", err)
		return fail(502, "hls_failed", err.Error())
	}
	if !p.video.WaitReady(10 * time.Second) {
		return fail(504, "hls_timeout", "The plain video did not start")
	}
	return nil
}

// PlainVideoFile is a file of the plain video, or "" if there is no such file.
func (p *Playback) PlainVideoFile(name string) string { return p.video.File(name) }
