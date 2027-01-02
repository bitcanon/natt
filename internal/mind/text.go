package mind

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

// Version is the current data file format version. Older versions are
// upgraded by migrate when read; newer versions are rejected.
const Version = 3

const headerPrefix = "! natt-mind version "

// Format renders d in a Cisco-style text form:
//
//	! natt-mind version 1
//	next-id 2
//	entry 1
//	 type thought
//	 title "Call the electrician"
func Format(d model.MindData) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s%d\n!\n", headerPrefix, Version)
	entries := append([]model.MindEntry(nil), d.Entries...)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	next := max(d.NextID, 1)
	for _, e := range entries {
		next = max(next, e.ID+1)
	}
	fmt.Fprintf(&b, "next-id %d\n!\n", next)
	for _, e := range entries {
		fmt.Fprintf(&b, "entry %d\n", e.ID)
		fmt.Fprintf(&b, " type %s\n", e.Type)
		fmt.Fprintf(&b, " status %s\n", e.Status)
		fmt.Fprintf(&b, " created %s\n", e.CreatedAt.UTC().Format(time.RFC3339))
		fmt.Fprintf(&b, " updated %s\n", e.UpdatedAt.UTC().Format(time.RFC3339))
		fmt.Fprintf(&b, " title %s\n", strconv.Quote(e.Title))
		if e.Description != "" {
			fmt.Fprintf(&b, " description %s\n", strconv.Quote(e.Description))
		}
		if e.Priority != "" {
			fmt.Fprintf(&b, " priority %s\n", e.Priority)
		}
		if e.Actionable != "" {
			fmt.Fprintf(&b, " actionable %s\n", e.Actionable)
		}
		if e.Control != "" {
			fmt.Fprintf(&b, " control %s\n", e.Control)
		}
		if e.Due != "" {
			fmt.Fprintf(&b, " due %s\n", e.Due)
		}
		for _, tag := range e.Tags {
			fmt.Fprintf(&b, " tag %s\n", strconv.Quote(tag))
		}
		for _, note := range e.Notes {
			fmt.Fprintf(&b, " note %s\n", strconv.Quote(note))
		}
		if e.TaskID != 0 {
			fmt.Fprintf(&b, " task %d\n", e.TaskID)
		}
		if e.Focus != "" {
			fmt.Fprintf(&b, " focus %s\n", e.Focus)
		}
		if !e.CompletedAt.IsZero() {
			fmt.Fprintf(&b, " completed %s\n", e.CompletedAt.UTC().Format(time.RFC3339))
		}
		b.WriteString("!\n")
	}
	formatWellbeing(&b, d)
	return b.String()
}

func formatWellbeing(b *strings.Builder, d model.MindData) {
	checkins := append([]model.DailyCheckin(nil), d.Checkins...)
	sort.SliceStable(checkins, func(i, j int) bool { return checkins[i].Date < checkins[j].Date })
	for _, c := range checkins {
		fmt.Fprintf(b, "checkin %s\n", c.Date)
		for _, key := range append([]string{"energy", "overload"}, dimensionKeys()...) {
			if level := *Level(&c, key); level != 0 {
				fmt.Fprintf(b, " %s %d\n", key, level)
			}
		}
		if c.Note != "" {
			fmt.Fprintf(b, " note %s\n", strconv.Quote(c.Note))
		}
		b.WriteString("!\n")
	}
	recoveries := append([]model.RecoveryEntry(nil), d.Recoveries...)
	sort.SliceStable(recoveries, func(i, j int) bool { return recoveries[i].ID < recoveries[j].ID })
	next := max(d.NextRecoveryID, 1)
	for _, r := range recoveries {
		next = max(next, r.ID+1)
	}
	if len(recoveries) == 0 && d.NextRecoveryID < 2 {
		return
	}
	fmt.Fprintf(b, "next-recovery-id %d\n!\n", next)
	for _, r := range recoveries {
		fmt.Fprintf(b, "recovery %d\n", r.ID)
		fmt.Fprintf(b, " date %s\n", r.Date)
		fmt.Fprintf(b, " type %s\n", r.Type)
		fmt.Fprintf(b, " status %s\n", r.Status)
		fmt.Fprintf(b, " created %s\n", r.CreatedAt.UTC().Format(time.RFC3339))
		if r.Time != "" {
			fmt.Fprintf(b, " time %s\n", r.Time)
		}
		if r.Minutes != 0 {
			fmt.Fprintf(b, " minutes %d\n", r.Minutes)
		}
		if r.Note != "" {
			fmt.Fprintf(b, " note %s\n", strconv.Quote(r.Note))
		}
		b.WriteString("!\n")
	}
}

