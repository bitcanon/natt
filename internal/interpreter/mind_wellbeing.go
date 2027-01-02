package interpreter

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/mind"
	"github.com/bitcanon/natt/internal/model"
)

const (
	usageCheckin  = "usage: checkin [<energy 1-5> <overload 1-5>]"
	usageRecovery = "usage: recovery [break [<minutes>] [<note>] | downtime <minutes> [<note>] | schedule <HH:MM> [<minutes>] [<note>] | stop <HH:MM> | taken <id> | remove <id>]"
)

// MindCheckinData is the machine-readable form of a check-in. Levels are 1-5;
// a missing level was not answered.
type MindCheckinData struct {
	Date   string         `json:"date"`
	Levels map[string]int `json:"levels"`
	Note   string         `json:"note,omitempty"`
}

// MindRecoveryData is the machine-readable form of a recovery entry.
type MindRecoveryData struct {
	ID      int    `json:"id"`
	Date    string `json:"date"`
	Type    string `json:"type"`
	Status  string `json:"status"`
	Time    string `json:"time,omitempty"`
	Minutes int    `json:"minutes,omitempty"`
	Note    string `json:"note,omitempty"`
}

func checkinData(c model.DailyCheckin) MindCheckinData {
	data := MindCheckinData{Date: c.Date, Levels: map[string]int{}, Note: c.Note}
	for _, key := range append([]string{"energy", "overload"}, dimensionKeys()...) {
		if level := *mind.Level(&c, key); level != 0 {
			data.Levels[key] = level
		}
	}
	return data
}

func dimensionKeys() []string {
	keys := make([]string, len(mind.Dimensions))
	for i, dim := range mind.Dimensions {
		keys[i] = dim.Key
	}
	return keys
}

// checkinFlow asks the check-in questions one at a time. Every question can be
// skipped with Enter, and nothing is saved until the end.
type checkinFlow struct {
	s *Session
	c model.DailyCheckin
}

func (s *Session) checkin(args []string) (Result, error) {
	if err := s.requireMind(); err != nil {
		return Result{}, err
	}
	now := time.Now()
	c := model.DailyCheckin{Date: mind.Date(now)}
	switch len(args) {
	case 0:
	case 2:
		var err error
		if c.Energy, err = mind.ParseLevel(args[0]); err != nil {
			return Result{}, err
		}
		if c.Overload, err = mind.ParseLevel(args[1]); err != nil {
			return Result{}, err
		}
		if s.preview {
			return Result{}, nil
		}
		return s.saveCheckin(c)
	default:
		return Result{}, fmt.Errorf(usageCheckin)
	}
	if s.preview {
		return Result{}, nil
	}
	f := &checkinFlow{s: s, c: c}
	var out outputBuilder
	out.styled("Optional and quick. Enter skips a question.\n", model.RoleMessageInfo)
	f.askLevel(&out, "energy", "How is your mental energy today?", mind.ScaleEnergy, func(out *outputBuilder) { f.askOverload(out) })
	return out.result(), nil
}

func (f *checkinFlow) cancel() string { return "Check-in cancelled; nothing was saved." }

func (f *checkinFlow) askLevel(out *outputBuilder, key, question string, scale mind.Scale, next func(*outputBuilder)) {
	out.styled(question+"\n", model.RoleShowFieldName)
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(out, "  %d. %s\n", i, scale.Label(i))
	}
	f.s.pending = &pendingInput{
		prompt: "[1-5, Enter to skip]> ",
		cancel: f.cancel,
		handle: func(line string) (Result, error) {
			level, err := mind.ParseLevel(line)
			if err != nil {
				return Result{}, err
			}
			*mind.Level(&f.c, key) = level
			var out outputBuilder
			next(&out)
			return out.result(), nil
		},
	}
}

func (f *checkinFlow) askOverload(out *outputBuilder) {
	f.askLevel(out, "overload", "How overloaded does your mind feel?", mind.ScaleLoad, func(out *outputBuilder) {
		if f.c.Energy == 0 && f.c.Overload == 0 {
			f.s.pending = nil
			out.styled("Skipped. Check-ins are optional.\n", model.RoleMessageInfo)
			return
		}
		f.askMore(out)
	})
}

