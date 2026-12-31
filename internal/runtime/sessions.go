package runtime

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

type sessionOwner struct {
	id      uint64
	visitor ResourceVisitor
}

// ResourceVisitor identifies one session using a resource.
type ResourceVisitor struct {
	Name  string
	Label string
}

// ChatMessage is a message from an interactive session.
type ChatMessage struct {
	From        ResourceVisitor
	Text        string
	SentAt      time.Time
	ShowSession bool
}

type interactiveSession struct {
	visitor ResourceVisitor
	inbox   chan ChatMessage
}

const chatQueueSize = 64

// ErrChatMuted identifies a message blocked by the recipient's mute.
var ErrChatMuted = errors.New("has muted you; message not sent")

// ErrChatSelf identifies an attempt to chat with the sender's own account.
var ErrChatSelf = errors.New("cannot chat with yourself")

// ResourceDetails describes the other visitors and edit lock for a resource.
type ResourceDetails struct {
	Visitors []ResourceVisitor
	Editor   ResourceVisitor
	OwnsEdit bool
}

// LockCommands serializes complete commands, including their logging and saves.
func (r *Runtime) LockCommands() func() {
	r.commandMu.Lock()
	return r.commandMu.Unlock
}

// RegisterInteractive reserves an interactive session slot.
func (r *Runtime) RegisterInteractive(id uint64, visitor ResourceVisitor) (<-chan ChatMessage, error) {
	limit := r.Running().SSHMaxSessions
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if len(r.interactive) >= limit {
		return nil, fmt.Errorf("SSH session limit of %d reached", limit)
	}
	if r.interactive == nil {
		r.interactive = make(map[uint64]*interactiveSession)
	}
	if _, exists := r.interactive[id]; exists {
		return nil, fmt.Errorf("interactive session is already registered")
	}
	inbox := make(chan ChatMessage, chatQueueSize)
	r.interactive[id] = &interactiveSession{visitor: visitor, inbox: inbox}
	return inbox, nil
}

// ChatUsers returns the currently connected sessions.
func (r *Runtime) ChatUsers() []ResourceVisitor {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	users := make([]ResourceVisitor, 0, len(r.interactive))
	for _, session := range r.interactive {
		users = append(users, session.visitor)
	}
	sort.Slice(users, func(i, j int) bool {
		if users[i].Name != users[j].Name {
			return users[i].Name < users[j].Name
		}
		return users[i].Label < users[j].Label
	})
	return users
}

// ChatRecipient resolves an online user for an active session.
func (r *Runtime) ChatRecipient(sender uint64, recipient string) (string, error) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	from, ok := r.interactive[sender]
	if !ok {
		return "", fmt.Errorf("chat requires an active interactive session")
	}
	if strings.EqualFold(from.visitor.Name, recipient) {
		return "", ErrChatSelf
	}
	for _, session := range r.interactive {
		if strings.EqualFold(session.visitor.Name, recipient) {
			return session.visitor.Name, nil
		}
	}
	return "", fmt.Errorf("user %q is not online", recipient)
}

// SetChatMute changes the caller's account-wide, in-memory mute list.
func (r *Runtime) SetChatMute(id uint64, target string, mute bool) (bool, error) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	session, ok := r.interactive[id]
	if !ok {
		return false, fmt.Errorf("chat requires an active interactive session")
	}
	owner := session.visitor.Name
	for name := range r.chatMutes {
		if strings.EqualFold(name, owner) {
			owner = name
			break
		}
	}
	targets := r.chatMutes[owner]
	for name := range targets {
		if strings.EqualFold(name, target) {
			if mute {
				return false, nil
			}
			delete(targets, name)
			if len(targets) == 0 {
				delete(r.chatMutes, owner)
			}
			return true, nil
		}
	}
	if !mute {
		return false, nil
	}
	if r.chatMutes == nil {
		r.chatMutes = make(map[string]map[string]struct{})
	}
	if targets == nil {
		targets = make(map[string]struct{})
		r.chatMutes[owner] = targets
	}
	targets[target] = struct{}{}
	return true, nil
}

func (r *Runtime) chatMuted(recipient, sender string) bool {
	for owner, targets := range r.chatMutes {
		if strings.EqualFold(owner, recipient) {
			for target := range targets {
				if strings.EqualFold(target, sender) {
					return true
				}
			}
		}
	}
	return false
}

