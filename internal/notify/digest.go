// Package notify builds and sends the daily task digest by e-mail.
package notify

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

const dateLayout = "2006-01-02"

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
// A task belongs to its assignee, or to its owner when it is unassigned.
func BuildDigest(cfg model.Config, user model.User, today string) Digest {
	var d Digest
	for _, task := range cfg.Tasks {
		if task.Status == model.TaskCompleted || task.Due == "" {
			continue
		}
		responsible := task.Assignee
		if responsible == "" {
			responsible = task.Owner
		}
		if !strings.EqualFold(responsible, user.Name) {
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

func daysLate(due, today string) int {
	a, errA := time.Parse(dateLayout, due)
	b, errB := time.Parse(dateLayout, today)
	if errA != nil || errB != nil {
		return 0
	}
	return int(b.Sub(a).Hours() / 24)
}

func writeTask(out *strings.Builder, task model.Task, suffix string) {
	fmt.Fprintf(out, "  #%d [%s] %s%s\n", task.ID, task.Priority, singleLine(task.Title), suffix)
}

// Compose renders the digest for a user, or reports false when it is empty.
func Compose(hostname string, user model.User, d Digest, today string) (Message, bool) {
	if d.Empty() {
		return Message{}, false
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Hello %s,\n\n", user.Name)
	if len(d.Today) > 0 {
		fmt.Fprintf(&out, "Due today (%s):\n", today)
		for _, task := range d.Today {
			writeTask(&out, task, "")
		}
		out.WriteByte('\n')
	}
	if len(d.Overdue) > 0 {
		out.WriteString("Overdue:\n")
		for _, task := range d.Overdue {
			late := daysLate(task.Due, today)
			unit := "days"
			if late == 1 {
				unit = "day"
			}
			writeTask(&out, task, fmt.Sprintf(" (due %s, %d %s late)", task.Due, late, unit))
		}
		out.WriteByte('\n')
	}
	out.WriteString("To stop these e-mails, run \"notify off\" in your user settings in NATT.\n")
	return Message{
		To:      user.Email,
		Subject: fmt.Sprintf("[%s] %d due today, %d overdue", singleLine(hostname), len(d.Today), len(d.Overdue)),
		Body:    out.String(),
	}, true
}
