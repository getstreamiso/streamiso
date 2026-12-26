package app

// Player sessions: a disc playing on one of the player's sessions, with who opened it and who is watching. The
// player plays a disc in each of its sessions ("1", "2"...: PLAYER_SESSIONS of them), always there, idle when
// nothing is open. Playing a disc picks the session (Pick): the one the same login opened, else an idle one.
//
// Who watches is who asks for the session's state: the pages and apps that show a disc poll it about once a
// second. A login that asked in the last ViewerTimeout counts as watching.

import (
	"sort"
	"strconv"
	"sync"
	"time"

	"streamiso/internal/domain"
)

// ViewerTimeout is how long a viewer counts as watching after it last asked for the state.
const ViewerTimeout = 15 * time.Second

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
}

type PlayerSessions struct {
	mu      sync.Mutex
	picking sync.Mutex // Start: one pick at a time
	list    []*playerSession
}

// NewPlayerSessions is the sessions of the player, one for each playback, numbered from 1.
func NewPlayerSessions(playbacks ...*Playback) *PlayerSessions {
	s := &PlayerSessions{}
	for i, p := range playbacks {
		s.list = append(s.list, &playerSession{id: strconv.Itoa(i + 1), playback: p, viewers: map[int64]*Viewer{}})
	}
	return s
}

// loginKey is what tells logins apart: the login's id, or -(user id) for a media token.
func loginKey(u *domain.User, ss *domain.Session) int64 {
	if ss != nil {
		return ss.ID
	}
	return -u.ID
}

func (s *PlayerSessions) find(id string) (*playerSession, error) {
	for _, ps := range s.list {
		if ps.id == id {
			return ps, nil
		}
	}
	return nil, fail(404, "no_such_session", "There is no such session")
}

// Playback is the player of a session, or a 404 no_such_session.
func (s *PlayerSessions) Playback(id string) (*Playback, error) {
	ps, err := s.find(id)
	if err != nil {
		return nil, err
	}
	return ps.playback, nil
}

// List is every session.
func (s *PlayerSessions) List() []PlayerSession {
	out := make([]PlayerSession, 0, len(s.list))
	for _, ps := range s.list {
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
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ps := range s.list {
		if ps.opener != nil && ps.opener.login == key && ps.playback.IsOpen() {
			return ps.id, nil
		}
	}
	for _, ps := range s.list {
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
	ps, err := s.find(id)
	if err != nil {
		return nil, err
	}
	out, err := ps.playback.Play(d, resume, start, u.ID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	ps.opener = &Opener{UserID: u.ID, UserName: u.Name, At: time.Now(), login: loginKey(u, ss)}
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
	s.mu.Unlock()
	return nil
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
