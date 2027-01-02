package interpreter

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/mind"
	"github.com/bitcanon/natt/internal/model"
)

const (
	usageMind    = "usage: mind"
	usageCapture = "usage: capture [<text>]"
	usageDump    = "usage: dump"
	usageInbox   = "usage: inbox"
	usageShowMnd = "usage: show mind [inbox | focus | worries | checkin | recovery]"
	dumpEnd      = "."
)

// MindStore persists each user's private Mind Management data, separately from
// the running configuration. Implementations must serialise updates.
type MindStore interface {
	ReadMind(user string) (model.MindData, error)
	UpdateMind(user string, change func(*model.MindData) error) error
}

// SetMindStore supplies persistence for Mind Management.
func (s *Session) SetMindStore(store MindStore) { s.mind = store }

// pendingInput routes the next lines typed by the user to a handler instead of
// the command parser, so multi-step flows such as capture can ask questions.
type pendingInput struct {
	prompt string
	handle func(line string) (Result, error)
	// cancel is called on Ctrl+C and returns a message for the user.
	cancel func() string
}

// InputPending reports that the session is waiting for an answer rather than a
// command. Callers should not record such lines in command history.
func (s *Session) InputPending() bool { return s.pending != nil }

// CancelInput abandons a pending question and returns a message for the user.
func (s *Session) CancelInput() string {
	defer s.runtime.LockCommands()()
	if s.pending == nil {
		return ""
	}
	message := s.pending.cancel()
	s.pending = nil
	return message
}

func (s *Session) mindUser() string { return s.principal }

func (s *Session) requireMind() error {
	if s.mind == nil {
		return fmt.Errorf("mind management storage is not available")
	}
	return nil
}

func (s *Session) enterMind(words []string) (Result, error) {
	if len(words) != 0 {
		return Result{}, fmt.Errorf(usageMind)
	}
	s.mode = mindMode
	if s.mind == nil || s.loading {
		return Result{}, nil
	}
	data, err := s.mind.ReadMind(s.mindUser())
	if err != nil {
		return Result{}, nil
	}
	var out outputBuilder
	writeReminders(&out, data, time.Now())
	return out.result(), nil
}

// rawMindCapture recognises the capture command before tokenizing or pipe
// splitting, so free text such as "don't forget" or "call A | B" is kept as typed.
func (s *Session) rawMindCapture(line string) (string, bool) {
	line = strings.TrimSpace(line)
	fields := strings.Fields(line)
	if s.mode != mindMode || s.loading || len(fields) == 0 {
		return "", false
	}
	if command, err := resolve(fields[0], s.keywords()); err != nil || command != "capture" {
		return "", false
	}
	return strings.TrimSpace(strings.TrimPrefix(line, fields[0])), true
}

func (s *Session) mindCommand(command string, words []string) (Result, error) {
	if len(words) != 1 {
		return Result{}, fmt.Errorf("usage: %s", command)
	}
	if err := s.requireMind(); err != nil {
		return Result{}, err
	}
	switch command {
	case "dump":
		return s.startDump(), nil
	default:
		return s.showInbox()
	}
}

func (s *Session) storeCapture(text string, typ model.MindType) (model.MindEntry, error) {
	var entry model.MindEntry
	err := s.mind.UpdateMind(s.mindUser(), func(d *model.MindData) error {
		var err error
		entry, err = mind.Capture(d, text, typ, time.Now())
		return err
	})
	return entry, err
}

func capturedResult(entry model.MindEntry) Result {
	var out outputBuilder
	out.styled("Captured", model.RoleMessageInfo)
	out.WriteByte(' ')
	out.styled(fmt.Sprintf("#%d", entry.ID), model.RoleTaskID)
	out.WriteString(" in inbox.\n")
	return out.result()
}

// capture stores text immediately as a thought, or asks for it and a category.
func (s *Session) capture(text string) (Result, error) {
	if err := s.requireMind(); err != nil {
		return Result{}, err
	}
	if text != "" {
		if s.preview {
			// Completion previews run commands on a copy that shares the store.
			_, err := mind.CleanText(text)
			return Result{}, err
		}
		entry, err := s.storeCapture(text, model.MindThought)
		if err != nil {
			return Result{}, err
		}
		return capturedResult(entry), nil
	}
	s.pending = &pendingInput{
		prompt: "What is on your mind? > ",
		cancel: func() string { return "Nothing captured." },
		handle: func(line string) (Result, error) {
			title, err := mind.CleanText(line)
			if err != nil {
				return Result{}, err
			}
			if title == "" {
				s.pending = nil
				return messageResult("Nothing captured.\n", model.RoleMessageInfo), nil
			}
			return s.askCategory(title), nil
		},
	}
	return Result{}, nil
}