func (f *checkinFlow) askMore(out *outputBuilder) {
	f.s.pending = &pendingInput{
		prompt: "Describe it in more detail? [y/N]> ",
		cancel: f.cancel,
		handle: func(line string) (Result, error) {
			more, err := parseYesNo(strings.TrimSpace(line), false)
			if err != nil {
				return Result{}, err
			}
			var out outputBuilder
			if more {
				f.askDimension(&out, 0)
			} else {
				f.askNote(&out)
			}
			return out.result(), nil
		},
	}
}

func (f *checkinFlow) askDimension(out *outputBuilder, i int) {
	if i >= len(mind.Dimensions) {
		f.askNote(out)
		return
	}
	dim := mind.Dimensions[i]
	f.askLevel(out, dim.Key, dim.Question, dim.Scale, func(out *outputBuilder) { f.askDimension(out, i+1) })
}

func (f *checkinFlow) askNote(out *outputBuilder) {
	f.s.pending = &pendingInput{
		prompt: "Note (optional)> ",
		cancel: f.cancel,
		handle: func(line string) (Result, error) {
			note, err := mind.CleanText(line)
			if err != nil {
				return Result{}, err
			}
			f.c.Note = note
			result, err := f.s.saveCheckin(f.c)
			if err != nil {
				return Result{}, err
			}
			f.s.pending = nil
			return result, nil
		},
	}
}

func (s *Session) saveCheckin(c model.DailyCheckin) (Result, error) {
	err := s.mind.UpdateMind(s.mindUser(), func(d *model.MindData) error { return mind.RecordCheckin(d, c) })
	if err != nil {
		return Result{}, err
	}
	return messageResult("Check-in saved. Thank you for noticing how you are.\n", model.RoleMessageSuccess), nil
}

func writeCheckin(out *outputBuilder, c model.DailyCheckin) {
	out.field("Mental energy", mind.ScaleEnergy.Label(c.Energy), model.RoleShowFieldName)
	out.field("Mental overload", mind.ScaleLoad.Label(c.Overload), model.RoleShowFieldName)
}

func (s *Session) showCheckin() (Result, error) {
	data, err := s.readMind()
	if err != nil {
		return Result{}, err
	}
	date := mind.Date(time.Now())
	c, ok := mind.CheckinOn(data, date)
	var out outputBuilder
	if !ok {
		if len(data.Checkins) == 0 {
			result := messageResult("No check-in yet. It is optional: checkin\n", model.RoleMessageInfo)
			result.Data = []MindCheckinData{}
			return result, nil
		}
		c = data.Checkins[len(data.Checkins)-1]
		out.styled("No check-in today. Latest:\n", model.RoleMessageInfo)
	}
	out.field("Date", c.Date, model.RoleShowFieldName)
	writeCheckin(&out, c)
	for _, dim := range mind.Dimensions {
		if level := *mind.Level(&c, dim.Key); level != 0 {
			out.field(dim.Label, dim.Scale.Label(level), model.RoleShowFieldName)
		}
	}
	if c.Note != "" {
		out.field("Note", c.Note, model.RoleShowFieldName)
	}
	result := out.result()
	result.Data = checkinData(c)
	return result, nil
}

