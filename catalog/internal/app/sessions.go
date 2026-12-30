package app

// Player sessions: a disc playing on one of the player's sessions, with who opened it and who is watching. The
// player plays a disc in each of its sessions ("1", "2"...: as many as the settings' player_sessions), always
// there, idle when nothing is open. Playing a disc picks the session (Pick): the one the same login opened, else
// an idle one. Fewer sessions in the settings leave the ones past them playing until they are stopped.
//
// Who watches is who asks for the session's state: the pages and apps that show a disc poll it about once a
// second. A login that asked in the last ViewerTimeout counts as watching. A disc nobody watches for
// UnwatchedTimeout is closed (CloseUnwatched).

import (
	"log"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"streamiso/internal/domain"
)

// ViewerTimeout is how long a viewer counts as watching after it last asked for the state.
const ViewerTimeout = 15 * time.Second

// UnwatchedTimeout is how long a disc stays open with nobody watching: time for a page that reloads, or a TV that
// lost the network, to come back.
const UnwatchedTimeout = 5 * time.Minute

// Viewer is a login watching a session: its user and device.
type Viewer struct {
	UserID   int64
	UserName string
	Device   domain.Session // the login, for its kind, name and agent (zero for a media token)
	Since    time.Time
	seen     time.Time
}

// PlayerSession is a session as the API shows it.
type PlayerSession struct {
	ID       string
	Disc     *domain.Disc // nil when idle
	OpenedBy *Opener      // nil when idle, or after a restart until a disc is opened
	Viewers  []Viewer     // by when they started watching
	Together bool         // watching together is on (syncplay.go)
}

// Opener is who opened the disc of a session, and when.
type Opener struct {
	UserID   int64
	UserName string
	At       time.Time
	login    int64 // the login it came from (see loginKey)
}

type playerSession struct {
	id       string
	playback *Playback
	opener   *Opener
	viewers  map[int64]*Viewer // by login (see loginKey)
	group    group             // who may control it, and its chat (syncplay.go)
	watched  time.Time         // when someone was last known to watch the disc open (zero: not looked at yet)
}

type PlayerSessions struct {
	mu      sync.Mutex
	picking sync.Mutex // Start: one pick at a time
	count   func() int
	newOne  func(n int) *Playback
	list    []*playerSession // made as the settings ask for more, never fewer
}

// NewPlayerSessions is the sessions of the player: count is how many the settings offer, and newOne makes the
// playback of session n (from 1) the first time it is offered.
func NewPlayerSessions(count func() int, newOne func(n int) *Playback) *PlayerSessions {
	return &PlayerSessions{count: count, newOne: newOne}
}

// sessions is every session made, after making the ones the settings offer now, and how many they offer.
func (s *PlayerSessions) sessions() ([]*playerSession, int) {
	n := min(max(s.count(), 1), domain.MaxPlayerSessions)
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.list) < n {
		id := len(s.list) + 1
		s.list = append(s.list, &playerSession{id: strconv.Itoa(id), playback: s.newOne(id), viewers: map[int64]*Viewer{},
			group: newGroup()})
	}
	return slices.Clone(s.list), n
}

// loginKey is what tells logins apart: the login's id, or -(user id) for a media token.
func loginKey(u *domain.User, ss *domain.Session) int64 {
	if ss != nil {
		return ss.ID
	}
	return -u.ID
}

func (s *PlayerSessions) find(id string) (*playerSession, error) {
	list, _ := s.sessions()
	for _, ps := range list {
		if ps.id == id {
			return ps, nil
		}
	}
	return nil, NoSuchSession()
}

// NoSuchSession is the 404 of a session there is not.
func NoSuchSession() error { return fail(404, "no_such_session", "There is no such session") }

// Playback is the player of a session, or a 404 no_such_session.
func (s *PlayerSessions) Playback(id string) (*Playback, error) {
	ps, err := s.find(id)
	if err != nil {
		return nil, err
	}
	return ps.playback, nil
}