// Parse reads the text form written by Format. It is strict: any unknown
// command or invalid value is an error, so damaged data is never half-loaded.
func Parse(r io.Reader) (model.MindData, error) {
	var d model.MindData
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	version := 0
	seen := map[int]bool{}
	var current *model.MindEntry
	var checkin *model.DailyCheckin
	var recovery *model.RecoveryEntry
	finish := func() error {
		if checkin != nil {
			d.Checkins = append(d.Checkins, *checkin)
			checkin = nil
		}
		if recovery != nil {
			if recovery.Date == "" || recovery.Type == "" || recovery.Status == "" {
				return fmt.Errorf("recovery %d is incomplete", recovery.ID)
			}
			d.Recoveries = append(d.Recoveries, *recovery)
			recovery = nil
		}
		if current == nil {
			return nil
		}
		if current.Title == "" || current.Type == "" || current.Status == "" {
			return fmt.Errorf("entry %d is incomplete", current.ID)
		}
		d.Entries = append(d.Entries, *current)
		current = nil
		return nil
	}
	line := 0
	for scanner.Scan() {
		line++
		text := scanner.Text()
		fail := func(format string, args ...any) (model.MindData, error) {
			return model.MindData{}, fmt.Errorf("line %d: %s", line, fmt.Sprintf(format, args...))
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		if version == 0 {
			v, ok := strings.CutPrefix(text, headerPrefix)
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if !ok || err != nil || n < 1 {
				return fail("missing %q header", strings.TrimSpace(headerPrefix))
			}
			if n > Version {
				return fail("file version %d is newer than this NATT supports (%d)", n, Version)
			}
			version = n
			continue
		}
		if strings.HasPrefix(text, "!") {
			if err := finish(); err != nil {
				return fail("%v", err)
			}
			continue
		}
		indented := text[0] == ' '
		keyword, value, _ := strings.Cut(strings.TrimSpace(text), " ")
		value = strings.TrimSpace(value)
		if !indented {
			if err := finish(); err != nil {
				return fail("%v", err)
			}
			switch keyword {
			case "next-id":
				n, err := strconv.Atoi(value)
				if err != nil || n < 1 {
					return fail("invalid next-id %q", value)
				}
				d.NextID = n
			case "entry":
				id, err := strconv.Atoi(value)
				if err != nil || id < 1 {
					return fail("invalid entry ID %q", value)
				}
				if seen[id] {
					return fail("duplicate entry %d", id)
				}
				if len(d.Entries) >= MaxEntries {
					return fail("too many entries")
				}
				seen[id] = true
				current = &model.MindEntry{ID: id}
			case "next-recovery-id":
				n, err := strconv.Atoi(value)
				if err != nil || n < 1 {
					return fail("invalid next-recovery-id %q", value)
				}
				d.NextRecoveryID = n
			case "checkin":
				if _, err := time.Parse(time.DateOnly, value); err != nil {
					return fail("invalid check-in date %q", value)
				}
				if len(d.Checkins) >= MaxCheckins {
					return fail("too many check-ins")
				}
				for _, c := range d.Checkins {
					if c.Date == value {
						return fail("duplicate check-in %s", value)
					}
				}
				checkin = &model.DailyCheckin{Date: value}
			case "recovery":
				id, err := strconv.Atoi(value)
				if err != nil || id < 1 {
					return fail("invalid recovery ID %q", value)
				}
				if len(d.Recoveries) >= MaxRecoveries {
					return fail("too many recovery entries")
				}
				for _, r := range d.Recoveries {
					if r.ID == id {
						return fail("duplicate recovery %d", id)
					}
				}
				recovery = &model.RecoveryEntry{ID: id}
			default:
				return fail("unknown command %q", keyword)
			}
			continue
		}
		var err error
		switch {
		case current != nil:
			err = parseAttribute(current, keyword, value)
		case checkin != nil:
			err = parseCheckinAttribute(checkin, keyword, value)
		case recovery != nil:
			err = parseRecoveryAttribute(recovery, keyword, value)
		default:
			return fail("%q is outside an entry", keyword)
		}
		if err != nil {
			return fail("%v", err)
		}
	}
	if err := scanner.Err(); err != nil {
		return model.MindData{}, fmt.Errorf("read mind data: %w", err)
	}
	if version == 0 {
		return model.MindData{}, errors.New("missing header; not a NATT mind data file")
	}
	if err := finish(); err != nil {
		return model.MindData{}, err
	}
	for _, e := range d.Entries {
		d.NextID = max(d.NextID, e.ID+1)
	}
	d.NextID = max(d.NextID, 1)
	for _, r := range d.Recoveries {
		d.NextRecoveryID = max(d.NextRecoveryID, r.ID+1)
	}
	return migrate(d, version), nil
}

// migrate upgrades data read from an older format version. Version 1 is the
// later versions only add optional attributes and blocks, so older data is
// valid as it is; future formats add their steps here in order.
func migrate(d model.MindData, from int) model.MindData {
	_ = from
	return d
}

func parseAttribute(e *model.MindEntry, keyword, value string) error {
	quoted := func() (string, error) {
		s, err := strconv.Unquote(value)
		if err != nil {
			return "", fmt.Errorf("%s must be a quoted string", keyword)
		}
		return s, nil
	}
	switch keyword {
	case "type":
		t := model.MindType(value)
		if !validType(t) {
			return fmt.Errorf("invalid type %q", value)
		}
		e.Type = t
	case "status":
		switch s := model.MindStatus(value); s {
		case model.MindInbox, model.MindOpen, model.MindDone, model.MindResolved, model.MindDismissed:
			e.Status = s
		default:
			return fmt.Errorf("invalid status %q", value)
		}
	case "focus":
		if _, err := time.Parse(time.DateOnly, value); err != nil {
			return fmt.Errorf("invalid focus date %q", value)
		}
		e.Focus = value
	case "created", "updated", "completed":
		t, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return fmt.Errorf("invalid %s time %q", keyword, value)
		}
		switch keyword {
		case "created":
			e.CreatedAt = t.UTC()
		case "completed":
			e.CompletedAt = t.UTC()
		default:
			e.UpdatedAt = t.UTC()
		}
	case "title", "description":
		s, err := quoted()
		if err != nil {
			return err
		}
		if keyword == "title" {
			e.Title = s
		} else {
			e.Description = s
		}
	case "priority":
		switch p := model.TaskPriority(value); p {
		case model.PriorityLow, model.PriorityNormal, model.PriorityHigh:
			e.Priority = p
		default:
			return fmt.Errorf("invalid priority %q", value)
		}
	case "actionable":
		switch a := model.MindActionable(value); a {
		case model.ActionableYes, model.ActionableNo:
			e.Actionable = a
		default:
			return fmt.Errorf("invalid actionable %q", value)
		}
	case "control":
		switch c := model.MindControl(value); c {
		case model.ControlAct, model.ControlInfluence, model.ControlNone:
			e.Control = c
		default:
			return fmt.Errorf("invalid control %q", value)
		}
	case "due":
		if _, err := time.Parse(time.DateOnly, value); err != nil {
			return fmt.Errorf("invalid due date %q", value)
		}
		e.Due = value
	case "tag", "note":
		s, err := quoted()
		if err != nil {
			return err
		}
		if keyword == "tag" {
			e.Tags = append(e.Tags, s)
		} else {
			e.Notes = append(e.Notes, s)
		}
	case "task":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 {
			return fmt.Errorf("invalid task ID %q", value)
		}
		e.TaskID = n
	default:
		return fmt.Errorf("unknown attribute %q", keyword)
	}
	return nil
}

