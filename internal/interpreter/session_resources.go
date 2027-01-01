package interpreter

import (
	"fmt"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	"github.com/bitcanon/natt/internal/notify"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func projectResource(name string) string { return "project:" + strings.ToLower(name) }
func taskResource(id int) string         { return fmt.Sprintf("task:%d", id) }

func (s *Session) resourceVisitor() nruntime.ResourceVisitor {
	return nruntime.ResourceVisitor{Name: s.actor(), Label: s.sessionLabel}
}

// SessionStatus describes the current user and resource state.
type SessionStatus struct {
	Text       string
	Spans      []OutputSpan
	LockHolder string
}

// Status returns the current user and collaborator information.
func (s *Session) Status() SessionStatus {
	var out outputBuilder
	lockHolder := ""
	name, connection := s.actor(), "local"
	if s.principal != "" {
		connection = "SSH"
	} else if s.localUser != "" {
		name = s.localUser
	}
	out.styled(name, model.RoleInfobarUser)
	out.styled(" (", model.RoleInfobarPunctuation)
	out.styled(connection, model.RoleInfobarConnection)
	out.styled(")", model.RoleInfobarPunctuation)
	appendVisitor := func(visitor nruntime.ResourceVisitor) {
		out.styled(visitor.Name, model.RoleInfobarVisitor)
		if visitor.Label != "" {
			out.styled(" (", model.RoleInfobarPunctuation)
			out.styled(visitor.Label, model.RoleInfobarVisitorTag)
			out.styled(")", model.RoleInfobarPunctuation)
		}
	}
	appendVisitors := func(visitors []nruntime.ResourceVisitor) {
		for i, visitor := range visitors {
			if i > 0 {
				out.styled(", ", model.RoleInfobarPunctuation)
			}
			appendVisitor(visitor)
		}
	}

	switch s.mode {
	case projectMode, workProjectMode:
		details := s.runtime.DescribeResource(s.id, projectResource(s.name))
		if details.Editor.Name != "" {
			out.styled(" - ", model.RoleInfobarPunctuation)
			out.styled("locked by ", model.RoleInfobarLockNotice)
			appendVisitor(details.Editor)
			lockHolder = visitorLabel(details.Editor)
		}
		var others []nruntime.ResourceVisitor
		for _, visitor := range details.Visitors {
			if visitor != details.Editor {
				others = append(others, visitor)
			}
		}
		if len(others) > 0 {
			out.styled(" - ", model.RoleInfobarPunctuation)
			out.styled("with ", model.RoleInfobarViewNotice)
			appendVisitors(others)
		}
	case taskMode, workTaskMode:
		details := s.runtime.DescribeResource(s.id, taskResource(s.taskID))
		cfg := s.runtime.Running()
		task := findTask(&cfg, s.taskID)
		canEdit := task != nil && s.canWorkOnTasks() && s.authorizeTask(&cfg, task, false) == nil
		if details.Editor.Name != "" {
			out.styled(" - ", model.RoleInfobarPunctuation)
			out.styled("locked by ", model.RoleInfobarLockNotice)
			appendVisitor(details.Editor)
			lockHolder = visitorLabel(details.Editor)
		} else if task == nil {
			out.styled(" - ", model.RoleInfobarPunctuation)
			out.styled("no longer available", model.RoleInfobarTaskState)
		} else {
			out.styled(" - ", model.RoleInfobarPunctuation)
			if !canEdit {
				out.styled("read-only", model.RoleInfobarTaskState)
			} else if !details.OwnsEdit {
				out.styled("reopen to edit", model.RoleInfobarTaskState)
			} else {
				out.styled(fmt.Sprintf("editing task %d", s.taskID), model.RoleInfobarTaskState)
			}
			if len(details.Visitors) > 0 {
				out.styled(" - ", model.RoleInfobarPunctuation)
				out.styled("viewed by ", model.RoleInfobarViewNotice)
				appendVisitors(details.Visitors)
			}
		}
	}
	s.appendDueNotice(&out, time.Now())
	return SessionStatus{Text: out.String(), Spans: out.spans, LockHolder: lockHolder}
}

func visitorLabel(visitor nruntime.ResourceVisitor) string {
	if visitor.Label != "" {
		return visitor.Name + " (" + visitor.Label + ")"
	}
	return visitor.Name
}

func (s *Session) syncResources(previousMode mode) outputBuilder {
	project, task := "", 0
	switch s.mode {
	case projectMode, workProjectMode, workTaskMode:
		project = s.name
	}
	if s.mode == taskMode || s.mode == workTaskMode {
		task = s.taskID
	}
	if previousMode == workProjectMode && s.mode == workTaskMode && s.presentProject != "" {
		s.runtime.ReleaseEdit(s.id, projectResource(s.presentProject))
	}
	var out outputBuilder
	notify := func(role, text string) { out.styled(text+"\n", role) }
	if !strings.EqualFold(project, s.presentProject) {
		if s.presentProject != "" {
			s.runtime.LeaveResource(s.id, projectResource(s.presentProject))
		}
		s.presentProject = project
		if project != "" {
			others, _ := s.runtime.EnterResource(s.id, s.resourceVisitor(), projectResource(project), false)
			if len(others) > 0 {
				notify(model.RoleMessageInfo, fmt.Sprintf("Project %q is also open by %s.", project, strings.Join(others, ", ")))
			}
		}
	}
	if task != s.presentTask {
		if s.presentTask != 0 {
			s.runtime.LeaveResource(s.id, taskResource(s.presentTask))
		}
		s.presentTask = task
		if task != 0 {
			cfg := s.runtime.Running()
			current := findTask(&cfg, task)
			canEdit := current != nil && s.canWorkOnTasks() && s.authorizeTask(&cfg, current, false) == nil
			others, owner := s.runtime.EnterResource(s.id, s.resourceVisitor(), taskResource(task), canEdit)
			if owner != "" {
				notify(model.RoleMessageWarning, fmt.Sprintf("Task %d is being edited by %s; reopen it after they leave to edit.", task, owner))
			} else if len(others) > 0 {
				notify(model.RoleMessageInfo, fmt.Sprintf("Task %d is also open by %s.", task, strings.Join(others, ", ")))
			}
		}
	}
	return out
}

func (s *Session) requireTaskEdit(id int) error {
	if s.loading || s.preview {
		return nil
	}
	cfg := s.runtime.Running()
	if task := findTask(&cfg, id); task != nil {
		if err := s.authorizeTask(&cfg, task, false); err != nil {
			return err
		}
	}
	key := taskResource(id)
	if s.runtime.OwnsEdit(s.id, key) {
		return nil
	}
	if _, owner := s.runtime.ResourceState(s.id, key); owner != "" {
		return fmt.Errorf("task %d is being edited by %s", id, owner)
	}
	return fmt.Errorf("reopen task %d to acquire its edit lock", id)
}

func (s *Session) requireUnlocked(key, description string) error {
	if s.loading || s.preview {
		return nil
	}
	if _, owner := s.runtime.ResourceState(s.id, key); owner != "" {
		return fmt.Errorf("%s is being edited by %s", description, owner)
	}
	return nil
}

func (s *Session) withProjectEdit(change func() error) error {
	if s.loading || s.preview {
		return change()
	}
	key := projectResource(s.name)
	acquired, owner := s.runtime.AcquireEdit(s.id, s.resourceVisitor(), key)
	if owner != "" {
		return fmt.Errorf("project %q is being edited by %s", s.name, owner)
	}
	err := change()
	if err != nil && acquired {
		s.runtime.ReleaseEdit(s.id, key)
	}
	return err
}

// appendDueNotice adds a short count of the user's overdue and due-today
// open tasks. It stays silent when there is nothing to report.
func (s *Session) appendDueNotice(out *outputBuilder, now time.Time) {
	if s.principal == "" {
		return
	}
	cfg := s.runtime.Running()
	user := auth.FindUser(cfg, s.principal)
	if user == nil || user.InfobarDueOff {
		return
	}
	date, err := notify.DigestDate(cfg, *user, now)
	if err != nil {
		out.styled(" - ", model.RoleInfobarPunctuation)
		out.styled("invalid notification timezone", model.RoleMessageWarning)
		return
	}
	digest := notify.BuildDigest(cfg, *user, date)
	overdue, today := len(digest.Overdue), len(digest.Today)
	if overdue == 0 && today == 0 {
		return
	}
	out.styled(" - ", model.RoleInfobarPunctuation)
	if overdue > 0 {
		out.styled(fmt.Sprintf("%d overdue", overdue), model.RoleDueOverdue)
	}
	if today > 0 {
		if overdue > 0 {
			out.styled(", ", model.RoleInfobarPunctuation)
		}
		out.styled(fmt.Sprintf("%d due today", today), model.RoleDueToday)
	}
}