// List is every session the settings offer, and any past them still playing a disc.
func (s *PlayerSessions) List() []PlayerSession {
	list, n := s.sessions()
	out := make([]PlayerSession, 0, len(list))
	for i, ps := range list {
		if i >= n && !ps.playback.IsOpen() {
			continue
		}
		one, _ := s.Get(ps.id)
		out = append(out, *one)
	}
	return out
}

// Get is a session, or a 404 no_such_session.
func (s *PlayerSessions) Get(id string) (*PlayerSession, error) {
	ps, err := s.find(id)
	if err != nil {
		return nil, err
	}
	out := &PlayerSession{ID: id, Disc: ps.playback.Playing()}
	s.mu.Lock()
	defer s.mu.Unlock()
	if out.Disc != nil && ps.opener != nil {
		o := *ps.opener
		out.OpenedBy = &o
	}
	out.Together = out.Disc != nil && ps.group.on
	cut := time.Now().Add(-ViewerTimeout)
	for k, v := range ps.viewers {
		if v.seen.Before(cut) {
			delete(ps.viewers, k)
		} else if out.Disc != nil {
			out.Viewers = append(out.Viewers, *v)
		}
	}
	sort.Slice(out.Viewers, func(i, j int) bool { return out.Viewers[i].Since.Before(out.Viewers[j].Since) })
	return out, nil
}

// Pick is the session a login plays a disc in: the one it opened the disc of (the next episode replaces the one
// playing), else the first idle one, else a 409 no_free_session.
func (s *PlayerSessions) Pick(u *domain.User, ss *domain.Session) (string, error) {
	key := loginKey(u, ss)
	list, n := s.sessions()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ps := range list {
		if ps.opener != nil && ps.opener.login == key && ps.playback.IsOpen() {
			return ps.id, nil
		}
	}
	for _, ps := range list[:n] {
		if !ps.playback.IsOpen() {
			return ps.id, nil
		}
	}
	return "", fail(409, "no_free_session", "Every session of the player is playing a disc: stop one first")
}

// Play opens a disc in a session for a user's login (see Playback.Play): they are its opener now. The answer
// names the session, and the player page's address for it.
func (s *PlayerSessions) Play(id string, d *domain.Disc, resume bool, start *StartAt, u *domain.User,
	ss *domain.Session) (map[string]any, error) {
	return s.playIn(id, u, ss, func(p *Playback) (map[string]any, error) { return p.Play(d, resume, start, u.ID) })
}

// playIn opens something in a session for a user's login: they are its opener now.
func (s *PlayerSessions) playIn(id string, u *domain.User, ss *domain.Session,
	open func(p *Playback) (map[string]any, error)) (map[string]any, error) {
	ps, err := s.find(id)
	if err != nil {
		return nil, err
	}
	ps.playback.UseQuality(domain.EffectiveQuality(u, ss))
	out, err := open(ps.playback)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if ps.opener == nil || ps.opener.UserID != u.ID {
		ps.group.reset() // someone else's disc: the session starts over for its group
	}
	ps.opener = &Opener{UserID: u.ID, UserName: u.Name, At: time.Now(), login: loginKey(u, ss)}
	ps.watched = time.Now()
	s.mu.Unlock()
	out["session"] = id
	out["player_url"] = "/player?session=" + id
	return out, nil
}

// Stop closes a session's disc.
func (s *PlayerSessions) Stop(id string) error {
	ps, err := s.find(id)
	if err != nil {
		return err
	}
	if err := ps.playback.Stop(); err != nil {
		return err
	}
	s.mu.Lock()
	ps.opener = nil
	ps.watched = time.Time{}
	ps.group.reset()
	s.mu.Unlock()
	return nil
}

