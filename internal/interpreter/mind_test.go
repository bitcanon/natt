package interpreter

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

type memoryMind map[string]*model.MindData

func (m memoryMind) ReadMind(user string) (model.MindData, error) {
	if d := m[user]; d != nil {
		return d.Clone(), nil
	}
	return model.MindData{NextID: 1}, nil
}

func (m memoryMind) UpdateMind(user string, change func(*model.MindData) error) error {
	d, _ := m.ReadMind(user)
	if err := change(&d); err != nil {
		return err
	}
	m[user] = &d
	return nil
}

func newMindSession(t *testing.T) (*Session, memoryMind) {
	t.Helper()
	store := memoryMind{}
	s := New(nruntime.New(model.Default()), "v1")
	s.SetMindStore(store)
	return s, store
}

func run(t *testing.T, s *Session, line string) string {
	t.Helper()
	result, err := s.Execute(line)
	if err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	return result.Output
}

func TestMindModeAndPrompt(t *testing.T) {
	s, _ := newMindSession(t)
	run(t, s, "mind")
	if got := s.Prompt(); got != "NATT(mind)# " {
		t.Fatalf("prompt: %q", got)
	}
	help := s.ContextHelp("")
	var names []string
	for _, c := range help {
		names = append(names, c.Value)
	}
	for _, want := range []string{"capture", "dump", "inbox", "exit"} {
		if !strings.Contains(strings.Join(names, " "), want) {
			t.Errorf("help lacks %q: %v", want, names)
		}
	}
	if _, err := s.Execute("configure terminal"); err == nil {
		t.Fatal("configure terminal is available in mind mode")
	}
	run(t, s, "exit")
	if got := s.Prompt(); got != "NATT# " {
		t.Fatalf("prompt after exit: %q", got)
	}
	if _, err := s.Execute("mind extra"); err == nil {
		t.Fatal("mind accepted arguments")
	}
	bare := New(nruntime.New(model.Default()), "v1")
	run(t, bare, "mind")
	if _, err := bare.Execute("capture x"); err == nil {
		t.Fatal("capture works without storage")
	}
}

func TestMindCaptureInteractive(t *testing.T) {
	s, store := newMindSession(t)
	run(t, s, "mind")
	run(t, s, "capture")
	if !s.InputPending() || s.Prompt() != "What is on your mind? > " {
		t.Fatalf("pending=%v prompt=%q", s.InputPending(), s.Prompt())
	}
	// Input that looks like commands is text while a question is pending.
	out := run(t, s, "exit | configure")
	if !strings.Contains(out, "1. Task") || !strings.Contains(out, "4. Thought") {
		t.Fatalf("categories not offered: %q", out)
	}
	if _, err := s.Execute("9"); err == nil || !s.InputPending() {
		t.Fatalf("invalid category: %v, pending=%v", err, s.InputPending())
	}
	if out := run(t, s, "worry"); !strings.Contains(out, "Captured #1") {
		t.Fatalf("confirmation: %q", out)
	}
	if s.InputPending() || s.Prompt() != "NATT(mind)# " {
		t.Fatalf("still pending: %q", s.Prompt())
	}
	e := store[""].Entries[0]
	if e.Title != "exit | configure" || e.Type != model.MindWorry || e.Status != model.MindInbox {
		t.Fatalf("entry: %+v", e)
	}

	run(t, s, "cap")
	run(t, s, "default category")
	run(t, s, "")
	if got := store[""].Entries[1]; got.Type != model.MindThought {
		t.Fatalf("default category: %+v", got)
	}

	run(t, s, "capture")
	if out := run(t, s, "  "); !strings.Contains(out, "Nothing captured") || s.InputPending() {
		t.Fatalf("empty capture: %q pending=%v", out, s.InputPending())
	}
	run(t, s, "capture")
	if msg := s.CancelInput(); msg == "" || s.InputPending() || len(store[""].Entries) != 2 {
		t.Fatalf("cancel: %q", msg)
	}
}

