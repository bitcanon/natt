// Package mind implements Mind Management: capturing and organising what
// occupies a user's mind, kept separate from the running configuration.
package mind

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bitcanon/natt/internal/model"
)

const (
	// MaxEntries bounds the data set so a runaway script cannot fill the disk.
	MaxEntries = 5000
	// MaxTitleRunes bounds a single captured line.
	MaxTitleRunes = 500
)

// Types lists the entry types in the order they are offered to the user.
var Types = []model.MindType{model.MindTask, model.MindWorry, model.MindIdea, model.MindThought}

// ErrEmpty reports that there was nothing to capture.
var ErrEmpty = errors.New("nothing to capture")

// CleanText normalises one line of free text. Tabs become spaces and other
// control characters are rejected so stored data stays one line per value.
func CleanText(text string) (string, error) {
	if !utf8.ValidString(text) {
		return "", errors.New("text is not valid UTF-8")
	}
	var b strings.Builder
	for _, r := range text {
		switch {
		case r == '\t':
			b.WriteByte(' ')
		case unicode.IsControl(r):
			return "", errors.New("text contains control characters")
		default:
			b.WriteRune(r)
		}
	}
	text = strings.TrimSpace(b.String())
	if utf8.RuneCountInString(text) > MaxTitleRunes {
		return "", fmt.Errorf("text is too long (maximum %d characters)", MaxTitleRunes)
	}
	return text, nil
}

// ParseType resolves a number (1-4) or a unique name prefix to an entry type.
func ParseType(word string) (model.MindType, error) {
	word = strings.ToLower(strings.TrimSpace(word))
	if len(word) == 1 && word[0] >= '1' && int(word[0]-'0') <= len(Types) {
		return Types[word[0]-'1'], nil
	}
	if word != "" {
		for _, t := range Types {
			if strings.HasPrefix(string(t), word) {
				return t, nil
			}
		}
	}
	return "", fmt.Errorf("unknown category %q; choose 1-%d", word, len(Types))
}

// Capture adds a new inbox entry and returns it. It changes d only on success.
func Capture(d *model.MindData, text string, typ model.MindType, now time.Time) (model.MindEntry, error) {
	text, err := CleanText(text)
	if err != nil {
		return model.MindEntry{}, err
	}
	if text == "" {
		return model.MindEntry{}, ErrEmpty
	}
	if len(d.Entries) >= MaxEntries {
		return model.MindEntry{}, fmt.Errorf("mind data is full (%d entries); clear some entries first", MaxEntries)
	}
	if typ == "" {
		typ = model.MindThought
	}
	id := max(d.NextID, 1)
	for _, e := range d.Entries {
		id = max(id, e.ID+1)
	}
	now = now.UTC().Truncate(time.Second)
	entry := model.MindEntry{ID: id, Title: text, Type: typ, Status: model.MindInbox, CreatedAt: now, UpdatedAt: now}
	d.Entries = append(d.Entries, entry)
	d.NextID = id + 1
	return entry, nil
}

// Inbox returns the unprocessed entries, oldest first.
func Inbox(d model.MindData) []model.MindEntry {
	var inbox []model.MindEntry
	for _, e := range d.Entries {
		if e.Status == model.MindInbox {
			inbox = append(inbox, e)
		}
	}
	sort.SliceStable(inbox, func(i, j int) bool { return inbox[i].ID < inbox[j].ID })
	return inbox
}

// Find returns the entry with the given ID, or nil.
func Find(d *model.MindData, id int) *model.MindEntry {
	for i := range d.Entries {
		if d.Entries[i].ID == id {
			return &d.Entries[i]
		}
	}
	return nil
}

// ParseControl resolves a number (1-3) or a name to a controllability level.
func ParseControl(word string) (model.MindControl, error) {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "1", "act":
		return model.ControlAct, nil
	case "2", "influence":
		return model.ControlInfluence, nil
	case "3", "none":
		return model.ControlNone, nil
	}
	return "", fmt.Errorf("unknown answer %q; choose 1, 2 or 3", strings.TrimSpace(word))
}

