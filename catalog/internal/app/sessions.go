package app

// Player sessions: a disc playing on a player, with who opened it and who is watching. There is one player, so
// one session ("main"), always there, idle when nothing is open; the API names it all the same
// (/api/sessions/main/...), so that more players can come without new routes.
//
// Who watches is who asks for the session's state: the pages and apps that show a disc poll it about once a
// second. A login that asked in the last ViewerTimeout counts as watching.

import (
	"sort"
	"sync"
	"time"

	"streamiso/internal/domain"
)

// MainSession is the id of the session of the one player.
const MainSession = "main"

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
}

type PlayerSessions struct {
	playback *Playback

	mu      sync.Mutex
	opener  *Opener
	viewers map[int64]*Viewer // by login (session id); a media token's by -user id
}

func NewPlayerSessions(p *Playback) *PlayerSessions {
	return &PlayerSessions{playback: p, viewers: map[int64]*Viewer{}}
}

// Playback is the player of a session, or a 404 no_such_session.
func (s *PlayerSessions) Playback(id string) (*Playback, error) {
	if id != MainSession {
		return nil, fail(404, "no_such_session", "There is no such session")
	}
	return s.playback, nil
}

// List is every session.
func (s *PlayerSessions) List() []PlayerSession {
	one, _ := s.Get(MainSession)
	return []PlayerSession{*one}
}

// Get is a session, or a 404 no_such_session.
func (s *PlayerSessions) Get(id string) (*PlayerSession, error) {
	p, err := s.Playback(id)
	if err != nil {
		return nil, err
	}
	out := &PlayerSession{ID: id, Disc: p.Playing()}
	s.mu.Lock()
	defer s.mu.Unlock()
	if out.Disc != nil && s.opener != nil {
		o := *s.opener
		out.OpenedBy = &o
	}
	cut := time.Now().Add(-ViewerTimeout)
	for k, v := range s.viewers {
		if v.seen.Before(cut) {
			delete(s.viewers, k)
		} else if out.Disc != nil {
			out.Viewers = append(out.Viewers, *v)
		}
	}
	sort.Slice(out.Viewers, func(i, j int) bool { return out.Viewers[i].Since.Before(out.Viewers[j].Since) })
	return out, nil
}

// Play opens a disc in a session for a user (see Playback.Play): they are its opener now.
func (s *PlayerSessions) Play(id string, d *domain.Disc, resume bool, start *StartAt, u *domain.User) (map[string]any, error) {
	p, err := s.Playback(id)
	if err != nil {
		return nil, err
	}
	out, err := p.Play(d, resume, start, u.ID)
	if err == nil {
		s.mu.Lock()
		s.opener = &Opener{UserID: u.ID, UserName: u.Name, At: time.Now()}
		s.mu.Unlock()
	}
	return out, err
}

// Stop closes a session's disc.
func (s *PlayerSessions) Stop(id string) error {
	p, err := s.Playback(id)
	if err != nil {
		return err
	}
	if err := p.Stop(); err != nil {
		return err
	}
	s.mu.Lock()
	s.opener = nil
	s.mu.Unlock()
	return nil
}

// Watching notes that a user's login (ss, nil for a media token) asked for the session's state.
func (s *PlayerSessions) Watching(u *domain.User, ss *domain.Session) {
	key, dev := -u.ID, domain.Session{}
	if ss != nil {
		key, dev = ss.ID, *ss
	}
	t := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if v := s.viewers[key]; v != nil {
		v.seen, v.UserName = t, u.Name
		return
	}
	s.viewers[key] = &Viewer{UserID: u.ID, UserName: u.Name, Device: dev, Since: t, seen: t}
}
