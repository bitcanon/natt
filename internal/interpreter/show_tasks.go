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
	out.field("Task: ", strconv.Itoa(task.ID), model.RoleTaskID)
	out.WriteByte('\n')
	out.field("Title:     ", task.Title, model.RoleTaskTitle)
	out.field("Status:    ", string(task.Status), statusRole(string(task.Status)))
	out.field("Priority:  ", string(task.Priority), priorityRole(string(task.Priority)))
	out.field("Project:   ", taskProject(task), model.RoleTaskProject)
	if task.Owner != "" || task.Assignee != "" {
		out.field("Owner:     ", dash(task.Owner), model.RoleTaskOwner)
		out.field("Assignee:  ", dash(task.Assignee), model.RoleTaskAssignee)
	}
	out.field("Due:       ", due, dueRole(task, time.Now()))
	out.field("Completed: ", completed, model.RoleTaskCompletedDate)
	out.field("URL:       ", url, model.RoleTaskURL)
	out.field("Ticket ID: ", ticketID, model.RoleTaskTicketID)
	out.field("Tags:      ", tags, model.RoleTaskTags)
	if len(task.Notes) == 0 {
		out.field("Notes:     ", "-", "")
	} else {
		for i, note := range task.Notes {
			if i == 0 {
				out.styled("Notes:", model.RoleShowFieldName)
				out.WriteString("     ")
			} else {
				out.WriteString("           ")
			}
			out.styled(strconv.Itoa(i+1), model.RoleTaskNoteNumber)
			out.WriteString("  ")
			out.styled(note, model.RoleTaskNoteText)
			out.WriteByte('\n')
		}
	}
	result := out.result()
	result.Data = taskData(task)
	return result
}

// TaskData is the machine-readable form of a task.
type TaskData struct {
	ID            int      `json:"id"`
	Title         string   `json:"title"`
	Status        string   `json:"status"`
	Priority      string   `json:"priority"`
	Project       string   `json:"project"`
	Owner         string   `json:"owner"`
	Assignee      string   `json:"assignee"`
	Due           string   `json:"due"`
	CompletedDate string   `json:"completed"`
	URL           string   `json:"url"`
	TicketID      string   `json:"ticket_id"`
	Tags          []string `json:"tags"`
	Notes         []string `json:"notes"`
}

func taskData(task model.Task) TaskData {
	return TaskData{
		ID: task.ID, Title: task.Title, Status: string(task.Status), Priority: string(task.Priority),
		Project: taskProject(task), Owner: task.Owner, Assignee: task.Assignee, Due: task.Due,
		CompletedDate: task.CompletedDate, URL: task.URL, TicketID: task.TicketID,
		Tags: append([]string{}, task.Tags...), Notes: append([]string{}, task.Notes...),
	}
}

func showTasks(cfg model.Config, args []string, projectScope, me string) (Result, error) {
	filter, value := "", ""
	dueRange := ""
	if len(args) > 0 {
		var err error
		filter, err = resolve(args[0], []string{"all", "pending", "in-progress", "completed", "overdue", "today", "week", "project", "tag", "mine", "user"})
		if err != nil {
			return Result{}, err
		}
		// "mine today|week" and "user <name> today|week" narrow the owner filter by due date.
		if filter == "mine" && len(args) == 2 || filter == "user" && len(args) == 3 {
			if r, err := resolve(args[len(args)-1], []string{"today", "week"}); err == nil {
				dueRange = r
				args = args[:len(args)-1]
			}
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
	var tasks []model.Task
	today := time.Now().Format("2006-01-02")
	weekEnd := time.Now().AddDate(0, 0, 6).Format("2006-01-02")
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
		case "overdue":
			if !validTaskDate(task.Due) || task.Due >= today {
				continue
			}
		case "today", "week":
			if !dueInRange(task.Due, filter, today, weekEnd) {
				continue
			}
		case "mine", "user":
			if !strings.EqualFold(task.Owner, value) && !strings.EqualFold(task.Assignee, value) {
				continue
			}
			if dueRange != "" && !dueInRange(task.Due, dueRange, today, weekEnd) {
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
		tasks = append(tasks, task)
	}
	result := formatTaskTable(tasks, false, multiUser)
	data := make([]TaskData, 0, len(tasks))
	for _, task := range tasks {
		data = append(data, taskData(task))
	}
	result.Data = data
	return result, nil
}

func formatTaskTable(tasks []model.Task, compact, multiUser bool) Result {
	columns := []tableColumn{{"ID", 3}, {"STATUS", 11}, {"PRIORITY", 8}}
	if !compact {
		columns = append(columns, tableColumn{"PROJECT", 9})
	}
	columns = append(columns, tableColumn{"DUE", 10})
	if !compact && multiUser {
		columns = append(columns, tableColumn{"OWNER", 5}, tableColumn{"ASSIGNEE", 8})
	} else if compact {
		columns = append(columns, tableColumn{"ASSIGNEE", 8})
	}
	columns = append(columns, tableColumn{"TITLE", 26})

	var rows [][]string
	dueRoles := make(map[string]string)
	now := time.Now()
	for _, task := range tasks {
		id := strconv.Itoa(task.ID)
		row := []string{id, string(task.Status), string(task.Priority)}
		if !compact {
			row = append(row, taskProject(task))
		}
		row = append(row, dash(task.Due))
		if !compact && multiUser {
			row = append(row, dash(task.Owner), dash(task.Assignee))
		} else if compact {
			row = append(row, dash(task.Assignee))
		}
		rows = append(rows, append(row, task.Title))
		dueRoles[id] = dueRole(task, now)
	}
	return formatTable(columns, rows, func(column int, row []string) string {
		switch columns[column].name {
		case "ID":
			return model.RoleTaskID
		case "STATUS":
			return statusRole(row[column])
		case "PRIORITY":
			return priorityRole(row[column])
		case "PROJECT":
			return model.RoleTaskProject
		case "DUE":
			return dueRoles[row[0]]
		case "OWNER":
			return model.RoleTaskOwner
		case "ASSIGNEE":
			return model.RoleTaskAssignee
		default:
			return model.RoleTaskTitle
		}
	}, "tasks")
}

// dueInRange reports whether due falls on today, or within today through
// weekEnd (the next seven days) for the "week" range.
func dueInRange(due, rng, today, weekEnd string) bool {
	if !validTaskDate(due) {
		return false
	}
	if rng == "today" {
		return due == today
	}
	return due >= today && due <= weekEnd
}
