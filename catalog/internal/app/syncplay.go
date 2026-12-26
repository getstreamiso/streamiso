package app

// Watching together (SyncPlay): everyone watching a session sees the same picture, since a session is one stream.
// What a group needs besides: who may control the session (whoever opened its disc and the administrators always;
// everyone else when the opener lets everyone, or the people they name), and a chat with reactions. The chat lives
// in memory, the last MaxChat messages of each session, and goes with its disc: stopping it, or someone else
// opening another one, starts the session over.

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

// Control is who may control a session besides its opener and the administrators.
type Control struct {
	Everyone bool
	Users    map[int64]string // their ids, with their names
}

// group is a session's control and chat (under PlayerSessions.mu).
type group struct {
	control Control
	chat    []ChatMessage
	last    int64 // the id of the last message
}

func newGroup() group { return group{control: Control{Everyone: true, Users: map[int64]string{}}} }

// reset starts a group over: everyone controls, and no messages. The ids go on, so a client asking for the
// messages after the last one it saw misses none.
func (g *group) reset() {
	last := g.last
	*g = newGroup()
	g.last = last
}

// mayControl tells whether a user may control a session (under mu).
func (ps *playerSession) mayControl(u *domain.User) bool {
	if u.Admin || ps.opener == nil || ps.opener.UserID == u.ID {
		return true
	}
	if ps.group.control.Everyone {
		return true
	}
	_, ok := ps.group.control.Users[u.ID]
	return ok
}

// MayControl tells whether a user may control a session: play another disc in it, stop it, send it commands, or
// change who controls it. A session nobody opened (after a restart) may be controlled by anyone.
func (s *PlayerSessions) MayControl(id string, u *domain.User) (bool, error) {
	ps, err := s.find(id)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return ps.mayControl(u), nil
}

// errNotInControl answers a user who may not control the session.
var errNotInControl = fail(403, "not_in_control", "Only whoever opened the disc, or whom they let, controls this session")

// NotInControl is the 403 answer for a user who may not control a session.
func NotInControl() error { return errNotInControl }

// SetControl changes who may control a session: everyone, or else the users named (their ids). Only someone who
// controls it may.
func (s *PlayerSessions) SetControl(id string, u *domain.User, everyone bool, users []int64) error {
	ps, err := s.find(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !ps.mayControl(u) {
		return errNotInControl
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
	ps.group.last++
	m := ChatMessage{ID: ps.group.last, UserID: u.ID, UserName: u.Name, Text: text, Reaction: reaction, At: time.Now()}
	ps.group.chat = append(ps.group.chat, m)
	if n := len(ps.group.chat); n > MaxChat {
		ps.group.chat = slices.Clone(ps.group.chat[n-MaxChat:])
	}
	return m, nil
}

// Group is a session's control and the messages sent to it after the one with id after (0: all it keeps), with
// whether the user may control it and the id of its last message.
func (s *PlayerSessions) Group(id string, u *domain.User, after int64) (control Control, mayControl bool,
	messages []ChatMessage, last int64, err error) {
	ps, err := s.find(id)
	if err != nil {
		return Control{}, false, nil, 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	control = Control{Everyone: ps.group.control.Everyone, Users: map[int64]string{}}
	for uid, name := range ps.group.control.Users {
		control.Users[uid] = name
	}
	for _, m := range ps.group.chat {
		if m.ID > after {
			messages = append(messages, m)
		}
	}
	return control, ps.mayControl(u), messages, ps.group.last, nil
}
