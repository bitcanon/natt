package mind

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

// FocusLimit is the number of priorities allowed per day. It is deliberately
// small: a short list is one the user can actually finish.
const FocusLimit = 3

// ErrFocusFull is returned when the day already has FocusLimit priorities.
var ErrFocusFull = fmt.Errorf("today's focus already has %d items", FocusLimit)

// Date returns the local calendar date of t in the form used by Focus and Due.
func Date(t time.Time) string { return t.Format(time.DateOnly) }

// ParseDate resolves YYYY-MM-DD, "tomorrow" or "+N" (days from now).
func ParseDate(word string, now time.Time) (string, error) {
	word = strings.ToLower(strings.TrimSpace(word))
	switch {
	case word == "tomorrow":
		return Date(now.AddDate(0, 0, 1)), nil
	case strings.HasPrefix(word, "+"):
		n, err := strconv.Atoi(word[1:])
		if err != nil || n < 1 || n > 3650 {
			return "", fmt.Errorf("invalid number of days %q", word)
		}
		return Date(now.AddDate(0, 0, n)), nil
	}
	t, err := time.Parse(time.DateOnly, word)
	if err != nil {
		return "", fmt.Errorf("invalid date %q; use YYYY-MM-DD, tomorrow or +<days>", word)
	}
	return Date(t), nil
}

func byID(entries []model.MindEntry) {
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
}

// Focus returns the entries chosen as priorities on date, including those
// already finished, oldest first.
func Focus(d model.MindData, date string) []model.MindEntry {
	var list []model.MindEntry
	for _, e := range d.Entries {
		if e.Focus == date && (e.Status == model.MindOpen || e.Status == model.MindDone) {
			list = append(list, e)
		}
	}
	byID(list)
	return list
}

// canFocus reports whether an entry is a candidate for daily focus.
func canFocus(e *model.MindEntry) error {
	switch {
	case e.Status == model.MindInbox:
		return fmt.Errorf("entry %d is still in the inbox; process it first", e.ID)
	case e.Status != model.MindOpen:
		return fmt.Errorf("entry %d is already %s", e.ID, e.Status)
	case e.Type == model.MindWorry:
		return fmt.Errorf("entry %d is a worry; worries are not daily priorities", e.ID)
	}
	return nil
}

// AddFocus makes an entry one of the priorities for date.
func AddFocus(d *model.MindData, id int, date string, now time.Time) error {
	e := Find(d, id)
	if e == nil {
		return fmt.Errorf("entry %d not found", id)
	}
	if err := canFocus(e); err != nil {
		return err
	}
	if e.Focus == date {
		return fmt.Errorf("entry %d is already in today's focus", id)
	}
	if len(Focus(*d, date)) >= FocusLimit {
		return ErrFocusFull
	}
	e.Focus = date
	e.UpdatedAt = now.UTC().Truncate(time.Second)
	return nil
}

// RemoveFocus takes an open entry out of the priorities for date.
func RemoveFocus(d *model.MindData, id int, date string, now time.Time) error {
	e := Find(d, id)
	if e == nil || e.Focus != date || e.Status != model.MindOpen {
		return fmt.Errorf("entry %d is not an open item in today's focus", id)
	}
	e.Focus = ""
	e.UpdatedAt = now.UTC().Truncate(time.Second)
	return nil
}

// Next suggests a single next step: an unfinished priority for today, else the
// open actionable entry that is due soonest, else the oldest one. Entries
// deferred to a later date are not suggested.
func Next(d model.MindData, date string) (entry model.MindEntry, focused, ok bool) {
	for _, e := range Focus(d, date) {
		if e.Status == model.MindOpen {
			return e, true, true
		}
	}
	var best *model.MindEntry
	for i := range d.Entries {
		e := &d.Entries[i]
		if e.Status != model.MindOpen || e.Type == model.MindWorry || e.Actionable != model.ActionableYes && e.Type != model.MindTask {
			continue
		}
		if e.Due > date {
			continue
		}
		if best == nil || e.Due != "" && (best.Due == "" || e.Due < best.Due) {
			best = e
		}
	}
	if best == nil {
		return model.MindEntry{}, false, false
	}
	return *best, false, true
}

// Defer moves an entry to a later date, dropping it from today's focus.
func Defer(d *model.MindData, id int, due, today string, now time.Time) error {
	e := Find(d, id)
	if e == nil {
		return fmt.Errorf("entry %d not found", id)
	}
	if e.Status != model.MindOpen {
		return fmt.Errorf("entry %d is not open", id)
	}
	if due <= today {
		return errors.New("choose a date after today")
	}
	e.Due = due
	if e.Focus >= today {
		e.Focus = ""
	}
	e.UpdatedAt = now.UTC().Truncate(time.Second)
	return nil
}

// Complete marks an actionable entry as done.
func Complete(d *model.MindData, id int, now time.Time) error {
	e := Find(d, id)
	if e == nil {
		return fmt.Errorf("entry %d not found", id)
	}
	switch {
	case e.Status == model.MindInbox:
		return fmt.Errorf("entry %d is still in the inbox; process it first", id)
	case e.Type == model.MindWorry:
		return fmt.Errorf("entry %d is a worry; use: worries resolve %d", id, id)
	case e.Status != model.MindOpen:
		return fmt.Errorf("entry %d is already %s", id, e.Status)
	}
	e.Status = model.MindDone
	e.CompletedAt = now.UTC().Truncate(time.Second)
	e.UpdatedAt = e.CompletedAt
	return nil
}

// CompletedOn counts entries finished on the local date of day.
func CompletedOn(d model.MindData, day time.Time) int {
	n := 0
	for _, e := range d.Entries {
		if e.Status == model.MindDone && !e.CompletedAt.IsZero() && Date(e.CompletedAt.In(day.Location())) == Date(day) {
			n++
		}
	}
	return n
}
