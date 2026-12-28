package interpreter

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/bitcanon/natt/internal/model"
)

func taskProject(task model.Task) string {
	if task.Project == "" {
		return "default"
	}
	return task.Project
}

func showTask(task model.Task) string {
	due, notes, tags := task.Due, task.Notes, strings.Join(task.Tags, ", ")
	if due == "" {
		due = "-"
	}
	if notes == "" {
		notes = "-"
	}
	if tags == "" {
		tags = "-"
	}
	return fmt.Sprintf("Task: %d\n\nTitle:    %s\nStatus:   %s\nPriority: %s\nProject:  %s\nDue:      %s\nTags:     %s\nNotes:    %s\n",
		task.ID, task.Title, task.Status, task.Priority, taskProject(task), due, tags, notes)
}

func showTasks(cfg model.Config, args []string, projectScope string) (Result, error) {
	filter, value := "", ""
	if len(args) > 0 {
		var err error
		filter, err = resolve(args[0], []string{"all", "pending", "in-progress", "completed", "project", "tag"})
		if err != nil {
			return Result{}, err
		}
		if filter == "project" || filter == "tag" {
			if len(args) != 2 {
				return Result{}, fmt.Errorf(usageShowTaskStatus)
			}
			value = args[1]
			found := filter == "project" && strings.EqualFold(value, "default")
			if filter == "project" {
				for _, project := range cfg.Projects {
					found = found || strings.EqualFold(project.Name, value)
				}
			} else {
				for _, tag := range cfg.Tags {
					found = found || strings.EqualFold(tag.Name, value)
				}
			}
			if !found {
				return Result{}, fmt.Errorf("%s %q not found", filter, value)
			}
		} else if len(args) != 1 {
			return Result{}, fmt.Errorf(usageShowTaskStatus)
		}
	}

	var rows [][]string
	for _, task := range cfg.Tasks {
		if projectScope != "" && !strings.EqualFold(taskProject(task), projectScope) {
			continue
		}
		if filter != "all" && filter != "completed" && task.Status == model.TaskCompleted {
			continue
		}
		switch filter {
		case "pending", "in-progress", "completed":
			if string(task.Status) != filter {
				continue
			}
		case "project":
			if !strings.EqualFold(taskProject(task), value) {
				continue
			}
		case "tag":
			found := false
			for _, tag := range task.Tags {
				found = found || strings.EqualFold(tag, value)
			}
			if !found {
				continue
			}
		}
		due := task.Due
		if due == "" {
			due = "-"
		}
		rows = append(rows, []string{strconv.Itoa(task.ID), string(task.Status), string(task.Priority), taskProject(task), due, task.Title})
	}
	columns := []tableColumn{{"ID", 3}, {"STATUS", 11}, {"PRIORITY", 8}, {"PROJECT", 9}, {"DUE", 10}, {"TITLE", 26}}
	return Result{Output: fmt.Sprintf("%s\nTotal: %d tasks\n", formatTable(columns, rows), len(rows))}, nil
}
