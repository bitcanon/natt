package interpreter

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/bitcanon/natt/internal/model"
)

func (s *Session) show(args []string) (Result, error) {
	if len(args) == 0 {
		return Result{Output: showHelp}, nil
	}
	command, err := resolve(args[0], []string{"version", "status", "project", "tag", "tasks", "task", "running-config", "startup-config"})
	if err != nil {
		return Result{}, err
	}
	cfg := s.runtime.Running()
	switch command {
	case "task":
		if len(args) != 2 {
			return Result{}, fmt.Errorf(usageShowTask)
		}
		id, err := parseTaskID(args[1])
		if err != nil {
			return Result{}, err
		}
		task := findTask(&cfg, id)
		if task == nil {
			return Result{}, fmt.Errorf("task %d not found", id)
		}
		return Result{Output: showTask(*task)}, nil
	case "tasks":
		return showTasks(cfg, args[1:], "")
	case "project", "tag":
		if len(args) < 2 {
			return Result{}, fmt.Errorf(usageShowName, command)
		}
		// Exact resource names take precedence over abbreviations of "brief".
		brief := strings.EqualFold(args[1], "brief")
		if command == "project" {
			for _, project := range cfg.Projects {
				if !brief && strings.EqualFold(project.Name, args[1]) {
					if len(args) != 2 {
						return Result{}, fmt.Errorf(usageShowName, command)
					}
					return Result{Output: fmt.Sprintf("Project: %s\n\nDescription: %s\nStatus:      %s\nColor:       %s\n", project.Name, project.Description, project.Status, project.Color)}, nil
				}
			}
		} else {
			for _, tag := range cfg.Tags {
				if !brief && strings.EqualFold(tag.Name, args[1]) {
					if len(args) != 2 {
						return Result{}, fmt.Errorf(usageShowName, command)
					}
					return Result{Output: fmt.Sprintf("Tag: %s\n\nDescription: %s\n", tag.Name, tag.Description)}, nil
				}
			}
		}
		if _, err := resolve(args[1], []string{"brief"}); err == nil {
			if command == "tag" {
				if len(args) != 2 {
					return Result{}, fmt.Errorf(usageShowTags)
				}
				return Result{Output: showTags(cfg.Tags)}, nil
			}
			if len(args) > 3 {
				return Result{}, fmt.Errorf(usageShowProjects)
			}
			filter := ""
			if len(args) == 3 {
				filter, err = resolve(args[2], []string{"active", "completed", "archived"})
				if err != nil {
					return Result{}, fmt.Errorf("invalid project status %q", args[2])
				}
			}
			return Result{Output: showProjects(cfg.Projects, filter)}, nil
		}
		if len(args) != 2 {
			return Result{}, fmt.Errorf(usageShowName, command)
		}
		return Result{}, fmt.Errorf("%s %q not found", command, args[1])
	default:
		if len(args) != 1 {
			return Result{}, fmt.Errorf("unexpected arguments to show %s", command)
		}
	}
	switch command {
	case "running-config":
		return Result{Output: s.displayConfig(cfg)}, nil
	case "startup-config":
		return Result{Output: s.displayConfig(s.runtime.Startup())}, nil
	case "version":
		return Result{Output: "natt " + s.version + "\n"}, nil
	case "status":
		state := "saved"
		if s.runtime.Dirty() {
			state = "unsaved changes"
		}
		return Result{Output: fmt.Sprintf("Hostname: %s\nConfiguration: %s\nProjects: %d\nTags: %d\n", cfg.Hostname, state, len(cfg.Projects), len(cfg.Tags))}, nil
	}
	return Result{}, fmt.Errorf("unknown show command %q", command)
}

func (s *Session) displayConfig(cfg model.Config) string {
	if cfg.Version == "" {
		cfg.Version = s.version
	}
	body := Format(cfg)
	return fmt.Sprintf("Building configuration...\nCurrent configuration : %d bytes\n%s", len(body), body)
}

func showProjects(projects []model.Project, filter string) string {
	var rows [][]string
	for _, p := range projects {
		if filter == "" || string(p.Status) == filter {
			rows = append(rows, []string{p.Name, string(p.Status), p.Description})
		}
	}
	columns := []tableColumn{{"NAME", 9}, {"STATUS", 8}, {"DESCRIPTION", 26}}
	return fmt.Sprintf("%s\nTotal: %d projects\n", formatTable(columns, rows), len(rows))
}

func showTags(tags []model.Tag) string {
	var rows [][]string
	for _, tag := range tags {
		rows = append(rows, []string{tag.Name, tag.Description})
	}
	columns := []tableColumn{{"NAME", 9}, {"DESCRIPTION", 26}}
	return fmt.Sprintf("%s\nTotal: %d tags\n", formatTable(columns, rows), len(rows))
}

type tableColumn struct {
	name     string
	minWidth int
}

// formatTable renders the default style for tabular output.
func formatTable(columns []tableColumn, rows [][]string) string {
	widths := make([]int, len(columns))
	headers := make([]string, len(columns))
	separators := make([]string, len(columns))
	for i, column := range columns {
		widths[i] = max(column.minWidth, lipgloss.Width(column.name))
		headers[i] = column.name
	}
	for _, row := range rows {
		for i, value := range row {
			widths[i] = max(widths[i], lipgloss.Width(value))
		}
	}
	for i, width := range widths {
		separators[i] = strings.Repeat("-", width)
	}

	var out strings.Builder
	writeRow := func(values []string) {
		last := len(values) - 1
		for last > 0 && values[last] == "" {
			last--
		}
		for i := 0; i <= last; i++ {
			if i > 0 {
				out.WriteByte(' ')
			}
			out.WriteString(values[i])
			if i < last {
				out.WriteString(strings.Repeat(" ", widths[i]-lipgloss.Width(values[i])))
			}
		}
		out.WriteByte('\n')
	}
	writeRow(headers)
	writeRow(separators)
	for _, row := range rows {
		writeRow(row)
	}
	return out.String()
}
