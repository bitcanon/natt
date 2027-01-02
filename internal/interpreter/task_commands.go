package interpreter

import (
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
)

func parseTaskID(value string) (int, error) {
	if value == "" || strings.Trim(value, "0123456789") != "" {
		return 0, fmt.Errorf("invalid task ID %q", value)
	}
	id, err := strconv.Atoi(value)
	if err != nil || id < 1 || id >= math.MaxInt {
		return 0, fmt.Errorf("invalid task ID %q", value)
	}
	return id, nil
}

func validTaskDate(value string) bool {
	date, err := time.Parse("2006-01-02", value)
	return err == nil && date.Format("2006-01-02") == value
}

// relativeDueDate converts "today", "tomorrow" and "in <n> day(s)/week(s)/
// month(s)/year(s)" into a YYYY-MM-DD date relative to now. Other values are
// returned unchanged.
func relativeDueDate(value string, now time.Time) (string, error) {
	words := strings.Fields(strings.ToLower(value))
	const layout = "2006-01-02"
	switch {
	case len(words) == 1 && words[0] == "today":
		return now.Format(layout), nil
	case len(words) == 1 && words[0] == "tomorrow":
		return now.AddDate(0, 0, 1).Format(layout), nil
	case len(words) == 2 && words[0] == "on":
		for day := time.Sunday; day <= time.Saturday; day++ {
			if strings.ToLower(day.String()) == words[1] {
				// Always the next occurrence: a matching weekday today means +7 days.
				ahead := (int(day)-int(now.Weekday())+6)%7 + 1
				return now.AddDate(0, 0, ahead).Format(layout), nil
			}
		}
		return "", fmt.Errorf("invalid due date %q; expected a weekday such as \"on friday\"", value)
	case len(words) == 3 && words[0] == "in":
		amount, err := strconv.Atoi(words[1])
		if err != nil || amount < 0 || strings.Trim(words[1], "0123456789") != "" {
			return "", fmt.Errorf("invalid due date %q; expected YYYY-MM-DD, today, tomorrow, or in <n> days/weeks/months/years", value)
		}
		switch strings.TrimSuffix(words[2], "s") {
		case "day":
			return now.AddDate(0, 0, amount).Format(layout), nil
		case "week":
			return now.AddDate(0, 0, 7*amount).Format(layout), nil
		case "month":
			return now.AddDate(0, amount, 0).Format(layout), nil
		case "year":
			return now.AddDate(amount, 0, 0).Format(layout), nil
		}
		return "", fmt.Errorf("invalid due date %q; expected YYYY-MM-DD, today, tomorrow, or in <n> days/weeks/months/years", value)
	}
	return value, nil
}

func validHTTPURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && parsed.Hostname() != "" &&
		(strings.EqualFold(parsed.Scheme, "http") || strings.EqualFold(parsed.Scheme, "https")) &&
		!strings.ContainsAny(value, " \t\r\n")
}

func noteNumber(value string) (int, error) {
	if value == "" || strings.Trim(value, "0123456789") != "" {
		return 0, fmt.Errorf("invalid note line %q", value)
	}
	number, err := strconv.Atoi(value)
	if err != nil || number < 1 {
		return 0, fmt.Errorf("invalid note line %q", value)
	}
	return number, nil
}

func isNoteNumber(value string) bool {
	digits := strings.TrimPrefix(strings.TrimPrefix(value, "-"), "+")
	return digits != "" && strings.Trim(digits, "0123456789") == ""
}

func findTask(cfg *model.Config, id int) *model.Task {
	for i := range cfg.Tasks {
		if cfg.Tasks[i].ID == id {
			return &cfg.Tasks[i]
		}
	}
	return nil
}

func hasDefaultProject(cfg model.Config) bool {
	for _, project := range cfg.Projects {
		if strings.EqualFold(project.Name, "default") {
			return true
		}
	}
	return false
}

