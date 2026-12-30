package runtime

import (
	"fmt"
	"sort"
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
func (r *Runtime) RegisterInteractive(id uint64) error {
	limit := r.Running().SSHMaxSessions
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if len(r.interactive) >= limit {
		return fmt.Errorf("SSH session limit of %d reached", limit)
	}
	if r.interactive == nil {
		r.interactive = make(map[uint64]struct{})
	}
	r.interactive[id] = struct{}{}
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
	delete(r.interactive, id)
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
