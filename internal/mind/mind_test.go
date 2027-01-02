package mind

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

var testTime = time.Date(2027, 1, 2, 10, 4, 0, 0, time.UTC)

func TestCapture(t *testing.T) {
	var d model.MindData
	e, err := Capture(&d, "  Need to call\tthe electrician ", "", testTime)
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != 1 || e.Title != "Need to call the electrician" || e.Type != model.MindThought || e.Status != model.MindInbox || d.NextID != 2 {
		t.Fatalf("unexpected entry %+v, next %d", e, d.NextID)
	}
	if _, err := Capture(&d, "   ", "", testTime); err != ErrEmpty {
		t.Fatalf("blank capture: %v", err)
	}
	if _, err := Capture(&d, "bad\x1b[31m", "", testTime); err == nil {
		t.Fatal("control characters were accepted")
	}
	if _, err := Capture(&d, strings.Repeat("x", MaxTitleRunes+1), "", testTime); err == nil {
		t.Fatal("overlong text was accepted")
	}
	if len(d.Entries) != 1 {
		t.Fatalf("failed captures changed the data: %+v", d.Entries)
	}
	d.NextID = 1
	if e, _ := Capture(&d, "second", model.MindWorry, testTime); e.ID != 2 {
		t.Fatalf("ID reused: %d", e.ID)
	}
	d.Entries = make([]model.MindEntry, MaxEntries)
	if _, err := Capture(&d, "one more", "", testTime); err == nil {
		t.Fatal("entry limit not enforced")
	}
}

func TestParseType(t *testing.T) {
	for word, want := range map[string]model.MindType{"1": model.MindTask, "2": model.MindWorry, "i": model.MindIdea, "Thought": model.MindThought, "4": model.MindThought} {
		if got, err := ParseType(word); err != nil || got != want {
			t.Errorf("%q: %q, %v", word, got, err)
		}
	}
	for _, word := range []string{"", "0", "5", "x"} {
		if _, err := ParseType(word); err == nil {
			t.Errorf("%q accepted", word)
		}
	}
}

func TestInboxOrder(t *testing.T) {
	d := model.MindData{Entries: []model.MindEntry{
		{ID: 3, Status: model.MindInbox}, {ID: 2, Status: model.MindOpen}, {ID: 1, Status: model.MindInbox},
	}}
	inbox := Inbox(d)
	if len(inbox) != 2 || inbox[0].ID != 1 || inbox[1].ID != 3 {
		t.Fatalf("inbox: %+v", inbox)
	}
}

func TestFormatParseRoundTrip(t *testing.T) {
	d := model.MindData{NextID: 9, Entries: []model.MindEntry{
		{ID: 2, Title: "Line with \"quotes\", a \\ and unicode åäö", Type: model.MindWorry, Status: model.MindOpen,
			Description: "multi\nline", Priority: model.PriorityHigh, Actionable: model.ActionableNo, Control: model.ControlInfluence,
			Due: "2027-02-01", Tags: []string{"home", "money"}, Notes: []string{"first", "second"}, TaskID: 42,
			CreatedAt: testTime, UpdatedAt: testTime.Add(time.Hour)},
		{ID: 1, Title: "plain", Type: model.MindThought, Status: model.MindInbox, CreatedAt: testTime, UpdatedAt: testTime},
	}}
	text := Format(d)
	if !strings.HasPrefix(text, "! natt-mind version 1\n") {
		t.Fatalf("header: %q", text)
	}
	got, err := Parse(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	if got.NextID != 9 || len(got.Entries) != 2 || got.Entries[0].ID != 1 {
		t.Fatalf("parsed: %+v", got)
	}
	if !reflect.DeepEqual(got.Entries[1], d.Entries[0]) {
		t.Fatalf("round trip mismatch:\n%+v\n%+v", got.Entries[1], d.Entries[0])
	}
	if Format(got) != text {
		t.Fatal("format is not stable")
	}
}

func TestParseRejectsBadInput(t *testing.T) {
	const header = "! natt-mind version 1\n"
	const entry = "entry 1\n type thought\n status inbox\n created 2027-01-02T10:04:00Z\n updated 2027-01-02T10:04:00Z\n title \"x\"\n"
	for name, input := range map[string]string{
		"empty":         "",
		"no header":     "entry 1\n",
		"newer version": "! natt-mind version 2\n",
		"unknown":       header + "bogus 1\n",
		"outside":       header + " type thought\n",
		"duplicate":     header + entry + "!\n" + entry,
		"bad type":      header + "entry 1\n type nope\n",
		"bad time":      header + "entry 1\n created yesterday\n",
		"unquoted":      header + "entry 1\n title hello\n",
		"incomplete":    header + "entry 1\n type thought\n!\n",
		"bad due":       header + entry + " due tomorrow\n",
		"bad attribute": header + entry + " colour red\n",
	} {
		if _, err := Parse(strings.NewReader(input)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	d, err := Parse(strings.NewReader(header + "\n" + entry))
	if err != nil || len(d.Entries) != 1 || d.NextID != 2 {
		t.Fatalf("valid file: %+v, %v", d, err)
	}
}
