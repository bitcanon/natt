// Package notify builds and sends the daily task digest by e-mail.
package notify

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	"github.com/charmbracelet/x/ansi"
)

const dateLayout = "2006-01-02"
const briefingDivider = "----------------------------------------"

// Message is a plain-text e-mail.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Digest lists a user's open tasks that are due today or overdue.
type Digest struct {
	Today   []model.Task
	Overdue []model.Task
}

// Empty reports whether the digest has nothing to report.
func (d Digest) Empty() bool { return len(d.Today) == 0 && len(d.Overdue) == 0 }

// BuildDigest collects the open tasks of user relative to today (YYYY-MM-DD).
// A task belongs to its owner and its assignee.
func BuildDigest(cfg model.Config, user model.User, today string) Digest {
	var d Digest
	for _, task := range cfg.Tasks {
		if task.Status == model.TaskCompleted || task.Due == "" {
			continue
		}
		if !strings.EqualFold(task.Owner, user.Name) && !strings.EqualFold(task.Assignee, user.Name) {
			continue
		}
		switch {
		case task.Due == today:
			d.Today = append(d.Today, task)
		case task.Due < today:
			d.Overdue = append(d.Overdue, task)
		}
	}
	sort.SliceStable(d.Overdue, func(i, j int) bool { return d.Overdue[i].Due < d.Overdue[j].Due })
	return d
}

func singleLine(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func writeBriefingHeader(out *strings.Builder, user model.User, d Digest) {
	fmt.Fprintf(out, "NATT // DAILY BRIEFING\n%s\n\nHello %s,\n\n[!] %d OVERDUE   [>] %d DUE TODAY\n\n",
		briefingDivider, singleLine(user.Name), len(d.Overdue), len(d.Today))
}

func writeBriefingFooter(out *strings.Builder, hasTasks bool) {
	fmt.Fprintf(out, "%s\n", briefingDivider)
	if hasTasks {
		out.WriteString("Run \"show task <id>\" in NATT for details.\n\n")
	}
	out.WriteString("NATT // Stay on top of things.\n")
}

func writeTask(out *strings.Builder, task model.Task, today string, overdue bool) {
	line := fmt.Sprintf("  #%-2d %s", task.ID, singleLine(task.Title))
	priority := strings.ToUpper(singleLine(string(task.Priority)))
	if priority == "" {
		priority = "UNSET"
	}
	padding := max(2, 36-ansi.StringWidth(line)-ansi.StringWidth(priority))
	fmt.Fprintf(out, "%s%s%s\n", line, strings.Repeat(" ", padding), priority)

	date, err := time.Parse(dateLayout, task.Due)
	if err != nil {
		fmt.Fprintf(out, "      Invalid due date: %s\n", singleLine(task.Due))
		return
	}
	if !overdue {
		fmt.Fprintf(out, "      %s · Today\n", date.Format("Jan 02"))
		return
	}
	current, err := time.Parse(dateLayout, today)
	if err != nil {
		fmt.Fprintf(out, "      Invalid digest date: %s\n", singleLine(today))
		return
	}
	days := (current.Unix() - date.Unix()) / (24 * 60 * 60)
	unit := "days"
	if days == 1 {
		unit = "day"
	}
	fmt.Fprintf(out, "      %s · %d %s overdue\n", date.Format("Jan 02"), days, unit)
}

func writeSection(out *strings.Builder, title string, tasks []model.Task, today string, overdue bool) {
	if len(tasks) == 0 {
		return
	}
	type projectGroup struct {
		name  string
		tasks []model.Task
	}
	var groups []projectGroup
	indices := make(map[string]int)
	for _, task := range tasks {
		name := singleLine(task.Project)
		if name == "" {
			name = auth.DefaultProject
		}
		key := strings.ToLower(name)
		index, ok := indices[key]
		if !ok {
			index = len(groups)
			indices[key] = index
			groups = append(groups, projectGroup{name: name})
		}
		groups[index].tasks = append(groups[index].tasks, task)
	}
	fmt.Fprintf(out, "%s\n", title)
	for _, group := range groups {
		fmt.Fprintf(out, "  %s\n", group.name)
		for i, task := range group.tasks {
			if i > 0 {
				out.WriteByte('\n')
			}
			writeTask(out, task, today, overdue)
		}
		out.WriteByte('\n')
	}
}

// Compose renders the digest for a user, or reports false when it is empty.
func Compose(hostname string, user model.User, d Digest, today string) (Message, bool) {
	if d.Empty() {
		return Message{}, false
	}

	var out strings.Builder
	writeBriefingHeader(&out, user, d)
	writeSection(&out, "OVERDUE", d.Overdue, today, true)
	writeSection(&out, "DUE TODAY", d.Today, today, false)
	writeBriefingFooter(&out, true)
	return Message{
		To:      user.Email,
		Subject: fmt.Sprintf("[%s] %d due today, %d overdue", singleLine(hostname), len(d.Today), len(d.Overdue)),
		Body:    out.String(),
	}, true
}

func testEmptyMessage(hostname string, user model.User) Message {
	var out strings.Builder
	writeBriefingHeader(&out, user, Digest{})
	out.WriteString("No tasks are due today or overdue. Your day is up for some chill time!\n\n")
	writeBriefingFooter(&out, false)
	return Message{
		To:      user.Email,
		Subject: fmt.Sprintf("[%s] Test notification: all clear", singleLine(hostname)),
		Body:    out.String(),
	}
}
