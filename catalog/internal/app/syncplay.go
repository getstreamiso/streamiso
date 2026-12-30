package app

// Watching together (SyncPlay): everyone watching a session sees the same picture, since a session is one stream.
// It is off until whoever opened the disc turns it on. Then the group has who may control the
// session (the opener always; everyone else, administrators included, when the opener lets everyone, the default, or
// the people they name), and a chat with reactions. Off, only the opener controls it, and
// there is no chat. The chat lives in memory, the last MaxChat messages of each session, and goes with its disc:
// stopping it, or someone else opening another one, starts the session over, off.

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"streamiso/internal/domain"
)

// MaxChat is how many messages a session keeps; MaxChatText the longest message, in characters.
const (
	MaxChat     = 200
	MaxChatText = 500
)

// Reactions are the reactions a viewer can send, shown floating over the picture.
var Reactions = []string{"❤️", "😂", "😮", "😢", "👏", "🔥"}

// ChatMessage is a message, or a reaction, sent to a session.
type ChatMessage struct {
	ID       int64
	UserID   int64
	UserName string
	Text     string // "" for a reaction
	Reaction string // one of Reactions, or ""
	At       time.Time
}

// Control is who may control a session besides its opener.
type Control struct {
	Everyone bool
	Users    map[int64]string // their ids, with their names
}

// group is a session's control and chat (under PlayerSessions.mu).
type group struct {
	on      bool // watching together is on
	control Control
	chat    []ChatMessage
	last    int64 // the id of the last message
}

func newGroup() group { return group{control: Control{Everyone: true, Users: map[int64]string{}}} }

// reset starts a group over: off, everyone controls once it is on, and no messages. The ids go on, so a client asking for the
// messages after the last one it saw misses none.
func (g *group) reset() {
	last := g.last
	*g = newGroup()
	g.last = last
}

// opened tells whether a user opened the session's disc: they turn watching together on and off, and decide who
// controls it. A session nobody is known to have opened (after a restart) is anyone's, until someone turns watching
// together on: it is theirs from then on (under mu).
func (ps *playerSession) opened(u *domain.User) bool {
	return ps.opener == nil || ps.opener.UserID == u.ID
}

// mayControl tells whether a user may control a session (under mu).
func (ps *playerSession) mayControl(u *domain.User) bool {
	if ps.opened(u) {
		return true
	}
	if !ps.group.on {
		return false
	}
	if ps.group.control.Everyone {
		return true
	}
	_, ok := ps.group.control.Users[u.ID]
	return ok
}

// MayControl tells whether a user may control a session: play another disc in it, stop it, or send it
// commands. A session nobody opened (after a restart) may be controlled by anyone.
func (s *PlayerSessions) MayControl(id string, u *domain.User) (bool, error) {
	ps, err := s.find(id)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return ps.mayControl(u), nil
}

// MayStop tells whether a user may close a session's disc: whoever controls it, and the administrators.
func (s *PlayerSessions) MayStop(id string, u *domain.User) (bool, error) {
	ok, err := s.MayControl(id, u)
	return ok || err == nil && u.Admin, err
}

// errNotInControl answers a user who may not control the session.
var errNotInControl = fail(403, "not_in_control", "Only whoever opened the disc, or whom they let, controls this session")

// NotInControl is the 403 answer for a user who may not control a session.
func NotInControl() error { return errNotInControl }

