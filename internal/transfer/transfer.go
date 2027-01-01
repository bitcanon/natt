// Package transfer converts tasks to and from JSON, CSV and Markdown.
package transfer

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/bitcanon/natt/internal/model"
)

// Format is a supported import/export file format.
type Format string

const (
	JSON     Format = "json"
	CSV      Format = "csv"
	Markdown Format = "markdown"
)

// Formats lists the supported formats.
var Formats = []Format{JSON, CSV, Markdown}

// Extension returns the default filename extension of the format.
func (f Format) Extension() string {
	if f == Markdown {
		return ".md"
	}
	return "." + string(f)
}

var columns = []string{"id", "title", "owner", "assignee", "project", "tags", "status", "priority", "due", "completed", "url", "ticket", "notes"}

type record struct {
	ID        int      `json:"id"`
	Title     string   `json:"title"`
	Owner     string   `json:"owner,omitempty"`
	Assignee  string   `json:"assignee,omitempty"`
	Project   string   `json:"project,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	Status    string   `json:"status"`
	Priority  string   `json:"priority"`
	Due       string   `json:"due,omitempty"`
	Completed string   `json:"completed,omitempty"`
	URL       string   `json:"url,omitempty"`
	Ticket    string   `json:"ticket,omitempty"`
	Notes     []string `json:"notes,omitempty"`
}

func toRecord(t model.Task) record {
	return record{t.ID, t.Title, t.Owner, t.Assignee, t.Project, t.Tags, string(t.Status), string(t.Priority),
		t.Due, t.CompletedDate, t.URL, t.TicketID, t.Notes}
}

func (r record) task() model.Task {
	return model.Task{ID: r.ID, Title: r.Title, Owner: r.Owner, Assignee: r.Assignee, Project: r.Project, Tags: r.Tags,
		Status: model.TaskStatus(r.Status), Priority: model.TaskPriority(r.Priority), Due: r.Due,
		CompletedDate: r.Completed, URL: r.URL, TicketID: r.Ticket, Notes: r.Notes}
}

func (r record) fields() []string {
	return []string{fmt.Sprint(r.ID), r.Title, r.Owner, r.Assignee, r.Project, strings.Join(r.Tags, ";"), r.Status,
		r.Priority, r.Due, r.Completed, r.URL, r.Ticket, strings.Join(r.Notes, "\n")}
}

func fromFields(values []string) (record, error) {
	var r record
	if len(values) != len(columns) {
		return r, fmt.Errorf("expected %d columns, found %d", len(columns), len(values))
	}
	if values[0] != "" {
		if _, err := fmt.Sscanf(values[0], "%d", &r.ID); err != nil {
			return r, fmt.Errorf("invalid id %q", values[0])
		}
	}
	r.Title, r.Owner, r.Assignee, r.Project = values[1], values[2], values[3], values[4]
	if values[5] != "" {
		r.Tags = strings.Split(values[5], ";")
	}
	r.Status, r.Priority, r.Due, r.Completed, r.URL, r.Ticket = values[6], values[7], values[8], values[9], values[10], values[11]
	if values[12] != "" {
		r.Notes = strings.Split(values[12], "\n")
	}
	return r, nil
}

// Encode renders tasks in the given format.
func Encode(format Format, tasks []model.Task) ([]byte, error) {
	records := make([]record, len(tasks))
	for i, t := range tasks {
		records[i] = toRecord(t)
	}
	var out bytes.Buffer
	switch format {
	case JSON:
		enc := json.NewEncoder(&out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(records); err != nil {
			return nil, err
		}
	case CSV:
		w := csv.NewWriter(&out)
		_ = w.Write(columns)
		for _, r := range records {
			_ = w.Write(r.fields())
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return nil, err
		}
	case Markdown:
		out.WriteString("| " + strings.Join(columns, " | ") + " |\n")
		out.WriteString("|" + strings.Repeat(" --- |", len(columns)) + "\n")
		for _, r := range records {
			cells := r.fields()
			for i, c := range cells {
				cells[i] = escapeCell(c)
			}
			out.WriteString("| " + strings.Join(cells, " | ") + " |\n")
		}
	default:
		return nil, fmt.Errorf("unsupported format %q", format)
	}
	return out.Bytes(), nil
}

// Decode parses tasks from the given format. Values are not validated
// against a configuration.
func Decode(format Format, data []byte) ([]model.Task, error) {
	var records []record
	switch format {
	case JSON:
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&records); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
		if _, err := dec.Token(); err != io.EOF {
			return nil, fmt.Errorf("invalid JSON: unexpected data after the task list")
		}
	case CSV:
		rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
		if err != nil {
			return nil, fmt.Errorf("invalid CSV: %w", err)
		}
		records, err = fromRows(rows)
		if err != nil {
			return nil, fmt.Errorf("invalid CSV: %w", err)
		}
	case Markdown:
		var rows [][]string
		for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if !strings.HasPrefix(line, "|") || !strings.HasSuffix(line, "|") {
				return nil, fmt.Errorf("invalid Markdown: expected a table row, found %q", line)
			}
			cells := splitRow(line)
			if len(rows) == 1 && isSeparator(cells) {
				continue
			}
			rows = append(rows, cells)
		}
		var err error
		if records, err = fromRows(rows); err != nil {
			return nil, fmt.Errorf("invalid Markdown: %w", err)
		}
	default:
		return nil, fmt.Errorf("unsupported format %q", format)
	}
	tasks := make([]model.Task, len(records))
	for i, r := range records {
		tasks[i] = r.task()
	}
	return tasks, nil
}

func fromRows(rows [][]string) ([]record, error) {
	if len(rows) == 0 {
		return nil, fmt.Errorf("missing header")
	}
	if strings.Join(rows[0], ",") != strings.Join(columns, ",") {
		return nil, fmt.Errorf("unexpected header; expected %s", strings.Join(columns, ","))
	}
	records := make([]record, 0, len(rows)-1)
	for i, row := range rows[1:] {
		r, err := fromFields(row)
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", i+1, err)
		}
		records = append(records, r)
	}
	return records, nil
}

func escapeCell(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, "|", `\|`)
	return strings.ReplaceAll(value, "\n", "<br>")
}

func splitRow(line string) []string {
	line = line[1 : len(line)-1]
	var cells []string
	var cell strings.Builder
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line) && (line[i+1] == '|' || line[i+1] == '\\'):
			i++
			cell.WriteByte(line[i])
		case line[i] == '|':
			cells = append(cells, unescapeCell(cell.String()))
			cell.Reset()
		default:
			cell.WriteByte(line[i])
		}
	}
	return append(cells, unescapeCell(cell.String()))
}

func unescapeCell(value string) string {
	return strings.ReplaceAll(strings.TrimSpace(value), "<br>", "\n")
}

func isSeparator(cells []string) bool {
	for _, c := range cells {
		if c == "" || strings.Trim(c, "-: ") != "" {
			return false
		}
	}
	return true
}