func TestMindCompletionPreviewDoesNotWrite(t *testing.T) {
	s, store := newMindSession(t)
	run(t, s, "mind")
	if !s.CanExecute("capture something") || !s.CanExecute("dump") || len(store) != 0 {
		t.Fatalf("preview wrote data: %v", store)
	}
}

func TestMindCaptureKeepsRawText(t *testing.T) {
	s, store := newMindSession(t)
	run(t, s, "mind")
	for _, text := range []string{`don't forget "milk"`, "call A | B", `back\slash`} {
		run(t, s, "capture "+text)
	}
	var got []string
	for _, e := range store[""].Entries {
		got = append(got, e.Title)
	}
	want := []string{`don't forget "milk"`, "call A | B", `back\slash`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got %q", got)
	}
	if _, err := s.Execute("capture bad\x1btext"); err == nil {
		t.Fatal("control characters accepted")
	}
}

func TestMindDump(t *testing.T) {
	s, store := newMindSession(t)
	run(t, s, "mind")
	run(t, s, "dump")
	for _, line := range []string{"buy milk", "", "worry about money", "no"} {
		run(t, s, line)
	}
	if n := len(store[""].Entries); n != 3 {
		t.Fatalf("lines are saved as they are typed, got %d entries", n)
	}
	if out := run(t, s, "."); !strings.Contains(out, "Captured 3 items") || s.InputPending() {
		t.Fatalf("summary: %q", out)
	}
	run(t, s, "dump")
	run(t, s, "one")
	if msg := s.CancelInput(); !strings.Contains(msg, "Captured 1 item") {
		t.Fatalf("cancel message: %q", msg)
	}
}

func TestMindInboxAndShow(t *testing.T) {
	s, _ := newMindSession(t)
	run(t, s, "mind")
	if out := run(t, s, "inbox"); !strings.Contains(out, "Inbox is empty") {
		t.Fatalf("empty inbox: %q", out)
	}
	run(t, s, "capture Call the electrician")
	run(t, s, "capture Plan holiday")
	out := run(t, s, "inbox")
	for _, want := range []string{"TITLE", "Call the electrician", "Plan holiday", "thought", "Total: 2 items"} {
		if !strings.Contains(out, want) {
			t.Errorf("inbox lacks %q:\n%s", want, out)
		}
	}
	run(t, s, "end")
	if shown := run(t, s, "show mind inbox"); shown != out {
		t.Fatalf("show mind inbox differs:\n%s\n%s", shown, out)
	}
	result, err := s.Execute("show mind inbox")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := json.Marshal(result.Data); err != nil || len(result.Data.([]MindEntryData)) != 2 {
		t.Fatalf("data: %#v, %v", result.Data, err)
	}
	if _, err := s.Execute("show mind nonsense"); err == nil {
		t.Fatal("unknown show mind argument accepted")
	}
	if got := s.Complete("show mind "); len(got) != 1 || got[0] != "inbox" {
		t.Fatalf("completion: %v", got)
	}
}

func TestMindDataIsPrivatePerUser(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{
		{Name: "alice", Privilege: model.PrivilegeUser},
		{Name: "bob", Privilege: model.PrivilegeReadOnly},
	}
	r := nruntime.New(cfg)
	store := memoryMind{}
	open := func(user string) *Session {
		s := New(r, "v1")
		s.SetMindStore(store)
		if err := s.SetRemoteUser(user); err != nil {
			t.Fatal(err)
		}
		run(t, s, "mind")
		return s
	}
	alice, bob := open("alice"), open("bob")
	run(t, alice, "capture alice secret")
	if out := run(t, bob, "inbox"); !strings.Contains(out, "empty") {
		t.Fatalf("bob sees alice's data: %q", out)
	}
	run(t, bob, "capture bob note")
	if out := run(t, alice, "inbox"); strings.Contains(out, "bob note") || !strings.Contains(out, "alice secret") {
		t.Fatalf("alice inbox: %q", out)
	}
	if r.Dirty() {
		t.Fatal("mind data changed the running configuration")
	}
}
