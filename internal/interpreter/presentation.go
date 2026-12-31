package interpreter

import (
	"strconv"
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

// fieldPart writes "Name: value" without a line break. An empty role styles
// the value as a generic field value; a lone "-" is always an empty value.
func (b *outputBuilder) fieldPart(prefix, value, role string) {
	label := strings.TrimRight(prefix, " ")
	b.styled(label, model.RoleShowFieldName)
	b.WriteString(prefix[len(label):])
	switch {
	case value == "-":
		role = model.RoleShowEmptyValue
	case role == "":
		role = model.RoleShowFieldValue
	}
	b.styled(value, role)
}

func (b *outputBuilder) field(prefix, value, role string) {
	b.fieldPart(prefix, value, role)
	b.WriteByte('\n')
}

// total writes the "Total: N units" line under a table.
func (b *outputBuilder) total(count int, unit string) {
	b.WriteByte('\n')
	b.styled("Total:", model.RoleTableTotalLabel)
	b.WriteByte(' ')
	b.styled(strconv.Itoa(count), model.RoleTableTotalValue)
	b.WriteByte(' ')
	b.styled(unit, model.RoleTableTotalLabel)
	b.WriteByte('\n')
}

func (b *outputBuilder) result() Result {
	return Result{Output: b.String(), Spans: b.spans}
}

func (b *outputBuilder) appendResult(result Result) {
	start := b.Len()
	b.WriteString(result.Output)
	for _, span := range result.Spans {
		span.Start += start
		span.End += start
		b.spans = append(b.spans, span)
	}
}

func messageResult(text, role string) Result {
	var out outputBuilder
	out.styled(text, role)
	return out.result()
}

func statusRole(status string) string {
	switch status {
	case "active":
		return model.RoleStatusActive
	case "archived":
		return model.RoleStatusArchived
	case "completed":
		return model.RoleStatusCompleted
	case "in-progress":
		return model.RoleStatusInProgress
	case "pending":
		return model.RoleStatusPending
	default:
		return ""
	}
}

func priorityRole(priority string) string {
	switch priority {
	case "high":
		return model.RolePriorityHigh
	case "normal":
		return model.RolePriorityNormal
	case "low":
		return model.RolePriorityLow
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
			return model.RoleDueFuture
		}
		return model.RoleDueOverdue
	}
	return dueDateRole(task.Due, now)
}

func dueDateRole(due string, now time.Time) string {
	if !validTaskDate(due) {
		return ""
	}
	today := now.Format("2006-01-02")
	switch {
	case due < today:
		return model.RoleDueOverdue
	case due == today:
		return model.RoleDueToday
	default:
		return model.RoleDueFuture
	}
}
