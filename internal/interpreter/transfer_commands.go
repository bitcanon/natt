package interpreter

import (
	"fmt"
	"math"
	"strings"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	"github.com/bitcanon/natt/internal/transfer"
)

const (
	usageExport = "usage: export tasks json|csv|markdown [<name>]"
	usageImport = "usage: import tasks json|csv|markdown <name>"
)

// ExportStore reads and writes task exchange files in flash:export/.
type ExportStore interface {
	ExportExists(string) (bool, error)
	WriteExport(name string, data []byte, overwrite bool) error
	ReadExport(string) ([]byte, error)
}

var transferFormatChoices = []Completion{
	{"json", "JSON array of tasks"},
	{"csv", "Comma-separated values"},
	{"markdown", "Markdown table"},
}

func parseTransfer(usage string, args []string, minArgs, maxArgs int) (transfer.Format, string, error) {
	if len(args) < minArgs || len(args) > maxArgs {
		return "", "", fmt.Errorf("%s", usage)
	}
	if _, err := resolve(args[0], []string{"tasks"}); err != nil {
		return "", "", fmt.Errorf("%s", usage)
	}
	word, err := resolve(args[1], []string{"json", "csv", "markdown"})
	if err != nil {
		return "", "", fmt.Errorf("%s", usage)
	}
	format := transfer.Format(word)
	if len(args) == 2 {
		return format, "", nil
	}
	name := args[2]
	if strings.HasPrefix(strings.ToLower(name), "flash:export/") {
		name = name[len("flash:export/"):]
	}
	if name == "" || len(name) > 200 || name[0] == '.' || name[0] == '-' ||
		strings.Trim(name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.") != "" {
		return "", "", fmt.Errorf("invalid export filename %q", name)
	}
	if !strings.Contains(name, ".") {
		name += format.Extension()
	}
	return format, name, nil
}

func (s *Session) exportStore() (ExportStore, error) {
	store, ok := s.flash.(ExportStore)
	if !ok || s.flash == nil {
		return nil, fmt.Errorf("flash storage is unavailable")
	}
	return store, nil
}

func (s *Session) exportTasks(args []string) (Result, error) {
	format, name, err := parseTransfer(usageExport, args, 2, 3)
	if err != nil {
		return Result{}, err
	}
	data, err := transfer.Encode(format, s.runtime.Running().Tasks)
	if err != nil {
		return Result{}, err
	}
	if name == "" {
		result := configResult(string(data), nil)
		result.PageOutput = true
		return result, nil
	}
	store, err := s.exportStore()
	if err != nil {
		return Result{}, err
	}
	exists, err := store.ExportExists(name)
	if err != nil {
		return Result{}, err
	}
	if exists {
		return Result{}, fmt.Errorf("flash:export/%s already exists; choose another name", name)
	}
	if err := store.WriteExport(name, data, false); err != nil {
		return Result{}, err
	}
	return messageResult(fmt.Sprintf("Exported %d tasks to flash:export/%s.\n", len(s.runtime.Running().Tasks), name), model.RoleMessageSuccess), nil
}

func (s *Session) importTasks(args []string) (Result, error) {
	format, name, err := parseTransfer(usageImport, args, 3, 3)
	if err != nil {
		return Result{}, err
	}
	store, err := s.exportStore()
	if err != nil {
		return Result{}, err
	}
	data, err := store.ReadExport(name)
	if err != nil {
		return Result{}, err
	}
	tasks, err := transfer.Decode(format, data)
	if err != nil {
		return Result{}, err
	}
	nextSavedID := s.runtime.Startup().NextTaskID
	err = s.runtime.Update(func(cfg *model.Config) error {
		if hasDefaultProject(*cfg) {
			return fmt.Errorf("rename the existing project %q before importing tasks", "default")
		}
		id := max(cfg.NextTaskID, nextSavedID, 1)
		for i, task := range tasks {
			imported, err := validateImportedTask(*cfg, task)
			if err != nil {
				return fmt.Errorf("task %d in file: %w", i+1, err)
			}
			if id >= math.MaxInt32 || findTask(cfg, id) != nil {
				return fmt.Errorf("no task IDs remain")
			}
			imported.ID = id
			id++
			cfg.Tasks = append(cfg.Tasks, imported)
		}
		cfg.NextTaskID = id
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	return messageResult(fmt.Sprintf("Imported %d tasks. IDs were reassigned.\n", len(tasks)), model.RoleMessageSuccess), nil
}

func validateImportedTask(cfg model.Config, task model.Task) (model.Task, error) {
	task.Title = strings.TrimSpace(task.Title)
	if task.Title == "" {
		return task, fmt.Errorf("title is required")
	}
	if task.Status == "" {
		task.Status = model.TaskPending
	}
	switch task.Status {
	case model.TaskPending, model.TaskInProgress, model.TaskCompleted:
	default:
		return task, fmt.Errorf("invalid status %q", task.Status)
	}
	if task.Priority == "" {
		task.Priority = model.PriorityNormal
	}
	switch task.Priority {
	case model.PriorityLow, model.PriorityNormal, model.PriorityHigh:
	default:
		return task, fmt.Errorf("invalid priority %q", task.Priority)
	}
	for _, date := range []string{task.Due, task.CompletedDate} {
		if date != "" && !validTaskDate(date) {
			return task, fmt.Errorf("invalid date %q; expected YYYY-MM-DD", date)
		}
	}
	if task.URL != "" && !validHTTPURL(task.URL) {
		return task, fmt.Errorf("invalid URL %q; expected an HTTP or HTTPS URL", task.URL)
	}
	if task.Project != "" {
		found := false
		for _, project := range cfg.Projects {
			if strings.EqualFold(project.Name, task.Project) {
				task.Project, found = project.Name, true
				break
			}
		}
		if !found {
			return task, fmt.Errorf("project %q not found", task.Project)
		}
	}
	for i, tag := range task.Tags {
		found := false
		for _, existing := range cfg.Tags {
			if strings.EqualFold(existing.Name, tag) {
				task.Tags[i], found = existing.Name, true
				break
			}
		}
		if !found {
			return task, fmt.Errorf("tag %q not found", tag)
		}
	}
	for _, user := range []*string{&task.Owner, &task.Assignee} {
		if *user == "" {
			continue
		}
		found := auth.FindUser(cfg, *user)
		if found == nil {
			return task, fmt.Errorf("user %q not found", *user)
		}
		*user = found.Name
	}
	return task, nil
}
