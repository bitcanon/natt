package interpreter

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
)

// ProjectDeleteConfirmation describes a pending project and task deletion.
type ProjectDeleteConfirmation struct {
	Prompt  string
	name    string
	taskIDs []int
}

func projectTaskIDs(cfg model.Config, name string) []int {
	var ids []int
	for _, task := range cfg.Tasks {
		if strings.EqualFold(task.Project, name) {
			ids = append(ids, task.ID)
		}
	}
	return ids
}

func (s *Session) requestDeleteProject(words []string) (Result, error) {
	if len(words) != 1 {
		return Result{}, fmt.Errorf(usageNoResource)
	}
	if err := s.requireUnlocked(projectResource(words[0]), fmt.Sprintf("project %q", words[0])); err != nil {
		return Result{}, err
	}
	cfg := s.runtime.Running()
	for _, project := range cfg.Projects {
		if !strings.EqualFold(project.Name, words[0]) {
			continue
		}
		ids := projectTaskIDs(cfg, project.Name)
		for _, id := range ids {
			if err := s.requireUnlocked(taskResource(id), fmt.Sprintf("task %d", id)); err != nil {
				return Result{}, err
			}
		}
		if len(ids) == 0 {
			return Result{}, s.remove([]string{"project", project.Name})
		}
		var numbers []string
		for _, id := range ids {
			numbers = append(numbers, strconv.Itoa(id))
		}
		taskWord := "tasks"
		if len(ids) == 1 {
			taskWord = "task"
		}
		warning := messageResult(fmt.Sprintf("%% project %q is referenced by %s %s\n", project.Name, taskWord, strings.Join(numbers, ", ")), model.RoleMessageWarning)
		warning.ConfirmDeleteProject = &ProjectDeleteConfirmation{
			Prompt:  fmt.Sprintf("Delete project %q and %d associated %s? [y/N] ", project.Name, len(ids), taskWord),
			name:    project.Name,
			taskIDs: ids,
		}
		return warning, nil
	}
	return Result{}, fmt.Errorf("project %q not found", words[0])
}

// ConfirmDeleteProject deletes a project and its listed tasks after confirmation.
func (s *Session) ConfirmDeleteProject(confirmation *ProjectDeleteConfirmation) (result Result, resultErr error) {
	defer s.runtime.LockCommands()()
	before := s.runtime.Running()
	defer func() {
		if resultErr == nil {
			resultErr = s.changed(before, "")
		}
		s.logDenied(resultErr)
	}()
	if s.readOnly() {
		return Result{}, fmt.Errorf("%w", errPermission)
	}
	if s.mode != configMode {
		return Result{}, fmt.Errorf("projects can only be deleted in configuration mode")
	}
	if confirmation == nil {
		return Result{}, fmt.Errorf("project deletion confirmation is unavailable")
	}
	if err := s.requireUnlocked(projectResource(confirmation.name), fmt.Sprintf("project %q", confirmation.name)); err != nil {
		return Result{}, err
	}
	for _, id := range confirmation.taskIDs {
		if err := s.requireUnlocked(taskResource(id), fmt.Sprintf("task %d", id)); err != nil {
			return Result{}, err
		}
	}
	err := s.runtime.Update(func(cfg *model.Config) error {
		for i, project := range cfg.Projects {
			if !strings.EqualFold(project.Name, confirmation.name) {
				continue
			}
			if !slices.Equal(projectTaskIDs(*cfg, project.Name), confirmation.taskIDs) {
				return fmt.Errorf("tasks for project %q changed; repeat the deletion", project.Name)
			}
			cfg.Projects = append(cfg.Projects[:i], cfg.Projects[i+1:]...)
			cfg.Tasks = slices.DeleteFunc(cfg.Tasks, func(task model.Task) bool {
				return strings.EqualFold(task.Project, project.Name)
			})
			return nil
		}
		return fmt.Errorf("project %q not found", confirmation.name)
	})
	if err != nil {
		return Result{}, err
	}
	taskWord := "tasks"
	if len(confirmation.taskIDs) == 1 {
		taskWord = "task"
	}
	return messageResult(fmt.Sprintf("Project %q and %d %s deleted.\n", confirmation.name, len(confirmation.taskIDs), taskWord), model.RoleMessageSuccess), nil
}