// Classification is the outcome of processing an inbox entry.
type Classification struct {
	Type       model.MindType
	Actionable model.MindActionable
	Control    model.MindControl
	// Keep applies to entries that are neither worries nor actionable: true
	// keeps them open, false dismisses them.
	Keep bool
	Tags []string
	// TaskID links the entry to a task created from it; zero means none.
	TaskID int
}

// Classify records the result of processing an inbox entry. Worries are
// always kept open, and are never turned into tasks on their own: a link is
// set only when the caller passes a TaskID the user asked for.
func Classify(d *model.MindData, id int, c Classification, now time.Time) error {
	e := Find(d, id)
	if e == nil {
		return fmt.Errorf("entry %d not found", id)
	}
	if e.Status != model.MindInbox {
		return fmt.Errorf("entry %d has already been processed", id)
	}
	if !validType(c.Type) {
		return fmt.Errorf("invalid category %q", c.Type)
	}
	if c.Actionable != model.ActionableYes && c.Actionable != model.ActionableNo {
		return errors.New("decide whether the entry is actionable")
	}
	switch c.Control {
	case model.ControlAct, model.ControlInfluence, model.ControlNone:
	case "":
		if c.Type == model.MindWorry {
			return errors.New("decide how much control you have")
		}
	default:
		return fmt.Errorf("invalid control %q", c.Control)
	}
	if c.Actionable == model.ActionableYes && c.Control == model.ControlNone {
		return errors.New("an entry outside your control cannot be actionable")
	}
	if c.TaskID != 0 && c.Actionable != model.ActionableYes {
		return errors.New("only actionable entries can be linked to a task")
	}
	e.Type, e.Actionable, e.Control, e.TaskID = c.Type, c.Actionable, c.Control, c.TaskID
	e.Tags = append([]string(nil), c.Tags...)
	e.Status = model.MindOpen
	if c.Type != model.MindWorry && c.Actionable == model.ActionableNo && !c.Keep {
		e.Status = model.MindDismissed
	}
	e.UpdatedAt = now.UTC().Truncate(time.Second)
	return nil
}

// Worries returns worries that are unprocessed or open, oldest first. With
// all set, resolved and dismissed worries are included.
func Worries(d model.MindData, all bool) []model.MindEntry {
	var worries []model.MindEntry
	for _, e := range d.Entries {
		if e.Type != model.MindWorry {
			continue
		}
		if all || e.Status == model.MindInbox || e.Status == model.MindOpen {
			worries = append(worries, e)
		}
	}
	sort.SliceStable(worries, func(i, j int) bool { return worries[i].ID < worries[j].ID })
	return worries
}

// SetWorryStatus resolves, dismisses or reopens a worry.
func SetWorryStatus(d *model.MindData, id int, status model.MindStatus, now time.Time) error {
	e := Find(d, id)
	if e == nil || e.Type != model.MindWorry {
		return fmt.Errorf("worry %d not found", id)
	}
	switch status {
	case model.MindResolved, model.MindDismissed:
	case model.MindOpen:
		if e.Status == model.MindOpen || e.Status == model.MindInbox {
			return fmt.Errorf("worry %d is already open", id)
		}
	default:
		return fmt.Errorf("invalid worry status %q", status)
	}
	e.Status = status
	e.UpdatedAt = now.UTC().Truncate(time.Second)
	return nil
}

// AddNote appends a note to an entry.
func AddNote(d *model.MindData, id int, text string, now time.Time) error {
	text, err := CleanText(text)
	if err != nil {
		return err
	}
	if text == "" {
		return ErrEmpty
	}
	e := Find(d, id)
	if e == nil {
		return fmt.Errorf("entry %d not found", id)
	}
	if len(e.Notes) >= 100 {
		return errors.New("entry has too many notes")
	}
	e.Notes = append(e.Notes, text)
	e.UpdatedAt = now.UTC().Truncate(time.Second)
	return nil
}