// SendChat queues a message for every online session of a user, or none.
func (r *Runtime) SendChat(sender uint64, recipient, text string) error {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	from, ok := r.interactive[sender]
	if !ok {
		return fmt.Errorf("chat requires an active interactive session")
	}
	if strings.EqualFold(from.visitor.Name, recipient) {
		return ErrChatSelf
	}
	var recipients []*interactiveSession
	senderSessions := 0
	for _, session := range r.interactive {
		if strings.EqualFold(session.visitor.Name, from.visitor.Name) {
			senderSessions++
		}
		if strings.EqualFold(session.visitor.Name, recipient) {
			if r.chatMuted(session.visitor.Name, from.visitor.Name) {
				return fmt.Errorf("%s %w", session.visitor.Name, ErrChatMuted)
			}
			if len(session.inbox) == cap(session.inbox) {
				return fmt.Errorf("user %q has a full message queue; message not sent", recipient)
			}
			recipients = append(recipients, session)
		}
	}
	if len(recipients) == 0 {
		return fmt.Errorf("user %q is not online", recipient)
	}
	message := ChatMessage{From: from.visitor, Text: text, SentAt: time.Now(), ShowSession: senderSessions > 1}
	for _, session := range recipients {
		session.inbox <- message
	}
	return nil
}

// InteractiveCount reports the number of active interactive sessions.
func (r *Runtime) InteractiveCount() int {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	return len(r.interactive)
}

// OtherInteractive reports whether another interactive session is active.
func (r *Runtime) OtherInteractive(id uint64) bool {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	for active := range r.interactive {
		if active != id {
			return true
		}
	}
	return false
}

// EnterResource records a visitor and optionally takes the edit lock.
func (r *Runtime) EnterResource(id uint64, visitor ResourceVisitor, key string, edit bool) ([]string, string) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if r.visitors == nil {
		r.visitors = make(map[string]map[uint64]ResourceVisitor)
	}
	if r.visitors[key] == nil {
		r.visitors[key] = make(map[uint64]ResourceVisitor)
	}
	var others []string
	for visitorID, user := range r.visitors[key] {
		if visitorID != id {
			others = append(others, user.Name)
		}
	}
	sort.Strings(others)
	r.visitors[key][id] = visitor
	if edit {
		if r.editLocks == nil {
			r.editLocks = make(map[string]sessionOwner)
		}
		if _, exists := r.editLocks[key]; !exists {
			r.editLocks[key] = sessionOwner{id, visitor}
		}
	}
	if owner, ok := r.editLocks[key]; ok && owner.id != id {
		return others, owner.visitor.Name
	}
	return others, ""
}

// ResourceState reports other visitors and any other session's edit lock.
func (r *Runtime) ResourceState(id uint64, key string) (bool, string) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	others := false
	for visitor := range r.visitors[key] {
		if visitor != id {
			others = true
			break
		}
	}
	if owner, ok := r.editLocks[key]; ok && owner.id != id {
		return others, owner.visitor.Name
	}
	return others, ""
}

// AcquireEdit reserves a resource for one session.
func (r *Runtime) AcquireEdit(id uint64, visitor ResourceVisitor, key string) (bool, string) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if owner, ok := r.editLocks[key]; ok {
		if owner.id == id {
			return false, ""
		}
		return false, owner.visitor.Name
	}
	if r.editLocks == nil {
		r.editLocks = make(map[string]sessionOwner)
	}
	r.editLocks[key] = sessionOwner{id, visitor}
	return true, ""
}

// DescribeResource returns a consistent snapshot of visitors and the edit lock.
func (r *Runtime) DescribeResource(id uint64, key string) ResourceDetails {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	var details ResourceDetails
	for visitorID, visitor := range r.visitors[key] {
		if visitorID != id {
			details.Visitors = append(details.Visitors, visitor)
		}
	}
	sort.Slice(details.Visitors, func(i, j int) bool {
		if details.Visitors[i].Name != details.Visitors[j].Name {
			return details.Visitors[i].Name < details.Visitors[j].Name
		}
		return details.Visitors[i].Label < details.Visitors[j].Label
	})
	if owner, ok := r.editLocks[key]; ok {
		details.OwnsEdit = owner.id == id
		if !details.OwnsEdit {
			details.Editor = owner.visitor
		}
	}
	return details
}

// OwnsEdit reports whether the session holds a resource's edit lock.
func (r *Runtime) OwnsEdit(id uint64, key string) bool {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	owner, ok := r.editLocks[key]
	return ok && owner.id == id
}

// LeaveResource removes a visitor and its edit lock.
func (r *Runtime) LeaveResource(id uint64, key string) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	delete(r.visitors[key], id)
	if len(r.visitors[key]) == 0 {
		delete(r.visitors, key)
	}
	if owner, ok := r.editLocks[key]; ok && owner.id == id {
		delete(r.editLocks, key)
	}
}

// ReleaseEdit releases an edit lock without leaving the resource.
func (r *Runtime) ReleaseEdit(id uint64, key string) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if owner, ok := r.editLocks[key]; ok && owner.id == id {
		delete(r.editLocks, key)
	}
}

// UnregisterSession releases all of a session's resources and its slot.
func (r *Runtime) UnregisterSession(id uint64) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if session, ok := r.interactive[id]; ok {
		delete(r.interactive, id)
		close(session.inbox)
	}
	for key, visitors := range r.visitors {
		delete(visitors, id)
		if len(visitors) == 0 {
			delete(r.visitors, key)
		}
	}
	for key, owner := range r.editLocks {
		if owner.id == id {
			delete(r.editLocks, key)
		}
	}
}