func (s *Session) taskCommand(words []string) (Result, error) {
	if len(words) == 0 {
		if s.mode == workProjectMode {
			return Result{}, fmt.Errorf(usageWorkTask)
		}
		return Result{}, fmt.Errorf(usageTask)
	}
	if s.mode == configMode && matchesKeyword(words[0], "new") ||
		s.mode == workProjectMode && matchesKeyword(words[0], "add") {
		if len(words) < 2 || strings.TrimSpace(strings.Join(words[1:], " ")) == "" {
			if s.mode == workProjectMode {
				return Result{}, fmt.Errorf(usageWorkTaskAdd)
			}
			return Result{}, fmt.Errorf(usageTaskNew)
		}
		title := strings.Join(words[1:], " ")
		id := 0
		nextSavedID := s.runtime.Startup().NextTaskID
		err := s.runtime.Update(func(cfg *model.Config) error {
			if hasDefaultProject(*cfg) {
				return fmt.Errorf("rename the existing project %q before creating tasks", "default")
			}
			projectName := ""
			if s.mode == workProjectMode && !strings.EqualFold(s.name, "default") {
				for _, project := range cfg.Projects {
					if strings.EqualFold(project.Name, s.name) {
						projectName = project.Name
						break
					}
				}
				if projectName == "" {
					return fmt.Errorf("project %q not found", s.name)
				}
			}
			var err error
			id, err = s.appendTask(cfg, title, projectName, nextSavedID, nil)
			return err
		})
		if err != nil {
			return Result{}, err
		}
		s.taskID = id
		if s.mode == workProjectMode {
			s.mode = workTaskMode
		} else {
			s.mode = taskMode
		}
		return messageResult(fmt.Sprintf("Created task %d.\n", id), model.RoleMessageSuccess), nil
	}
	if len(words) != 1 {
		if s.mode == workProjectMode {
			return Result{}, fmt.Errorf(usageWorkTask)
		}
		return Result{}, fmt.Errorf(usageTask)
	}
	id, err := parseTaskID(words[0])
	if err != nil {
		return Result{}, err
	}
	cfg := s.runtime.Running()
	task := findTask(&cfg, id)
	if task != nil && s.projectAccess(cfg, task.Project) == auth.AccessNone {
		task = nil
	}
	if task == nil || s.mode == workProjectMode && !strings.EqualFold(taskProject(*task), s.name) {
		return Result{}, fmt.Errorf("task %d not found", id)
	}
	s.taskID = id
	if s.mode == workProjectMode {
		s.mode = workTaskMode
	} else {
		s.mode = taskMode
	}
	return Result{}, nil
}

// appendTask adds a pending task to cfg and returns its ID. projectName must
// be an existing project name, or empty for the implicit default project.
func (s *Session) appendTask(cfg *model.Config, title, projectName string, nextSavedID int, tags []string) (int, error) {
	id := max(cfg.NextTaskID, nextSavedID)
	if id == 0 {
		id = 1
	}
	if id < 1 || id >= math.MaxInt {
		return 0, fmt.Errorf("no task IDs remain")
	}
	if findTask(cfg, id) != nil {
		return 0, fmt.Errorf("next task ID %d is already in use", id)
	}
	if err := s.requireProjectWrite(*cfg, projectName); err != nil {
		return 0, err
	}
	cfg.NextTaskID = id + 1
	owner := ""
	if s.principal != "" {
		user := auth.FindUser(*cfg, s.principal)
		if user == nil {
			return 0, fmt.Errorf("%w: authenticated user is unavailable", errPermission)
		}
		owner = user.Name
	}
	cfg.Tasks = append(cfg.Tasks, model.Task{ID: id, Title: title, Owner: owner, Project: projectName, Tags: tags, Status: model.TaskPending, Priority: model.PriorityNormal})
	return id, nil
}

