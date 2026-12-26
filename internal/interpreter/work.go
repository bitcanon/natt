package interpreter

import (
	"fmt"
	"strings"
)

func (s *Session) workProject(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf(usageWorkProject)
	}
	if _, err := resolve(args[0], []string{"project"}); err != nil {
		return err
	}
	cfg := s.runtime.Running()
	if strings.EqualFold(args[1], "default") {
		if hasDefaultProject(cfg) {
			return fmt.Errorf("rename the existing project %q before working with default tasks", "default")
		}
		s.name, s.mode = "default", workProjectMode
		return nil
	}
	for _, project := range cfg.Projects {
		if strings.EqualFold(project.Name, args[1]) {
			s.name, s.mode = project.Name, workProjectMode
			return nil
		}
	}
	return fmt.Errorf("project %q not found", args[1])
}

func (s *Session) showWorkProject(args []string) (Result, error) {
	if len(args) < 2 {
		return Result{}, fmt.Errorf(usageWorkShowTask)
	}
	if _, err := resolve(args[0], []string{"task"}); err != nil {
		return Result{}, err
	}
	cfg := s.runtime.Running()
	if _, err := resolve(args[1], []string{"brief"}); err == nil {
		if len(args) > 3 {
			return Result{}, fmt.Errorf(usageWorkShowTask)
		}
		var filters []string
		if len(args) == 3 {
			filter, err := resolve(args[2], []string{"all", "pending", "in-progress", "completed"})
			if err != nil {
				return Result{}, fmt.Errorf("invalid task status %q", args[2])
			}
			filters = []string{filter}
		}
		return showTasks(cfg, filters, s.name)
	}
	if len(args) != 2 {
		return Result{}, fmt.Errorf(usageWorkShowTask)
	}
	id, err := parseTaskID(args[1])
	if err != nil {
		return Result{}, err
	}
	task := findTask(&cfg, id)
	if task == nil || !strings.EqualFold(taskProject(*task), s.name) {
		return Result{}, fmt.Errorf("task %d not found", id)
	}
	return Result{Output: showTask(*task)}, nil
}