// recoveryCommand records, plans and lists breaks and downtime. Recovery is
// part of the day, not a reward, so nothing here depends on finished work.
func (s *Session) recoveryCommand(args []string) (Result, error) {
	if len(args) == 0 {
		return s.showRecovery()
	}
	sub, err := resolve(args[0], []string{"break", "downtime", "schedule", "stop", "taken", "remove"})
	if err != nil {
		return Result{}, fmt.Errorf(usageRecovery)
	}
	if err := s.requireMind(); err != nil {
		return Result{}, err
	}
	rest := args[1:]
	now := time.Now()
	entry := model.RecoveryEntry{Date: mind.Date(now), Status: model.RecoveryTaken}
	// minutes reads an optional leading duration and keeps the rest as a note.
	minutes := func(required bool) error {
		if len(rest) > 0 {
			if n, err := strconv.Atoi(rest[0]); err == nil {
				if n < 1 {
					return fmt.Errorf("duration must be at least 1 minute")
				}
				entry.Minutes, rest = n, rest[1:]
			}
		}
		if required && entry.Minutes == 0 {
			return fmt.Errorf(usageRecovery)
		}
		entry.Note = strings.Join(rest, " ")
		return nil
	}
	var change func(*model.MindData) error
	message := ""
	switch sub {
	case "break", "downtime":
		entry.Type = model.RecoveryBreak
		if sub == "downtime" {
			entry.Type = model.RecoveryDowntime
		}
		entry.Time = now.Format("15:04")
		if err := minutes(sub == "downtime"); err != nil {
			return Result{}, err
		}
		message = "Recorded. Well done for stopping."
	case "schedule", "stop":
		if len(rest) == 0 || sub == "stop" && len(rest) != 1 {
			return Result{}, fmt.Errorf(usageRecovery)
		}
		if entry.Time, err = mind.ParseClock(rest[0]); err != nil {
			return Result{}, err
		}
		rest = rest[1:]
		entry.Status, entry.Type = model.RecoveryPlanned, model.RecoveryBreak
		if sub == "stop" {
			entry.Type = model.RecoveryStop
		} else if err := minutes(false); err != nil {
			return Result{}, err
		}
		message = fmt.Sprintf("Planned for %s. You will be reminded here; nothing is sent.", entry.Time)
	case "taken", "remove":
		if len(rest) != 1 {
			return Result{}, fmt.Errorf(usageRecovery)
		}
		id, err := parseMindID(rest[0])
		if err != nil {
			return Result{}, err
		}
		change = func(d *model.MindData) error {
			if sub == "taken" {
				return mind.MarkTaken(d, id)
			}
			return mind.RemoveRecovery(d, id)
		}
		message = "Updated."
	}
	if s.preview {
		return Result{}, nil
	}
	if change == nil {
		change = func(d *model.MindData) error {
			_, err := mind.AddRecovery(d, entry, now)
			return err
		}
	}
	if err := s.mind.UpdateMind(s.mindUser(), change); err != nil {
		return Result{}, err
	}
	return messageResult(message+"\n", model.RoleMessageSuccess), nil
}

func (s *Session) showRecovery() (Result, error) {
	data, err := s.readMind()
	if err != nil {
		return Result{}, err
	}
	now := time.Now()
	list := mind.RecoveryOn(data, mind.Date(now))
	var out outputBuilder
	out.field("Breaks taken", fmt.Sprint(mind.BreaksTaken(data, mind.Date(now))), model.RoleShowFieldName)
	items := make([]MindRecoveryData, 0, len(list))
	rows := make([][]string, 0, len(list))
	for _, r := range list {
		minutes := ""
		if r.Minutes != 0 {
			minutes = fmt.Sprint(r.Minutes)
		}
		items = append(items, MindRecoveryData{ID: r.ID, Date: r.Date, Type: string(r.Type), Status: string(r.Status), Time: r.Time, Minutes: r.Minutes, Note: r.Note})
		rows = append(rows, []string{fmt.Sprint(r.ID), r.Time, string(r.Type), string(r.Status), minutes, r.Note})
	}
	if len(rows) == 0 {
		out.styled("Nothing recorded today. A short break is worth taking: recovery break 10\n", model.RoleMessageInfo)
	} else {
		table := formatTable([]tableColumn{{"ID", 2}, {"TIME", 4}, {"TYPE", 4}, {"STATUS", 6}, {"MIN", 3}, {"NOTE", 4}}, rows, func(column int, _ []string) string {
			if column == 0 {
				return model.RoleTaskID
			}
			return ""
		}, "entries")
		out.appendResult(table)
	}
	writeReminders(&out, data, now)
	result := out.result()
	result.Data = items
	return result, nil
}

// writeReminders adds gentle reminders for planned recovery whose time has
// come. Reminders only surface inside NATT; nothing is sent elsewhere.
func writeReminders(out *outputBuilder, data model.MindData, now time.Time) {
	for _, message := range mind.Reminders(data, now) {
		out.styled(message+"\n", model.RoleMessageInfo)
	}
}
