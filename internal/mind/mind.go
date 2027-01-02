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
