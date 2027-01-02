package interpreter

import (
	"fmt"
	"time"

	"github.com/bitcanon/natt/internal/mind"
	"github.com/bitcanon/natt/internal/model"
)

const (
	usageToday   = "usage: today"
	usageFocus   = "usage: focus [add <id> | remove <id>]"
	usageNext    = "usage: next"
	usageDefer   = "usage: defer <id> <YYYY-MM-DD | tomorrow | +days>"
	usageDone    = "usage: done <id>"
	mindReassure = "You don't have to do everything today."
)

// MindTodayData is the machine-readable form of today's overview.
type MindTodayData struct {
	Date      string          `json:"date"`
	Limit     int             `json:"focus_limit"`
	Focus     []MindEntryData `json:"focus"`
	Inbox     int             `json:"inbox"`
	Completed int             `json:"completed_today"`
}

func entryData(e model.MindEntry) MindEntryData {
	return MindEntryData{ID: e.ID, Type: string(e.Type), Status: string(e.Status), Title: e.Title, Captured: e.CreatedAt.Local().Format(time.DateOnly), TaskID: e.TaskID}
}

func (s *Session) writeFocus(out *outputBuilder, focus []model.MindEntry) {
	if len(focus) == 0 {
		out.styled("No focus set for today. Pick up to three: focus add <id>\n", model.RoleMessageInfo)
		return
	}
	for _, e := range focus {
		box := "[ ]"
		if e.Status == model.MindDone {
			box = "[x]"
		}
		fmt.Fprintf(out, "  %s ", box)
		out.styled(fmt.Sprintf("#%d", e.ID), model.RoleTaskID)
		out.WriteByte(' ')
		out.styled(e.Title, model.RoleTaskTitle)
		if e.TaskID != 0 {
			fmt.Fprintf(out, " (task %d)", e.TaskID)
		}
		out.WriteByte('\n')
	}
}

func (s *Session) readMind() (model.MindData, error) {
	if err := s.requireMind(); err != nil {
		return model.MindData{}, err
	}
	return s.mind.ReadMind(s.mindUser())
}

// showToday prints today's focus, with just enough context to stay oriented.
func (s *Session) showToday() (Result, error) {
	data, err := s.readMind()
	if err != nil {
		return Result{}, err
	}
	now := time.Now()
	focus := mind.Focus(data, mind.Date(now))
	var out outputBuilder
	out.field("Today's focus", fmt.Sprintf("%d/%d", len(focus), mind.FocusLimit), model.RoleShowFieldName)
	s.writeFocus(&out, focus)
	date := mind.Date(now)
	if c, ok := mind.CheckinOn(data, date); ok {
		writeCheckin(&out, c)
	}
	inbox := len(mind.Inbox(data))
	completed := mind.CompletedOn(data, now)
	out.field("Inbox", fmt.Sprintf("%d items", inbox), model.RoleShowFieldName)
	out.field("Completed today", fmt.Sprint(completed), model.RoleShowFieldName)
	out.field("Breaks taken", fmt.Sprint(mind.BreaksTaken(data, date)), model.RoleShowFieldName)
	writeReminders(&out, data, now)
	out.styled(mindReassure+"\n", model.RoleMessageInfo)
	result := out.result()
	items := make([]MindEntryData, 0, len(focus))
	for _, e := range focus {
		items = append(items, entryData(e))
	}
	result.Data = MindTodayData{Date: mind.Date(now), Limit: mind.FocusLimit, Focus: items, Inbox: inbox, Completed: completed}
	return result, nil
}

func (s *Session) showFocus() (Result, error) {
	data, err := s.readMind()
	if err != nil {
		return Result{}, err
	}
	focus := mind.Focus(data, mind.Date(time.Now()))
	var out outputBuilder
	s.writeFocus(&out, focus)
	result := out.result()
	items := make([]MindEntryData, 0, len(focus))
	for _, e := range focus {
		items = append(items, entryData(e))
	}
	result.Data = items
	return result, nil
}

// focusCommand lists, adds to or removes from today's priorities.
func (s *Session) focusCommand(args []string) (Result, error) {
	if len(args) == 0 {
		return s.showFocus()
	}
	sub, err := resolve(args[0], []string{"add", "remove"})
	if err != nil || len(args) != 2 {
		return Result{}, fmt.Errorf(usageFocus)
	}
	id, err := parseMindID(args[1])
	if err != nil {
		return Result{}, err
	}
	if err := s.requireMind(); err != nil {
		return Result{}, err
	}
	if s.preview {
		return Result{}, nil
	}
	now := time.Now()
	date := mind.Date(now)
	err = s.mind.UpdateMind(s.mindUser(), func(d *model.MindData) error {
		if sub == "add" {
			return mind.AddFocus(d, id, date, now)
		}
		return mind.RemoveFocus(d, id, date, now)
	})
	if err == mind.ErrFocusFull {
		return messageResult(fmt.Sprintf("Today's focus is full (%d). A short list is one you can finish; remove one to make room.\n", mind.FocusLimit), model.RoleMessageInfo), nil
	}
	if err != nil {
		return Result{}, err
	}
	if sub == "add" {
		return messageResult(fmt.Sprintf("Added #%d to today's focus.\n", id), model.RoleMessageSuccess), nil
	}
	return messageResult(fmt.Sprintf("Removed #%d from today's focus.\n", id), model.RoleMessageSuccess), nil
}

