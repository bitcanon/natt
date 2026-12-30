package interpreter

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
)

func taskProject(task model.Task) string {
	if task.Project == "" {
		return "default"
	}
	return task.Project
}

func dash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func showTask(task model.Task) Result {
	due, completed, url, ticketID, tags := task.Due, task.CompletedDate, task.URL, task.TicketID, strings.Join(task.Tags, ", ")
	if due == "" {
		due = "-"
	}
	if completed == "" {
		completed = "-"
	}
	if url == "" {
		url = "-"
	}
	if ticketID == "" {
		ticketID = "-"
	}
	if tags == "" {
		tags = "-"
	}
	var out outputBuilder
	out.field("Task: ", strconv.Itoa(task.ID), "task-id")
	out.WriteByte('\n')
	out.field("Title:     ", task.Title, "")
	out.field("Status:    ", string(task.Status), statusRole(string(task.Status)))
	out.field("Priority:  ", string(task.Priority), priorityRole(string(task.Priority)))
	out.field("Project:   ", taskProject(task), "")
	if task.Owner != "" || task.Assignee != "" {
		out.field("Owner:     ", dash(task.Owner), "")
		out.field("Assignee:  ", dash(task.Assignee), "")
	}
	out.field("Due:       ", due, dueRole(task, time.Now()))
	out.field("Completed: ", completed, "")
	out.field("URL:       ", url, "")
	out.field("Ticket ID: ", ticketID, "")
	out.field("Tags:      ", tags, "")
	if len(task.Notes) == 0 {
		out.field("Notes:     ", "-", "")
	} else {
		for i, note := range task.Notes {
			prefix := "           "
			if i == 0 {
				prefix = "Notes:     "
			}
			out.field(prefix, fmt.Sprintf("%d  %s", i+1, note), "")
		}
	}
	return out.result()
}

func showTasks(cfg model.Config, args []string, projectScope, me string) (Result, error) {
	filter, value := "", ""
	if len(args) > 0 {
		var err error
		filter, err = resolve(args[0], []string{"all", "pending", "in-progress", "completed", "project", "tag", "mine", "user"})
		if err != nil {
			return Result{}, err
		}
		if filter == "mine" {
			if me == "" || len(args) != 1 {
				return Result{}, fmt.Errorf(usageShowTaskStatus)
			}
			value = me
		} else if filter == "user" {
			if len(args) != 2 {
				return Result{}, fmt.Errorf(usageShowTaskStatus)
			}
			user := auth.FindUser(cfg, args[1])
			if user == nil {
				return Result{}, fmt.Errorf("user %q not found", args[1])
			}
			value = user.Name
		} else if filter == "project" || filter == "tag" {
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

	multiUser := false
	for _, task := range cfg.Tasks {
		multiUser = multiUser || task.Owner != "" || task.Assignee != ""
	}
	var rows [][]string
	dueRoles := make(map[string]string)
	now := time.Now()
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
		case "mine", "user":
			if !strings.EqualFold(task.Owner, value) && !strings.EqualFold(task.Assignee, value) {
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
		id := strconv.Itoa(task.ID)
		row := []string{id, string(task.Status), string(task.Priority), taskProject(task), due}
		if multiUser {
			row = append(row, dash(task.Owner), dash(task.Assignee))
		}
		rows = append(rows, append(row, task.Title))
		dueRoles[id] = dueRole(task, now)
	}
	columns := []tableColumn{{"ID", 3}, {"STATUS", 11}, {"PRIORITY", 8}, {"PROJECT", 9}, {"DUE", 10}}
	if multiUser {
		columns = append(columns, tableColumn{"OWNER", 5}, tableColumn{"ASSIGNEE", 8})
	}
	columns = append(columns, tableColumn{"TITLE", 26})
	result := formatTable(columns, rows, func(column int, row []string) string {
		switch column {
		case 0:
			return "task-id"
		case 1:
			return statusRole(row[column])
		case 2:
			return priorityRole(row[column])
		case 4:
			return dueRoles[row[0]]
		default:
			return ""
		}
	})
	result.Output += fmt.Sprintf("\nTotal: %d tasks\n", len(rows))
	return result, nil
}