func (s *Session) configureTask(words []string) error {
	if err := s.requireTaskEdit(s.taskID); err != nil {
		return err
	}
	numberedNote := words[0] == "notes" && len(words) >= 3 && isNoteNumber(words[1])
	if len(words) < 2 || !numberedNote && strings.TrimSpace(strings.Join(words[1:], " ")) == "" {
		if words[0] == "tag" {
			return fmt.Errorf(usageTaskTags)
		}
		if words[0] == "notes" {
			return fmt.Errorf(usageNotes)
		}
		if words[0] == "completed-date" {
			return fmt.Errorf(usageCompletedDate)
		}
		return fmt.Errorf(usageValue, words[0])
	}
	if words[0] != "title" && words[0] != "notes" && words[0] != "tag" && words[0] != "due" && len(words) != 2 {
		if words[0] == "completed-date" {
			return fmt.Errorf(usageCompletedDate)
		}
		return fmt.Errorf(usageValue, words[0])
	}
	value := strings.Join(words[1:], " ")
	return s.runtime.Update(func(cfg *model.Config) error {
		task := findTask(cfg, s.taskID)
		if task == nil {
			return fmt.Errorf("task %d not found", s.taskID)
		}
		if err := s.authorizeTask(cfg, task, false); err != nil {
			return err
		}
		if err := s.requireProjectWrite(*cfg, task.Project); err != nil {
			return err
		}
		switch words[0] {
		case "assign", "owner":
			if words[0] == "owner" && s.principal != "" {
				user := auth.FindUser(*cfg, s.principal)
				if user == nil || user.Privilege != model.PrivilegeAdmin {
					return fmt.Errorf("%w: administrator privilege required", errPermission)
				}
			}
			name := value
			if user := auth.FindUser(*cfg, value); user != nil {
				name = user.Name
				if !s.loading && user.Privilege == model.PrivilegeReadOnly {
					return fmt.Errorf("user %q has read-only access and cannot work on tasks", user.Name)
				}
			} else if !s.loading {
				return fmt.Errorf("user %q not found", value)
			}
			if words[0] == "owner" {
				task.Owner = name
			} else {
				task.Assignee = name
			}
		case "title":
			task.Title = value
		case "notes":
			if !numberedNote {
				task.Notes = strings.Split(value, "\n")
				return nil
			}
			number, err := noteNumber(words[1])
			if err != nil {
				return err
			}
			line := strings.Join(words[2:], " ")
			if strings.Contains(line, "\n") {
				return fmt.Errorf("a numbered note must be a single line")
			}
			if number > len(task.Notes)+1 {
				return fmt.Errorf("note line %d is out of range; append at %d", number, len(task.Notes)+1)
			}
			if number == len(task.Notes)+1 {
				task.Notes = append(task.Notes, line)
			} else {
				task.Notes[number-1] = line
			}
		case "status":
			status, err := resolve(value, []string{"pending", "in-progress", "completed"})
			if err != nil {
				return fmt.Errorf("invalid task status %q; expected pending, in-progress, or completed", value)
			}
			if !s.loading && task.Status != model.TaskStatus(status) {
				if model.TaskStatus(status) == model.TaskCompleted {
					task.CompletedDate = time.Now().Format("2006-01-02")
				} else {
					task.CompletedDate = ""
				}
			}
			task.Status = model.TaskStatus(status)
		case "priority":
			priority, err := resolve(value, []string{"low", "normal", "high"})
			if err != nil {
				return fmt.Errorf("invalid priority %q; expected low, normal, or high", value)
			}
			task.Priority = model.TaskPriority(priority)
		case "due":
			due, err := relativeDueDate(value, time.Now())
			if err != nil {
				return err
			}
			if !validTaskDate(due) {
				return fmt.Errorf("invalid due date %q; expected YYYY-MM-DD", value)
			}
			task.Due = due
		case "completed-date":
			if !validTaskDate(value) {
				return fmt.Errorf("invalid completion date %q; expected YYYY-MM-DD", value)
			}
			if !s.loading && task.Status != model.TaskCompleted {
				return fmt.Errorf("completion date can only be set on a completed task")
			}
			task.CompletedDate = value
		case "url":
			if !validHTTPURL(value) {
				return fmt.Errorf("invalid URL %q; expected an HTTP or HTTPS URL", value)
			}
			task.URL = value
		case "ticket-id":
			task.TicketID = value
		case "project":
			if strings.EqualFold(value, "default") {
				task.Project = ""
				return nil
			}
			for _, project := range cfg.Projects {
				if strings.EqualFold(project.Name, value) {
					if err := s.requireProjectWrite(*cfg, project.Name); err != nil {
						return err
					}
					task.Project = project.Name
					return nil
				}
			}
			return fmt.Errorf("project %q not found", value)
		case "tag":
			for _, name := range words[1:] {
				if strings.TrimSpace(name) == "" {
					return fmt.Errorf(usageTaskTags)
				}
				found := false
				for _, tag := range cfg.Tags {
					if strings.EqualFold(tag.Name, name) {
						found = true
						assigned := false
						for _, existing := range task.Tags {
							if strings.EqualFold(existing, tag.Name) {
								assigned = true
								break
							}
						}
						if !assigned {
							task.Tags = append(task.Tags, tag.Name)
						}
						break
					}
				}
				if !found {
					return fmt.Errorf("tag %q not found", name)
				}
			}
		default:
			return fmt.Errorf("unknown task field %q", words[0])
		}
		return nil
	})
}

