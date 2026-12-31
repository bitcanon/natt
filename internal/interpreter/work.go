package interpreter

import (
	"fmt"
	"strings"

	"github.com/bitcanon/natt/internal/auth"
)

func (s *Session) useProject(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf(usageUseProject)
	}
	if _, err := resolve(args[0], []string{"project"}); err != nil {
		return err
	}
	cfg := s.runtime.Running()
	if s.projectAccess(cfg, args[1]) == auth.AccessNone {
		return fmt.Errorf("project %q not found", args[1])
	}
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
	if len(args) == 0 {
		return Result{}, fmt.Errorf(usageWorkShowTask)
	}
	if _, err := resolve(args[0], []string{"task"}); err != nil {
		return Result{}, err
	}
	cfg := s.visible(s.runtime.Running())
	if len(args) >= 2 && matchesKeyword(args[1], "status") {
		return showTasks(cfg, args[2:], s.name, s.principal)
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
	return showTask(*task), nil
}
