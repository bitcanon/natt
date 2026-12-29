package interpreter

import (
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

// OutputSpan identifies a semantic part of plain output using byte offsets.
type OutputSpan struct {
	Start, End int
	Role       string
}

type outputBuilder struct {
	strings.Builder
	spans []OutputSpan
}

func (b *outputBuilder) styled(text, role string) {
	start := b.Len()
	b.WriteString(text)
	if text != "" && role != "" {
		b.spans = append(b.spans, OutputSpan{Start: start, End: b.Len(), Role: role})
	}
}

func (b *outputBuilder) field(prefix, value, role string) {
	label := strings.TrimRight(prefix, " ")
	b.styled(label, "label")
	b.WriteString(prefix[len(label):])
	b.styled(value, role)
	b.WriteByte('\n')
}

func (b *outputBuilder) result() Result {
	return Result{Output: b.String(), Spans: b.spans}
}

func messageResult(text, role string) Result {
	var out outputBuilder
	out.styled(text, role)
	return out.result()
}

func statusRole(status string) string {
	switch status {
	case "active", "archived", "completed", "in-progress", "pending":
		return "status-" + status
	default:
		return ""
	}
}

func priorityRole(priority string) string {
	switch priority {
	case "high", "normal", "low":
		return "priority-" + priority
	default:
		return ""
	}
}

func dueRole(task model.Task, now time.Time) string {
	if !validTaskDate(task.Due) {
		return ""
	}
	if task.Status == model.TaskCompleted {
		if !validTaskDate(task.CompletedDate) {
			return ""
		}
		if task.CompletedDate <= task.Due {
			return "due-future"
		}
		return "due-overdue"
	}
	today := now.Format("2006-01-02")
	switch {
	case task.Due < today:
		return "due-overdue"
	case task.Due == today:
		return "due-today"
	default:
		return "due-future"
	}
}
