package interpreter

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
)

func (s *Session) actor() string {
	if s.principal == "" {
		return "console"
	}
	return s.principal
}

func (s *Session) event(event, message string) error {
	return s.runtime.Log(5, "NATT", event, fmt.Sprintf("%s [user: %q]", message, s.actor()))
}

func (s *Session) changed(before model.Config, command string) error {
	after := s.runtime.Running()
	if reflect.DeepEqual(before, after) {
		return nil
	}
	if before.Logging.Size != after.Logging.Size {
		if err := s.runtime.ResizeLog(after.Logging.Size); err != nil {
			return fmt.Errorf("configuration changed but resizing the log failed: %w", err)
		}
	}
	var messages []string
	oldProjects := make(map[string]model.Project)
	newProjects := make(map[string]model.Project)
	for _, p := range before.Projects {
		oldProjects[strings.ToLower(p.Name)] = p
	}
	for _, p := range after.Projects {
		newProjects[strings.ToLower(p.Name)] = p
	}
	words, _ := tokenize(command)
	if len(words) == 4 {
		cmd, _ := resolve(words[0], []string{"rename"})
		kind, _ := resolve(words[1], []string{"project"})
		old, oldOK := oldProjects[strings.ToLower(words[2])]
		newProject, newOK := newProjects[strings.ToLower(words[3])]
		if cmd == "rename" && kind == "project" && oldOK && newOK && old.Name != newProject.Name {
			messages = append(messages, fmt.Sprintf("Project %q renamed to %q", old.Name, newProject.Name))
			delete(oldProjects, strings.ToLower(old.Name))
			delete(newProjects, strings.ToLower(newProject.Name))
		}
	}
	for _, p := range before.Projects {
		old, ok := oldProjects[strings.ToLower(p.Name)]
		if !ok {
			continue
		}
		next, exists := newProjects[strings.ToLower(p.Name)]
		if !exists {
			messages = append(messages, fmt.Sprintf("Project %q deleted", p.Name))
		} else if !reflect.DeepEqual(old, next) {
			messages = append(messages, fmt.Sprintf("Project %q updated", next.Name))
		}
	}
	for _, p := range after.Projects {
		if _, ok := newProjects[strings.ToLower(p.Name)]; !ok {
			continue
		}
		if _, exists := oldProjects[strings.ToLower(p.Name)]; !exists {
			messages = append(messages, fmt.Sprintf("Project %q created", p.Name))
		}
	}
	oldTags, newTags := map[string]model.Tag{}, map[string]model.Tag{}
	for _, tag := range before.Tags {
		oldTags[strings.ToLower(tag.Name)] = tag
	}
	for _, tag := range after.Tags {
		newTags[strings.ToLower(tag.Name)] = tag
	}
	for _, tag := range before.Tags {
		next, ok := newTags[strings.ToLower(tag.Name)]
		if !ok {
			messages = append(messages, fmt.Sprintf("Tag %q deleted", tag.Name))
		} else if !reflect.DeepEqual(tag, next) {
			messages = append(messages, fmt.Sprintf("Tag %q updated", tag.Name))
		}
	}
	for _, tag := range after.Tags {
		if _, ok := oldTags[strings.ToLower(tag.Name)]; !ok {
			messages = append(messages, fmt.Sprintf("Tag %q created", tag.Name))
		}
	}
	oldTasks, newTasks := map[int]model.Task{}, map[int]model.Task{}
	for _, task := range before.Tasks {
		oldTasks[task.ID] = task
	}
	for _, task := range after.Tasks {
		newTasks[task.ID] = task
	}
	for _, task := range before.Tasks {
		if _, ok := newTasks[task.ID]; !ok {
			messages = append(messages, fmt.Sprintf("Task %d deleted", task.ID))
		}
	}
	for _, task := range after.Tasks {
		old, ok := oldTasks[task.ID]
		if !ok {
			messages = append(messages, fmt.Sprintf("Task %d created", task.ID))
			continue
		}
		if !reflect.DeepEqual(old, task) {
			messages = append(messages, fmt.Sprintf("Task %d updated", task.ID))
		}
		if old.Assignee != task.Assignee {
			if task.Assignee == "" {
				messages = append(messages, fmt.Sprintf("Task %d unassigned from %q", task.ID, old.Assignee))
			} else {
				messages = append(messages, fmt.Sprintf("Task %d assigned to %q", task.ID, task.Assignee))
			}
		}
		if old.Owner != task.Owner {
			messages = append(messages, fmt.Sprintf("Task %d owner changed from %q to %q", task.ID, old.Owner, task.Owner))
		}
		if old.Project != task.Project {
			messages = append(messages, fmt.Sprintf("Task %d project changed from %q to %q", task.ID, taskProject(old), taskProject(task)))
		}
		for _, tag := range old.Tags {
			if !containsName(task.Tags, tag) {
				messages = append(messages, fmt.Sprintf("Tag %q removed from task %d", tag, task.ID))
			}
		}
		for _, tag := range task.Tags {
			if !containsName(old.Tags, tag) {
				messages = append(messages, fmt.Sprintf("Tag %q added to task %d", tag, task.ID))
			}
		}
	}
	if len(messages) == 0 {
		messages = append(messages, "Running configuration updated")
	}
	for _, message := range messages {
		if err := s.event("CONFIG", message); err != nil {
			return fmt.Errorf("configuration changed but logging failed: %w", err)
		}
	}
	return s.autosaveUserWork(before, after)
}

// autosaveUserWork persists task changes and personal theme changes made by
// users, who cannot run write memory. Other unsaved running changes stay
// pending for an administrator.
func (s *Session) autosaveUserWork(before, after model.Config) error {
	if s.manualSave || s.principal == "" || s.store == nil || s.role() != model.PrivilegeUser {
		return nil
	}
	tasksChanged := !reflect.DeepEqual(before.Tasks, after.Tasks) || before.NextTaskID != after.NextTaskID
	themeChanged := false
	if old, now := auth.FindUser(before, s.principal), auth.FindUser(after, s.principal); old != nil && now != nil {
		themeChanged = old.Theme != now.Theme
	}
	if !tasksChanged && !themeChanged {
		return nil
	}
	if err := s.runtime.SaveUserWork(s.version, s.principal, s.store.Save); err != nil {
		return fmt.Errorf("changes applied but not saved: %w", err)
	}
	if err := s.event("SAVE", "User changes saved"); err != nil {
		return fmt.Errorf("changes saved but logging failed: %w", err)
	}
	return nil
}

func containsName(names []string, name string) bool {
	for _, value := range names {
		if strings.EqualFold(value, name) {
			return true
		}
	}
	return false
}