// CloseUnwatched closes the discs nobody has watched for that long: a tab closed or a TV turned off leaves its disc
// open, and the player opens it again after a restart. Someone listening with the page in the background does not
// ask for the state, so the player is asked too; when it does not say, the disc stays.
func (s *PlayerSessions) CloseUnwatched(after time.Duration) {
	list, _ := s.sessions()
	for _, ps := range list {
		if s.unwatched(ps, after) && !s.reached(ps) {
			s.closeUnwatched(ps, after)
		}
	}
}

// unwatched tells whether a session has a disc open that nobody asked about for that long. A disc first seen here
// (open since before a restart) counts from now.
func (s *PlayerSessions) unwatched(ps *playerSession, after time.Duration) bool {
	open := ps.playback.IsOpen()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !open {
		ps.watched = time.Time{}
		return false
	}
	if ps.watched.IsZero() {
		ps.watched = time.Now()
	}
	return time.Since(ps.watched) >= after
}

// reached tells whether the session's stream reaches anyone, which counts as watching; true when the player does
// not say.
func (s *PlayerSessions) reached(ps *playerSession) bool {
	if ps.playback.audience == nil {
		return false
	}
	watched, err := ps.playback.audience()
	if err != nil {
		return true
	}
	if watched {
		s.mu.Lock()
		ps.watched = time.Now()
		s.mu.Unlock()
	}
	return watched
}

// closeUnwatched closes the session's disc, unless someone came meanwhile.
func (s *PlayerSessions) closeUnwatched(ps *playerSession, after time.Duration) {
	s.picking.Lock() // no disc opens in it meanwhile
	defer s.picking.Unlock()
	if !s.unwatched(ps, after) {
		return
	}
	if err := s.Stop(ps.id); err != nil {
		log.Printf("WARNING: Closing the disc nobody watches in session %s: %v", ps.id, err)
		return
	}
	log.Printf("Session %s: nobody watching, its disc was closed", ps.id)
}

// Watching notes that a user's login (ss, nil for a media token) asked for a session's state.
func (s *PlayerSessions) Watching(id string, u *domain.User, ss *domain.Session) {
	ps, err := s.find(id)
	if err != nil {
		return
	}
	key, dev := loginKey(u, ss), domain.Session{}
	if ss != nil {
		dev = *ss
	}
	t := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	ps.watched = t
	if v := ps.viewers[key]; v != nil {
		v.seen, v.UserName = t, u.Name
		return
	}
	ps.viewers[key] = &Viewer{UserID: u.ID, UserName: u.Name, Device: dev, Since: t, seen: t}
}

// OpenedBy is the disc a user opened last in a session still playing it, or nil: the one the library shows as
// playing for them.
func (s *PlayerSessions) OpenedBy(uid int64) *domain.Disc {
	var at time.Time
	var out *Playback
	s.mu.Lock()
	for _, ps := range s.list {
		if o := ps.opener; o != nil && o.UserID == uid && o.At.After(at) {
			at, out = o.At, ps.playback
		}
	}
	s.mu.Unlock()
	if out == nil {
		return nil
	}
	return out.Playing()
}

// Start plays a disc in the session Pick gives the login. Two logins starting at once get two sessions.
func (s *PlayerSessions) Start(d *domain.Disc, resume bool, start *StartAt, u *domain.User,
	ss *domain.Session) (map[string]any, error) {
	s.picking.Lock()
	defer s.picking.Unlock()
	id, err := s.Pick(u, ss)
	if err != nil {
		return nil, err
	}
	return s.Play(id, d, resume, start, u, ss)
}

// PlayQueue plays a playlist (see Playback.PlayQueue) in the session Pick gives the login.
func (s *PlayerSessions) PlayQueue(q *Queue, u *domain.User, ss *domain.Session) (map[string]any, error) {
	s.picking.Lock()
	defer s.picking.Unlock()
	id, err := s.Pick(u, ss)
	if err != nil {
		return nil, err
	}
	return s.playIn(id, u, ss, func(p *Playback) (map[string]any, error) { return p.PlayQueue(q, u.ID) })
}