func (s *Session) askCategory(title string) Result {
	var out outputBuilder
	out.styled("Category:", model.RoleShowFieldName)
	out.WriteByte('\n')
	for i, t := range mind.Types {
		fmt.Fprintf(&out, "  %d. %s%s\n", i+1, strings.ToUpper(string(t[:1])), t[1:])
	}
	s.pending = &pendingInput{
		prompt: "Category [4]> ",
		cancel: func() string { return "Nothing captured." },
		handle: func(line string) (Result, error) {
			typ := model.MindThought
			if strings.TrimSpace(line) != "" {
				var err error
				if typ, err = mind.ParseType(line); err != nil {
					return Result{}, err
				}
			}
			entry, err := s.storeCapture(title, typ)
			if err != nil {
				return Result{}, err
			}
			s.pending = nil
			return capturedResult(entry), nil
		},
	}
	return out.result()
}

// startDump collects free-form lines until a single ".". Each line is saved as
// it is typed so an interrupted session never loses what was already written.
func (s *Session) startDump() Result {
	count := 0
	summary := func() string {
		switch count {
		case 0:
			return "Nothing captured."
		case 1:
			return "Captured 1 item in inbox."
		}
		return fmt.Sprintf("Captured %d items in inbox.", count)
	}
	s.pending = &pendingInput{
		prompt: "> ",
		cancel: func() string { return "Brain dump ended. " + summary() },
		handle: func(line string) (Result, error) {
			if strings.TrimSpace(line) == dumpEnd {
				s.pending = nil
				return messageResult(summary()+"\n", model.RoleMessageInfo), nil
			}
			if _, err := s.storeCapture(line, model.MindThought); err != nil {
				if errors.Is(err, mind.ErrEmpty) {
					return Result{}, nil
				}
				return Result{}, err
			}
			count++
			return Result{}, nil
		},
	}
	return messageResult("One item per line. Finish with a single \".\" on its own line. (Ctrl+C to stop.)\n", model.RoleMessageInfo)
}

// MindEntryData is the machine-readable form of a mind entry.
type MindEntryData struct {
	ID       int    `json:"id"`
	Type     string `json:"type"`
	Status   string `json:"status"`
	Title    string `json:"title"`
	Captured string `json:"captured"`
	TaskID   int    `json:"task_id,omitempty"`
}

func (s *Session) showInbox() (Result, error) {
	data, err := s.mind.ReadMind(s.mindUser())
	if err != nil {
		return Result{}, err
	}
	inbox := mind.Inbox(data)
	if len(inbox) == 0 {
		result := messageResult("Inbox is empty.\n", model.RoleMessageInfo)
		result.Data = []MindEntryData{}
		return result, nil
	}
	rows := make([][]string, 0, len(inbox))
	items := make([]MindEntryData, 0, len(inbox))
	for _, e := range inbox {
		captured := e.CreatedAt.Local().Format(time.DateOnly)
		rows = append(rows, []string{fmt.Sprint(e.ID), string(e.Type), captured, e.Title})
		items = append(items, MindEntryData{ID: e.ID, Type: string(e.Type), Status: string(e.Status), Title: e.Title, Captured: captured, TaskID: e.TaskID})
	}
	result := formatTable([]tableColumn{{"ID", 2}, {"TYPE", 7}, {"CAPTURED", 10}, {"TITLE", 5}}, rows, func(column int, _ []string) string {
		switch column {
		case 0:
			return model.RoleTaskID
		case 3:
			return model.RoleTaskTitle
		}
		return ""
	}, "items")
	result.Data = items
	return result, nil
}

func (s *Session) showMind(args []string) (Result, error) {
	if len(args) == 0 {
		return usageResult(usageShowMnd + "\n"), nil
	}
	view, err := resolve(args[0], []string{"inbox", "focus", "worries", "checkin", "recovery"})
	if err != nil || len(args) != 1 {
		return Result{}, fmt.Errorf(usageShowMnd)
	}
	if err := s.requireMind(); err != nil {
		return Result{}, err
	}
	switch view {
	case "worries":
		return s.showWorries(false)
	case "focus":
		return s.showFocus()
	case "checkin":
		return s.showCheckin()
	case "recovery":
		return s.showRecovery()
	}
	return s.showInbox()
}