func (s *Session) configure(words []string) error {
	if words[0] == "no" {
		if s.mode == notifyMode {
			return s.removeNotify(words[1:])
		}
		if s.mode == smtpMode {
			return s.removeNotify(append([]string{"smtp"}, words[1:]...))
		}
		return s.remove(words[1:])
	}
	if s.mode == notifyMode {
		return s.configureNotify(words)
	}
	if s.mode == smtpMode {
		return s.configureNotify(append([]string{"smtp"}, words...))
	}
	if s.mode == taskMode || s.mode == workTaskMode {
		return s.configureTask(words)
	}
	if s.mode == userMode {
		return s.configureUser(words)
	}
	if s.mode == aclMode {
		return s.configureACL(words)
	}
	if s.mode == configMode {
		if words[0] == "infobar" {
			return s.configureInfobar(words[1:], s.principal)
		}
		if words[0] == "notify" {
			return s.configureNotify(words[1:])
		}
		if len(words) != 2 || strings.TrimSpace(words[1]) == "" {
			return fmt.Errorf(usageName, words[0])
		}
		name := words[1]
		switch words[0] {
		case "user":
			if err := validUserName(name); err != nil {
				return err
			}
			restricted := s.readOnly()
			err := s.runtime.Update(func(c *model.Config) error {
				if user := auth.FindUser(*c, name); user != nil {
					if restricted && !strings.EqualFold(user.Name, s.principal) {
						return fmt.Errorf("%w: you can only edit your own user", errPermission)
					}
					name = user.Name
				} else if restricted {
					return fmt.Errorf("%w: administrator privilege required", errPermission)
				} else {
					privilege := model.PrivilegeUser
					if s.loading {
						// Older configuration files may omit the privilege.
						privilege = model.PrivilegeReadOnly
					}
					c.Users = append(c.Users, model.User{Name: name, Privilege: privilege})
				}
				return nil
			})
			if err == nil {
				s.name, s.mode = name, userMode
			}
			return err
		case "access-list":
			return s.configureAccessList(name)
		case "hostname":
			for _, r := range name {
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.' {
					return fmt.Errorf("hostname may contain only letters, digits, '.', '_' and '-'")
				}
			}
			return s.runtime.Update(func(c *model.Config) error { c.Hostname = name; return nil })
		case "project":
			err := s.runtime.Update(func(c *model.Config) error {
				for _, project := range c.Projects {
					if strings.EqualFold(project.Name, name) {
						name = project.Name
						return nil
					}
				}
				if strings.EqualFold(name, "default") && !s.loading {
					return fmt.Errorf("project name %q is reserved for unassigned tasks", name)
				}
				if strings.EqualFold(name, model.AnyProject) && !s.loading {
					return fmt.Errorf("project name %q is reserved for access lists", name)
				}
				c.Projects = append(c.Projects, model.Project{Name: name, Status: model.ProjectActive})
				return nil
			})
			if err == nil {
				s.name, s.mode = name, projectMode
			}
			return err
		case "tag":
			err := s.runtime.Update(func(c *model.Config) error {
				for _, tag := range c.Tags {
					if strings.EqualFold(tag.Name, name) {
						name = tag.Name
						return nil
					}
				}
				c.Tags = append(c.Tags, model.Tag{Name: name})
				return nil
			})
			if err == nil {
				s.name, s.mode = name, tagMode
			}
			return err
		}
	}
	if len(words) < 2 || strings.TrimSpace(strings.Join(words[1:], " ")) == "" {
		return fmt.Errorf(usageValue, words[0])
	}
	value := strings.Join(words[1:], " ")
	if words[0] != "description" && words[0] != "due" && len(words) != 2 {
		return fmt.Errorf(usageValue, words[0])
	}
	return s.setField(words[0], value)
}

func (s *Session) setField(field, value string) error {
	change := func() error {
		return s.runtime.Update(func(c *model.Config) error {
			if s.mode == projectMode || s.mode == workProjectMode {
				for i := range c.Projects {
					p := &c.Projects[i]
					if strings.EqualFold(p.Name, s.name) {
						switch field {
						case "description":
							p.Description = value
						case "color":
							p.Color = value
						case "owner":
							if value != "" {
								user := auth.FindUser(*c, value)
								if user == nil && !s.loading {
									return fmt.Errorf("user %q not found", value)
								}
								if user != nil {
									if !s.loading && user.Privilege == model.PrivilegeReadOnly {
										return fmt.Errorf("user %q has read-only access and cannot own projects", user.Name)
									}
									value = user.Name
								}
							}
							p.Owner = value
						case "priority":
							if value == "" {
								p.Priority = ""
								break
							}
							priority, err := resolve(value, []string{"low", "normal", "high"})
							if err != nil {
								return fmt.Errorf("invalid priority %q; expected low, normal, or high", value)
							}
							p.Priority = model.TaskPriority(priority)
						case "due":
							due, err := relativeDueDate(value, time.Now())
							if err != nil {
								return err
							}
							if due != "" && !validTaskDate(due) {
								return fmt.Errorf("invalid due date %q; expected YYYY-MM-DD", value)
							}
							value = due
							p.Due = value
						case "url":
							if value != "" && !validHTTPURL(value) {
								return fmt.Errorf("invalid URL %q; expected an HTTP or HTTPS URL", value)
							}
							p.URL = value
						case "status":
							status, err := resolve(value, []string{"active", "completed", "archived"})
							if err != nil {
								return fmt.Errorf("invalid status %q; expected active, completed, or archived", value)
							}
							p.Status = model.ProjectStatus(status)
						default:
							return fmt.Errorf("unknown project field %q", field)
						}
						return nil
					}
				}
			} else if s.mode == tagMode {
				for i := range c.Tags {
					if strings.EqualFold(c.Tags[i].Name, s.name) {
						if field != "description" {
							return fmt.Errorf("unknown tag field %q", field)
						}
						c.Tags[i].Description = value
						return nil
					}
				}
			}
			return fmt.Errorf("selected resource %q does not exist", s.name)
		})
	}
	if s.mode == projectMode || s.mode == workProjectMode {
		return s.withProjectEdit(change)
	}
	return change()
}