// SetControl changes who may control a session: everyone, or else the users named (their ids). Only whoever
// opened its disc may.
func (s *PlayerSessions) SetControl(id string, u *domain.User, everyone bool, users []int64) error {
	ps, err := s.find(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !ps.opened(u) {
		return fail(403, "not_session_opener", "Only whoever opened the disc decides who controls the session")
	}
	names := map[int64]string{}
	for _, v := range ps.viewers {
		names[v.UserID] = v.UserName
	}
	for uid, name := range ps.group.control.Users {
		if names[uid] == "" {
			names[uid] = name
		}
	}
	c := Control{Everyone: everyone, Users: map[int64]string{}}
	for _, uid := range users {
		c.Users[uid] = names[uid]
	}
	ps.group.control = c
	return nil
}

// SetTogether turns watching together on or off. Only whoever opened the disc may; turning
// it off clears its chat and who controls it.
func (s *PlayerSessions) SetTogether(id string, u *domain.User, on bool) error {
	ps, err := s.find(id)
	if err != nil {
		return err
	}
	if on && ps.playback.Playing() == nil {
		return fail(409, "nothing_playing", "Nothing is playing")
	}
	s.mu.Lock()
	if !ps.opened(u) {
		s.mu.Unlock()
		return fail(403, "not_session_owner", "Only whoever opened the disc turns watching together on or off")
	}
	changed := on != ps.group.on
	if changed {
		ps.group.reset()
		ps.group.on = on
		if on && ps.opener == nil {
			ps.opener = &Opener{UserID: u.ID, UserName: u.Name, At: time.Now()}
		}
	}
	s.mu.Unlock()
	if changed && on {
		// Each device sets its own volume from now on: the sound they all receive is whole. The player being out of
		// reach is no reason to refuse.
		_ = ps.playback.player.SetVolume(100)
	}
	return nil
}

// errVolumePerDevice answers a volume command while watching together: it would change everyone's.
var errVolumePerDevice = fail(409, "volume_per_device", "Watching together, each device has its own volume")

// Command sends a command to a session, except the volume while watching together is on.
func (s *PlayerSessions) Command(id string, payload map[string]any) error {
	ps, err := s.find(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	together := ps.group.on
	s.mu.Unlock()
	if together && payload["action"] == "volume" {
		return errVolumePerDevice
	}
	return ps.playback.Command(payload)
}

// Say sends a message (text) or a reaction to a session, from a user watching it. It answers the message.
func (s *PlayerSessions) Say(id string, u *domain.User, text, reaction string) (ChatMessage, error) {
	ps, err := s.find(id)
	if err != nil {
		return ChatMessage{}, err
	}
	text = strings.TrimSpace(text)
	switch {
	case reaction != "" && !slices.Contains(Reactions, reaction):
		return ChatMessage{}, fail(400, "unknown_reaction", "Unknown reaction")
	case reaction == "" && text == "":
		return ChatMessage{}, fail(400, "empty_message", "The message is empty")
	case utf8.RuneCountInString(text) > MaxChatText:
		return ChatMessage{}, fail(400, "message_too_long", "The message is too long")
	case reaction != "":
		text = ""
	}
	if ps.playback.Playing() == nil {
		return ChatMessage{}, fail(409, "nothing_playing", "Nothing is playing")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !ps.group.on {
		return ChatMessage{}, fail(409, "together_off", "Watching together is off in this session")
	}
	ps.group.last++
	m := ChatMessage{ID: ps.group.last, UserID: u.ID, UserName: u.Name, Text: text, Reaction: reaction, At: time.Now()}
	ps.group.chat = append(ps.group.chat, m)
	if n := len(ps.group.chat); n > MaxChat {
		ps.group.chat = slices.Clone(ps.group.chat[n-MaxChat:])
	}
	return m, nil
}

// GroupState is a session's group as a user sees it.
type GroupState struct {
	On         bool // watching together is on
	Control    Control
	MayControl bool          // the user may control the session
	Opener     bool          // the user decides who controls it
	Owner      bool          // the user turns watching together on and off
	Messages   []ChatMessage // after the id asked for
	Last       int64         // the id of the last message
}

// Group is a session's group, with the messages sent to it after the one with id after (0: all it keeps).
func (s *PlayerSessions) Group(id string, u *domain.User, after int64) (GroupState, error) {
	ps, err := s.find(id)
	if err != nil {
		return GroupState{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := GroupState{On: ps.group.on, Control: Control{Everyone: ps.group.control.Everyone, Users: map[int64]string{}},
		MayControl: ps.mayControl(u), Opener: ps.opened(u), Owner: ps.opened(u), Last: ps.group.last}
	for uid, name := range ps.group.control.Users {
		g.Control.Users[uid] = name
	}
	for _, m := range ps.group.chat {
		if m.ID > after {
			g.Messages = append(g.Messages, m)
		}
	}
	return g, nil
}
