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
			Focus: "2027-01-02", CompletedAt: testTime.Add(2 * time.Hour),
			CreatedAt: testTime, UpdatedAt: testTime.Add(time.Hour)},
		{ID: 1, Title: "plain", Type: model.MindThought, Status: model.MindInbox, CreatedAt: testTime, UpdatedAt: testTime},
	}}
	text := Format(d)
	if !strings.HasPrefix(text, "! natt-mind version 3\n") {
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
		"newer version": "! natt-mind version 4\n",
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

func inboxOf(t *testing.T, typ model.MindType) (model.MindData, int) {
	t.Helper()
	var d model.MindData
	e, err := Capture(&d, "item", typ, testTime)
	if err != nil {
		t.Fatal(err)
	}
	return d, e.ID
}

func TestClassify(t *testing.T) {
	d, id := inboxOf(t, model.MindThought)
	later := testTime.Add(time.Hour)
	err := Classify(&d, id, Classification{Type: model.MindTask, Actionable: model.ActionableYes, Control: model.ControlAct, Tags: []string{"home"}, TaskID: 42}, later)
	e := d.Entries[0]
	if err != nil || e.Status != model.MindOpen || e.TaskID != 42 || e.Type != model.MindTask || e.Tags[0] != "home" || !e.UpdatedAt.Equal(later) || !e.CreatedAt.Equal(testTime) {
		t.Fatalf("task classification: %+v, %v", e, err)
	}
	if err := Classify(&d, id, Classification{Type: model.MindTask, Actionable: model.ActionableYes, Control: model.ControlAct}, later); err == nil {
		t.Fatal("entry was processed twice")
	}

	cases := []struct {
		name string
		typ  model.MindType
		c    Classification
		want model.MindStatus
	}{
		{"worry stays open", model.MindWorry, Classification{Type: model.MindWorry, Actionable: model.ActionableNo, Control: model.ControlNone}, model.MindOpen},
		{"idea kept", model.MindIdea, Classification{Type: model.MindIdea, Actionable: model.ActionableNo, Control: model.ControlAct, Keep: true}, model.MindOpen},
		{"thought dismissed", model.MindThought, Classification{Type: model.MindThought, Actionable: model.ActionableNo, Control: model.ControlNone}, model.MindDismissed},
		{"actionable without task", model.MindThought, Classification{Type: model.MindThought, Actionable: model.ActionableYes, Control: model.ControlAct}, model.MindOpen},
	}
	for _, tc := range cases {
		d, id := inboxOf(t, tc.typ)
		if err := Classify(&d, id, tc.c, later); err != nil || d.Entries[0].Status != tc.want {
			t.Errorf("%s: %+v, %v", tc.name, d.Entries[0], err)
		}
	}
	for name, c := range map[string]Classification{
		"no actionable":       {Type: model.MindTask, Control: model.ControlAct},
		"worry no control":    {Type: model.MindWorry, Actionable: model.ActionableNo},
		"bad type":            {Type: "x", Actionable: model.ActionableNo, Control: model.ControlAct},
		"uncontrollable todo": {Type: model.MindTask, Actionable: model.ActionableYes, Control: model.ControlNone},
		"task for non-action": {Type: model.MindWorry, Actionable: model.ActionableNo, Control: model.ControlAct, TaskID: 1},
	} {
		d, id := inboxOf(t, model.MindThought)
		if err := Classify(&d, id, c, later); err == nil || d.Entries[0].Status != model.MindInbox {
			t.Errorf("%s: accepted (%+v)", name, d.Entries[0])
		}
	}
	if err := Classify(&d, 99, Classification{}, later); err == nil {
		t.Fatal("missing entry accepted")
	}
}

func TestWorries(t *testing.T) {
	var d model.MindData
	for _, typ := range []model.MindType{model.MindWorry, model.MindWorry, model.MindIdea, model.MindWorry} {
		if _, err := Capture(&d, "x", typ, testTime); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetWorryStatus(&d, 2, model.MindResolved, testTime); err != nil {
		t.Fatal(err)
	}
	if err := SetWorryStatus(&d, 3, model.MindResolved, testTime); err == nil {
		t.Fatal("non-worry accepted")
	}
	if err := SetWorryStatus(&d, 1, model.MindOpen, testTime); err == nil {
		t.Fatal("reopening an open worry accepted")
	}
	if err := SetWorryStatus(&d, 2, model.MindOpen, testTime); err != nil {
		t.Fatal(err)
	}
	if err := SetWorryStatus(&d, 1, model.MindDismissed, testTime); err != nil {
		t.Fatal(err)
	}
	if open, all := Worries(d, false), Worries(d, true); len(open) != 2 || len(all) != 3 || open[0].ID != 2 {
		t.Fatalf("open=%+v all=%+v", open, all)
	}
}

func TestAddNote(t *testing.T) {
	d, id := inboxOf(t, model.MindWorry)
	if err := AddNote(&d, id, "  talked to Anna ", testTime); err != nil || d.Entries[0].Notes[0] != "talked to Anna" {
		t.Fatalf("%+v, %v", d.Entries[0], err)
	}
	if AddNote(&d, id, " ", testTime) != ErrEmpty || AddNote(&d, 9, "x", testTime) == nil || AddNote(&d, id, "a\x00b", testTime) == nil {
		t.Fatal("invalid notes accepted")
	}
}

func TestParseControl(t *testing.T) {
	for word, want := range map[string]model.MindControl{"1": model.ControlAct, "2": model.ControlInfluence, "3": model.ControlNone, "NONE": model.ControlNone} {
		if got, err := ParseControl(word); err != nil || got != want {
			t.Errorf("%q: %q, %v", word, got, err)
		}
	}
	if _, err := ParseControl("4"); err == nil {
		t.Fatal("4 accepted")
	}
}

func TestParseUpgradesVersion1(t *testing.T) {
	text := "! natt-mind version 1\n!\nnext-id 2\n!\nentry 1\n type idea\n status open\n created 2027-01-02T10:04:00Z\n updated 2027-01-02T10:04:00Z\n title \"old\"\n!\n"
	d, err := Parse(strings.NewReader(text))
	if err != nil || len(d.Entries) != 1 || d.Entries[0].Title != "old" {
		t.Fatalf("%+v, %v", d, err)
	}
	if !strings.HasPrefix(Format(d), "! natt-mind version 3\n") {
		t.Fatal("data was not written in the current format")
	}
}

func openEntries(t *testing.T, types ...model.MindType) model.MindData {
	t.Helper()
	var d model.MindData
	for _, typ := range types {
		e, err := Capture(&d, "item", typ, testTime)
		if err != nil {
			t.Fatal(err)
		}
		act := model.ActionableYes
		if typ == model.MindWorry {
			act = model.ActionableNo
		}
		if err := Classify(&d, e.ID, Classification{Type: typ, Actionable: act, Control: model.ControlAct}, testTime); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func TestFocusLimitAndRules(t *testing.T) {
	d := openEntries(t, model.MindTask, model.MindTask, model.MindTask, model.MindTask, model.MindWorry)
	const day = "2027-01-02"
	for id := 1; id <= FocusLimit; id++ {
		if err := AddFocus(&d, id, day, testTime); err != nil {
			t.Fatal(err)
		}
	}
	if err := AddFocus(&d, 4, day, testTime); err != ErrFocusFull {
		t.Fatalf("limit: %v", err)
	}
	if err := AddFocus(&d, 1, day, testTime); err == nil {
		t.Fatal("duplicate focus accepted")
	}
	if err := Complete(&d, 1, testTime); err != nil {
		t.Fatal(err)
	}
	if err := AddFocus(&d, 4, day, testTime); err != ErrFocusFull {
		t.Fatal("finishing a priority must not free a slot")
	}
	if err := RemoveFocus(&d, 2, day, testTime); err != nil {
		t.Fatal(err)
	}
	if err := AddFocus(&d, 4, day, testTime); err != nil {
		t.Fatal(err)
	}
	if err := AddFocus(&d, 5, "2027-01-03", testTime); err == nil {
		t.Fatal("worry accepted as a priority")
	}
	if got := Focus(d, "2027-01-03"); len(got) != 0 {
		t.Fatalf("focus carried over to the next day: %+v", got)
	}
	inbox, _ := Capture(&d, "new", model.MindTask, testTime)
	if err := AddFocus(&d, inbox.ID, "2027-01-03", testTime); err == nil {
		t.Fatal("inbox entry accepted as a priority")
	}
}

func TestNextDeferDone(t *testing.T) {
	d := openEntries(t, model.MindTask, model.MindTask, model.MindIdea)
	const day = "2027-01-02"
	if e, focused, ok := Next(d, day); !ok || focused || e.ID != 1 {
		t.Fatalf("next: %+v %v %v", e, focused, ok)
	}
	if err := AddFocus(&d, 2, day, testTime); err != nil {
		t.Fatal(err)
	}
	if e, focused, ok := Next(d, day); !ok || !focused || e.ID != 2 {
		t.Fatalf("focused next: %+v %v %v", e, focused, ok)
	}
	if err := Defer(&d, 2, day, day, testTime); err == nil {
		t.Fatal("defer to today accepted")
	}
	if err := Defer(&d, 2, "2027-01-09", day, testTime); err != nil || Find(&d, 2).Focus != "" || Find(&d, 2).Due != "2027-01-09" {
		t.Fatalf("defer: %+v, %v", Find(&d, 2), err)
	}
	if e, _, _ := Next(d, day); e.ID != 1 {
		t.Fatalf("deferred entry suggested: %+v", e)
	}
	if err := Complete(&d, 1, testTime); err != nil || Complete(&d, 1, testTime) == nil {
		t.Fatal("complete")
	}
	if n := CompletedOn(d, testTime); n != 1 {
		t.Fatalf("completed today = %d", n)
	}
	if n := CompletedOn(d, testTime.AddDate(0, 0, 1)); n != 0 {
		t.Fatalf("completed tomorrow = %d", n)
	}
	w := openEntries(t, model.MindWorry)
	if err := Complete(&w, 1, testTime); err == nil {
		t.Fatal("worry completed as a task")
	}
}

func TestParseDate(t *testing.T) {
	for word, want := range map[string]string{"tomorrow": "2027-01-03", "+7": "2027-01-09", "2027-03-01": "2027-03-01"} {
		if got, err := ParseDate(word, testTime); err != nil || got != want {
			t.Errorf("%q: %q, %v", word, got, err)
		}
	}
	for _, word := range []string{"", "+0", "soon", "2027-02-30"} {
		if _, err := ParseDate(word, testTime); err == nil {
			t.Errorf("%q accepted", word)
		}
	}
}