// nextCommand suggests one next step rather than a list.
func (s *Session) nextCommand() (Result, error) {
	data, err := s.readMind()
	if err != nil {
		return Result{}, err
	}
	e, focused, ok := mind.Next(data, mind.Date(time.Now()))
	if !ok {
		return messageResult("Nothing needs doing next. Rest is fine.\n", model.RoleMessageInfo), nil
	}
	var out outputBuilder
	out.styled("Next: ", model.RoleShowFieldName)
	out.styled(fmt.Sprintf("#%d", e.ID), model.RoleTaskID)
	out.WriteByte(' ')
	out.styled(e.Title, model.RoleTaskTitle)
	if e.TaskID != 0 {
		fmt.Fprintf(&out, " (task %d)", e.TaskID)
	}
	out.WriteByte('\n')
	if !focused {
		out.styled("Not in today's focus; add it with: focus add "+fmt.Sprint(e.ID)+"\n", model.RoleMessageInfo)
	}
	result := out.result()
	result.Data = entryData(e)
	return result, nil
}

func (s *Session) deferCommand(args []string) (Result, error) {
	if len(args) != 2 {
		return Result{}, fmt.Errorf(usageDefer)
	}
	id, err := parseMindID(args[0])
	if err != nil {
		return Result{}, err
	}
	if err := s.requireMind(); err != nil {
		return Result{}, err
	}
	now := time.Now()
	due, err := mind.ParseDate(args[1], now)
	if err != nil {
		return Result{}, err
	}
	if s.preview {
		return Result{}, nil
	}
	err = s.mind.UpdateMind(s.mindUser(), func(d *model.MindData) error {
		return mind.Defer(d, id, due, mind.Date(now), now)
	})
	if err != nil {
		return Result{}, err
	}
	return messageResult(fmt.Sprintf("Deferred #%d to %s.\n", id, due), model.RoleMessageSuccess), nil
}

func (s *Session) doneCommand(args []string) (Result, error) {
	if len(args) != 1 {
		return Result{}, fmt.Errorf(usageDone)
	}
	id, err := parseMindID(args[0])
	if err != nil {
		return Result{}, err
	}
	if err := s.requireMind(); err != nil {
		return Result{}, err
	}
	if s.preview {
		return Result{}, nil
	}
	now := time.Now()
	taskID := 0
	err = s.mind.UpdateMind(s.mindUser(), func(d *model.MindData) error {
		if err := mind.Complete(d, id, now); err != nil {
			return err
		}
		taskID = mind.Find(d, id).TaskID
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	var out outputBuilder
	out.styled(fmt.Sprintf("Done #%d.\n", id), model.RoleMessageSuccess)
	if taskID != 0 {
		if err := s.completeLinkedTask(taskID, now); err != nil {
			out.styled(fmt.Sprintf("Task #%d was not changed: %v\n", taskID, err), model.RoleMessageInfo)
		} else {
			out.styled(fmt.Sprintf("Task #%d marked completed.\n", taskID), model.RoleMessageSuccess)
		}
	}
	return out.result(), nil
}

// completeLinkedTask completes the task created from an entry, if the user is
// allowed to change it.
func (s *Session) completeLinkedTask(id int, now time.Time) error {
	if !s.canWorkOnTasks() {
		return fmt.Errorf("%w", errPermission)
	}
	return s.runtime.Update(func(cfg *model.Config) error {
		task := findTask(cfg, id)
		if task == nil {
			return fmt.Errorf("it no longer exists")
		}
		if task.Status == model.TaskCompleted {
			return nil
		}
		if err := s.authorizeTask(cfg, task, false); err != nil {
			return err
		}
		if err := s.requireProjectWrite(*cfg, task.Project); err != nil {
			return err
		}
		task.Status = model.TaskCompleted
		task.CompletedDate = mind.Date(now)
		return nil
	})
}

// mindDaily dispatches the daily planning commands.
func (s *Session) mindDaily(command string, args []string) (Result, error) {
	if command != "focus" && command != "defer" && command != "done" && len(args) != 0 {
		return Result{}, fmt.Errorf("usage: %s", command)
	}
	switch command {
	case "today":
		return s.showToday()
	case "focus":
		return s.focusCommand(args)
	case "next":
		return s.nextCommand()
	case "defer":
		return s.deferCommand(args)
	}
	return s.doneCommand(args)
}