func (s *Session) remove(words []string) error {
	if s.mode == taskMode || s.mode == workTaskMode {
		return s.removeTaskField(words)
	}
	if len(words) == 0 {
		return fmt.Errorf(usageNoSetting)
	}
	if s.mode == userMode {
		return s.removeUserField(words)
	}
	if s.mode == aclMode {
		return s.removeACLEntry(words)
	}
	if s.mode == configMode {
		if len(words) != 2 {
			return fmt.Errorf(usageNoResource)
		}
		kind, err := resolve(words[0], []string{"project", "tag", "user", "access-list"})
		if err != nil {
			return err
		}
		name := words[1]
		if kind == "access-list" {
			return s.removeAccessList(name)
		}
		if kind == "user" {
			return s.updateUsers(func(cfg *model.Config) error {
				for i, user := range cfg.Users {
					if strings.EqualFold(user.Name, name) {
						for _, task := range cfg.Tasks {
							if strings.EqualFold(task.Owner, user.Name) || strings.EqualFold(task.Assignee, user.Name) {
								return fmt.Errorf("user %q owns or is assigned task %d; reassign it first", user.Name, task.ID)
							}
						}
						for _, project := range cfg.Projects {
							if strings.EqualFold(project.Owner, user.Name) {
								return fmt.Errorf("user %q owns project %q; reassign it first", user.Name, project.Name)
							}
						}
						cfg.Users = append(cfg.Users[:i], cfg.Users[i+1:]...)
						return nil
					}
				}
				return fmt.Errorf("user %q not found", name)
			})
		}
		return s.runtime.Update(func(c *model.Config) error {
			if kind == "project" {
				for i, project := range c.Projects {
					if strings.EqualFold(project.Name, name) {
						for _, task := range c.Tasks {
							if strings.EqualFold(task.Project, project.Name) {
								return fmt.Errorf("project %q is referenced by task %d", project.Name, task.ID)
							}
						}
						c.Projects = append(c.Projects[:i], c.Projects[i+1:]...)
						return nil
					}
				}
			} else {
				for i, tag := range c.Tags {
					if strings.EqualFold(tag.Name, name) {
						for _, task := range c.Tasks {
							for _, assigned := range task.Tags {
								if strings.EqualFold(assigned, tag.Name) {
									return fmt.Errorf("tag %q is referenced by task %d", tag.Name, task.ID)
								}
							}
						}
						c.Tags = append(c.Tags[:i], c.Tags[i+1:]...)
						return nil
					}
				}
			}
			return fmt.Errorf("%s %q not found", kind, name)
		})
	}
	choices := []string{"description"}
	if s.mode == projectMode || s.mode == workProjectMode {
		choices = append(choices, "color", "owner", "priority", "due", "url")
	}
	if len(words) != 1 {
		return fmt.Errorf(usageNoSetting)
	}
	field, err := resolve(words[0], choices)
	if err != nil {
		return err
	}
	return s.setField(field, "")
}

func (s *Session) renameProject(words []string) error {
	if s.mode != configMode || len(words) != 3 {
		return fmt.Errorf(usageRenameProject)
	}
	if _, err := resolve(words[0], []string{"project"}); err != nil {
		return err
	}
	old, name := words[1], words[2]
	if err := s.requireUnlocked(projectResource(old), fmt.Sprintf("project %q", old)); err != nil {
		return err
	}
	for _, id := range projectTaskIDs(s.runtime.Running(), old) {
		if err := s.requireUnlocked(taskResource(id), fmt.Sprintf("task %d", id)); err != nil {
			return err
		}
	}
	if strings.TrimSpace(name) == "" || strings.EqualFold(name, "default") || strings.EqualFold(name, model.AnyProject) {
		return fmt.Errorf("invalid or reserved project name %q", name)
	}
	return s.runtime.Update(func(cfg *model.Config) error {
		index := -1
		for i, project := range cfg.Projects {
			if strings.EqualFold(project.Name, old) {
				index = i
			} else if strings.EqualFold(project.Name, name) {
				return fmt.Errorf("project %q already exists", name)
			}
		}
		if index < 0 {
			return fmt.Errorf("project %q not found", old)
		}
		old = cfg.Projects[index].Name
		cfg.Projects[index].Name = name
		for i := range cfg.Tasks {
			if strings.EqualFold(cfg.Tasks[i].Project, old) {
				cfg.Tasks[i].Project = name
			}
		}
		for i := range cfg.AccessLists {
			for j := range cfg.AccessLists[i].Entries {
				if strings.EqualFold(cfg.AccessLists[i].Entries[j].Project, old) {
					cfg.AccessLists[i].Entries[j].Project = name
				}
			}
		}
		return nil
	})
}