func (s *Session) removeTaskField(words []string) error {
	if err := s.requireTaskEdit(s.taskID); err != nil {
		return err
	}
	if len(words) == 0 {
		return fmt.Errorf(usageNoTaskField)
	}
	field, err := resolve(words[0], []string{"project", "tag", "priority", "due", "url", "ticket-id", "notes", "assign"})
	if err != nil {
		return err
	}
	if (field == "tag" && len(words) != 2) || (field == "notes" && len(words) > 2) || (field != "tag" && field != "notes" && len(words) != 1) {
		return fmt.Errorf(usageNoTaskField)
	}
	return s.runtime.Update(func(cfg *model.Config) error {
		task := findTask(cfg, s.taskID)
		if task == nil {
			return fmt.Errorf("task %d not found", s.taskID)
		}
		if err := s.authorizeTask(cfg, task, false); err != nil {
			return err
		}
		if err := s.requireProjectWrite(*cfg, task.Project); err != nil {
			return err
		}
		switch field {
		case "assign":
			task.Assignee = ""
		case "project":
			task.Project = ""
		case "priority":
			task.Priority = model.PriorityNormal
		case "due":
			task.Due = ""
		case "url":
			task.URL = ""
		case "ticket-id":
			task.TicketID = ""
		case "notes":
			if len(words) == 1 {
				task.Notes = nil
				return nil
			}
			number, err := noteNumber(words[1])
			if err != nil {
				return err
			}
			if number > len(task.Notes) {
				return fmt.Errorf("note line %d not found", number)
			}
			task.Notes = append(task.Notes[:number-1], task.Notes[number:]...)
		case "tag":
			for i, tag := range task.Tags {
				if strings.EqualFold(tag, words[1]) {
					task.Tags = append(task.Tags[:i], task.Tags[i+1:]...)
					return nil
				}
			}
			return fmt.Errorf("task %d does not have tag %q", task.ID, words[1])
		}
		return nil
	})
}

// SetTaskNotes replaces the current task's notes after multiline input.
func (s *Session) SetTaskNotes(lines []string) (resultErr error) {
	defer s.runtime.LockCommands()()
	defer func() { s.logDenied(resultErr) }()
	if s.mode != taskMode && s.mode != workTaskMode || !s.canWorkOnTasks() {
		return fmt.Errorf("%w", errPermission)
	}
	if err := s.requireTaskEdit(s.taskID); err != nil {
		return err
	}
	for _, line := range lines {
		if strings.Contains(line, "\n") {
			return fmt.Errorf("a note line cannot contain a newline")
		}
	}
	before := s.runtime.Running()
	if err := s.runtime.Update(func(cfg *model.Config) error {
		task := findTask(cfg, s.taskID)
		if task == nil {
			return fmt.Errorf("task %d not found", s.taskID)
		}
		if err := s.authorizeTask(cfg, task, false); err != nil {
			return err
		}
		if err := s.requireProjectWrite(*cfg, task.Project); err != nil {
			return err
		}
		task.Notes = append([]string(nil), lines...)
		return nil
	}); err != nil {
		return err
	}
	return s.changed(before, "")
}

func (s *Session) requestDeleteTask(words []string) (Result, error) {
	if len(words) != 1 {
		return Result{}, fmt.Errorf(usageNoTask)
	}
	id, err := parseTaskID(words[0])
	if err != nil {
		return Result{}, err
	}
	if err := s.requireUnlocked(taskResource(id), fmt.Sprintf("task %d", id)); err != nil {
		return Result{}, err
	}
	cfg := s.runtime.Running()
	task := findTask(&cfg, id)
	if task == nil {
		return Result{}, fmt.Errorf("task %d not found", id)
	}
	if err := s.authorizeTask(&cfg, task, true); err != nil {
		return Result{}, err
	}
	if err := s.requireProjectWrite(cfg, task.Project); err != nil {
		return Result{}, err
	}
	return Result{ConfirmDeleteTask: id}, nil
}

// ConfirmDeleteTask deletes a task after the caller has confirmed.
func (s *Session) ConfirmDeleteTask(id int) (result Result, resultErr error) {
	defer s.runtime.LockCommands()()
	before := s.runtime.Running()
	defer func() {
		if resultErr == nil {
			resultErr = s.changed(before, "")
		}
		s.logDenied(resultErr)
	}()
	if !s.canWorkOnTasks() {
		return Result{}, fmt.Errorf("%w", errPermission)
	}
	if s.mode != configMode {
		return Result{}, fmt.Errorf("tasks can only be deleted in configuration mode")
	}
	if err := s.requireUnlocked(taskResource(id), fmt.Sprintf("task %d", id)); err != nil {
		return Result{}, err
	}
	err := s.runtime.Update(func(cfg *model.Config) error {
		for i := range cfg.Tasks {
			if cfg.Tasks[i].ID == id {
				if err := s.authorizeTask(cfg, &cfg.Tasks[i], true); err != nil {
					return err
				}
				if err := s.requireProjectWrite(*cfg, cfg.Tasks[i].Project); err != nil {
					return err
				}
				cfg.Tasks = append(cfg.Tasks[:i], cfg.Tasks[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("task %d not found", id)
	})
	if err != nil {
		return Result{}, err
	}
	return messageResult(fmt.Sprintf("Task %d deleted.\n", id), model.RoleMessageSuccess), nil
}