func validType(t model.MindType) bool {
	for _, known := range Types {
		if t == known {
			return true
		}
	}
	return false
}

func parseCheckinAttribute(c *model.DailyCheckin, keyword, value string) error {
	if keyword == "note" {
		s, err := strconv.Unquote(value)
		if err != nil {
			return fmt.Errorf("note must be a quoted string")
		}
		c.Note = s
		return nil
	}
	level := Level(c, keyword)
	if level == nil {
		return fmt.Errorf("unknown attribute %q", keyword)
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > 5 {
		return fmt.Errorf("invalid %s level %q", keyword, value)
	}
	*level = n
	return nil
}

func parseRecoveryAttribute(r *model.RecoveryEntry, keyword, value string) error {
	switch keyword {
	case "date":
		if _, err := time.Parse(time.DateOnly, value); err != nil {
			return fmt.Errorf("invalid date %q", value)
		}
		r.Date = value
	case "type":
		switch t := model.RecoveryType(value); t {
		case model.RecoveryBreak, model.RecoveryDowntime, model.RecoveryStop:
			r.Type = t
		default:
			return fmt.Errorf("invalid recovery type %q", value)
		}
	case "status":
		switch st := model.RecoveryStatus(value); st {
		case model.RecoveryPlanned, model.RecoveryTaken:
			r.Status = st
		default:
			return fmt.Errorf("invalid recovery status %q", value)
		}
	case "created":
		t, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return fmt.Errorf("invalid created time %q", value)
		}
		r.CreatedAt = t.UTC()
	case "time":
		clock, err := ParseClock(value)
		if err != nil {
			return err
		}
		r.Time = clock
	case "minutes":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > maxMinutes {
			return fmt.Errorf("invalid minutes %q", value)
		}
		r.Minutes = n
	case "note":
		s, err := strconv.Unquote(value)
		if err != nil {
			return fmt.Errorf("note must be a quoted string")
		}
		r.Note = s
	default:
		return fmt.Errorf("unknown attribute %q", keyword)
	}
	return nil
}
