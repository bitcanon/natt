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
	if got := s.Complete("show mind "); len(got) != 5 || got[0] != "checkin" || got[4] != "worries" {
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

func answer(t *testing.T, s *Session, lines ...string) string {
	t.Helper()
	var out strings.Builder
	for _, line := range lines {
		out.WriteString(run(t, s, line))
	}
	return out.String()
}

func processConfig() model.Config {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "networking"}}
	cfg.Tags = []model.Tag{{Name: "home"}}
	return cfg
}

func TestProcessConvertsToLinkedTask(t *testing.T) {
	store := memoryMind{}
	rt := nruntime.New(processConfig())
	s := New(rt, "v1")
	s.SetMindStore(store)
	answer(t, s, "mind", "capture sort out the network documentation")
	out := answer(t, s, "process")
	if !s.InputPending() || !strings.Contains(out, "sort out the network documentation") {
		t.Fatalf("process did not ask: %q", out)
	}
	out = answer(t, s, "1", "y", "y", "1", "HOME")
	for _, want := range []string{"Task #1 created.", "linked to task #1"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q: %q", want, out)
		}
	}
	if s.InputPending() {
		t.Fatal("still pending after the inbox was processed")
	}
	cfg := rt.Running()
	if len(cfg.Tasks) != 1 || cfg.Tasks[0].Project != "networking" || cfg.Tasks[0].Title != "sort out the network documentation" || len(cfg.Tasks[0].Tags) != 1 || cfg.Tasks[0].Tags[0] != "home" {
		t.Fatalf("task: %+v", cfg.Tasks)
	}
	e := store[""].Entries[0]
	if e.TaskID != 1 || e.Status != model.MindOpen || e.Type != model.MindTask || e.Title != "sort out the network documentation" {
		t.Fatalf("entry: %+v", e)
	}
	if out := run(t, s, "inbox"); !strings.Contains(out, "empty") {
		t.Fatalf("inbox: %q", out)
	}
}

func TestProcessWorryIsNotConvertedAndCanBeManaged(t *testing.T) {
	store := memoryMind{}
	rt := nruntime.New(processConfig())
	s := New(rt, "v1")
	s.SetMindStore(store)
	answer(t, s, "mind", "capture what if the server fails", "process")
	answer(t, s, "2", "2", "n")
	e := store[""].Entries[0]
	if e.Type != model.MindWorry || e.Control != model.ControlInfluence || e.Status != model.MindOpen || e.TaskID != 0 || len(rt.Running().Tasks) != 0 {
		t.Fatalf("entry: %+v", e)
	}
	if out := run(t, s, "worries"); !strings.Contains(out, "can influence") || !strings.Contains(out, "what if the server fails") {
		t.Fatalf("worries: %q", out)
	}
	run(t, s, "worries note 1 backups run nightly")
	if out := run(t, s, "worries show 1"); !strings.Contains(out, "backups run nightly") {
		t.Fatalf("show: %q", out)
	}
	run(t, s, "worries resolve 1")
	if out := run(t, s, "worries"); !strings.Contains(out, "No open worries") {
		t.Fatalf("after resolve: %q", out)
	}
	if out := run(t, s, "worries all"); !strings.Contains(out, "resolved") {
		t.Fatalf("all: %q", out)
	}
	run(t, s, "worries reopen 1")
	if _, err := s.Execute("worries note 9 x"); err == nil {
		t.Fatal("note on a missing worry accepted")
	}
	run(t, s, "exit")
	if out := run(t, s, "show mind worries"); !strings.Contains(out, "what if the server fails") {
		t.Fatalf("show mind worries: %q", out)
	}
}

func TestProcessSkipQuitAndRetry(t *testing.T) {
	store := memoryMind{}
	s := New(nruntime.New(processConfig()), "v1")
	s.SetMindStore(store)
	answer(t, s, "mind", "capture one", "capture two", "capture three", "process")
	answer(t, s, "s")
	if _, err := s.Execute("9"); err == nil || !s.InputPending() {
		t.Fatal("invalid answer should keep asking")
	}
	answer(t, s, "4", "n", "n")
	out := answer(t, s, "q")
	if s.InputPending() || !strings.Contains(out, "Processed 1 item") {
		t.Fatalf("quit: %q", out)
	}
	d := store[""]
	if d.Entries[0].Status != model.MindInbox || d.Entries[1].Status != model.MindDismissed || d.Entries[2].Status != model.MindInbox {
		t.Fatalf("entries: %+v", d.Entries)
	}
	if _, err := s.Execute("process 2"); err == nil {
		t.Fatal("processed entry accepted again")
	}
}

func TestProcessReadOnlyUserCannotConvert(t *testing.T) {
	cfg := processConfig()
	cfg.Users = []model.User{{Name: "viewer", Privilege: model.PrivilegeReadOnly}}
	rt := nruntime.New(cfg)
	store := memoryMind{}
	s := New(rt, "v1")
	s.SetMindStore(store)
	s.principal = "viewer"
	answer(t, s, "mind", "capture call electrician", "process")
	answer(t, s, "1", "y")
	if _, err := s.Execute("y"); err == nil {
		t.Fatal("read-only user converted an entry to a task")
	}
	if len(rt.Running().Tasks) != 0 {
		t.Fatal("task created")
	}
	answer(t, s, "n")
	if e := store["viewer"].Entries[0]; e.TaskID != 0 || e.Status != model.MindOpen {
		t.Fatalf("entry: %+v", e)
	}
}

func TestProcessPreviewDoesNotStartOrWrite(t *testing.T) {
	store := memoryMind{}
	s := New(nruntime.New(processConfig()), "v1")
	s.SetMindStore(store)
	answer(t, s, "mind", "capture one")
	preview := *s
	preview.preview = true
	if _, err := preview.Execute("process"); err != nil || preview.InputPending() {
		t.Fatalf("preview started processing: %v", err)
	}
	if _, err := preview.Execute("worries resolve 1"); err != nil {
		t.Fatal(err)
	}
	if store[""].Entries[0].Status != model.MindInbox {
		t.Fatal("preview wrote to the store")
	}
}

func TestDailyPlanning(t *testing.T) {
	store := memoryMind{}
	rt := nruntime.New(processConfig())
	s := New(rt, "v1")
	s.SetMindStore(store)
	answer(t, s, "mind", "capture a", "capture b", "capture c", "capture d", "process")
	answer(t, s, "1", "y", "y", "1", "", "1", "y", "n", "1", "y", "n", "1", "y", "n")
	if len(rt.Running().Tasks) != 1 {
		t.Fatalf("tasks: %+v", rt.Running().Tasks)
	}
	if out := run(t, s, "focus add 4"); !strings.Contains(out, "Added #4") {
		t.Fatalf("focus add: %q", out)
	}
	run(t, s, "focus add 1")
	run(t, s, "focus add 2")
	if out := run(t, s, "focus add 3"); !strings.Contains(out, "full") {
		t.Fatalf("limit: %q", out)
	}
	if out := run(t, s, "today"); !strings.Contains(out, "3/3") || !strings.Contains(out, "[ ] #1") || !strings.Contains(out, "don't have to do everything") {
		t.Fatalf("today: %q", out)
	}
	if out := run(t, s, "next"); !strings.Contains(out, "#1") {
		t.Fatalf("next: %q", out)
	}
	if out := run(t, s, "done 1"); !strings.Contains(out, "Task #1 marked completed") {
		t.Fatalf("done: %q", out)
	}
	if got := rt.Running().Tasks[0]; got.Status != model.TaskCompleted || got.CompletedDate == "" {
		t.Fatalf("task: %+v", got)
	}
	if out := run(t, s, "today"); !strings.Contains(out, "[x] #1") || !strings.Contains(out, "Completed today") {
		t.Fatalf("today: %q", out)
	}
	run(t, s, "defer 2 tomorrow")
	if out := run(t, s, "focus"); strings.Contains(out, "#2") {
		t.Fatalf("deferred item still in focus: %q", out)
	}
	for _, line := range []string{"defer 2", "defer 2 yesterday", "done 99", "focus add", "focus remove 1", "today extra"} {
		if _, err := s.Execute(line); err == nil {
			t.Errorf("%q accepted", line)
		}
	}
	run(t, s, "exit")
	if out := run(t, s, "show mind focus"); !strings.Contains(out, "#4") {
		t.Fatalf("show mind focus: %q", out)
	}
}

func TestDailyDoneLeavesTaskAloneForReadOnlyUser(t *testing.T) {
	cfg := processConfig()
	cfg.Users = []model.User{{Name: "viewer", Privilege: model.PrivilegeReadOnly}}
	cfg.Tasks = []model.Task{{ID: 1, Title: "t", Status: model.TaskPending, Priority: model.PriorityNormal}}
	cfg.NextTaskID = 2
	rt := nruntime.New(cfg)
	store := memoryMind{"viewer": &model.MindData{NextID: 2, Entries: []model.MindEntry{{ID: 1, Title: "x", Type: model.MindTask, Status: model.MindOpen, TaskID: 1}}}}
	s := New(rt, "v1")
	s.SetMindStore(store)
	s.principal = "viewer"
	run(t, s, "mind")
	if out := run(t, s, "done 1"); !strings.Contains(out, "was not changed") {
		t.Fatalf("done: %q", out)
	}
	if rt.Running().Tasks[0].Status != model.TaskPending || store["viewer"].Entries[0].Status != model.MindDone {
		t.Fatal("unexpected state")
	}
}

func TestCheckinQuickAndInteractive(t *testing.T) {
	store := memoryMind{}
	s := New(nruntime.New(processConfig()), "v1")
	s.SetMindStore(store)
	run(t, s, "mind")
	run(t, s, "checkin 3 4")
	c := store[""].Checkins
	if len(c) != 1 || c[0].Energy != 3 || c[0].Overload != 4 {
		t.Fatalf("quick: %+v", c)
	}
	for _, line := range []string{"checkin 3", "checkin 0 3", "checkin 3 x", "checkin 1 2 3"} {
		if _, err := s.Execute(line); err == nil {
			t.Errorf("%q accepted", line)
		}
	}
	out := answer(t, s, "checkin", "5")
	if !strings.Contains(out, "How is your mental energy") || !strings.Contains(out, "Excellent") || !strings.Contains(out, "How overloaded") {
		t.Fatalf("questions: %q", out)
	}
	if _, err := s.Execute("9"); err == nil || !s.InputPending() {
		t.Fatal("invalid level should keep asking")
	}
	answer(t, s, "2", "y", "1", "2", "3", "4", "5", "", "slow morning")
	got := store[""].Checkins[0]
	if s.InputPending() || len(store[""].Checkins) != 1 || got.Energy != 5 || got.Overload != 2 || got.Noise != 1 || got.Perfectionism != 4 || got.Exhaustion != 5 || got.Recovery != 0 || got.Note != "slow morning" {
		t.Fatalf("interactive replaces today's check-in: %+v", store[""].Checkins)
	}
	if out := run(t, s, "today"); !strings.Contains(out, "Excellent") || !strings.Contains(out, "Slightly") {
		t.Fatalf("today: %q", out)
	}
	run(t, s, "exit")
	if out := run(t, s, "show mind checkin"); !strings.Contains(out, "Racing thoughts") || !strings.Contains(out, "slow morning") {
		t.Fatalf("show: %q", out)
	}
}

func TestCheckinSkipAndCancel(t *testing.T) {
	store := memoryMind{}
	s := New(nruntime.New(processConfig()), "v1")
	s.SetMindStore(store)
	saved := func() []model.DailyCheckin {
		if d := store[""]; d != nil {
			return d.Checkins
		}
		return nil
	}
	answer(t, s, "mind", "checkin", "", "")
	if s.InputPending() || len(saved()) != 0 {
		t.Fatalf("skipping everything saved something: %+v", saved())
	}
	answer(t, s, "checkin", "3", "3", "n")
	if message := s.CancelInput(); !strings.Contains(message, "nothing was saved") || len(saved()) != 0 || s.InputPending() {
		t.Fatalf("cancel: %q %+v", message, saved())
	}
	answer(t, s, "checkin", "3", "", "n", "")
	if c := saved(); len(c) != 1 || c[0].Energy != 3 || c[0].Overload != 0 {
		t.Fatalf("partial check-in: %+v", c)
	}
}

func TestRecoveryCommands(t *testing.T) {
	store := memoryMind{}
	s := New(nruntime.New(processConfig()), "v1")
	s.SetMindStore(store)
	run(t, s, "mind")
	if out := run(t, s, "recovery"); !strings.Contains(out, "Nothing recorded") {
		t.Fatalf("empty: %q", out)
	}
	run(t, s, "recovery break 10 short walk outside")
	run(t, s, "recovery downtime 45")
	run(t, s, "recovery schedule 00:00 15 stretch")
	run(t, s, "recovery stop 00:00")
	out := run(t, s, "recovery")
	for _, want := range []string{"Breaks taken", "short walk outside", "stretch", "stop working"} {
		if !strings.Contains(out, want) {
			t.Errorf("recovery output lacks %q: %q", want, out)
		}
	}
	if n := len(store[""].Recoveries); n != 4 {
		t.Fatalf("entries: %+v", store[""].Recoveries)
	}
	if out := run(t, s, "today"); !strings.Contains(out, "Breaks taken") || !strings.Contains(out, "stop working") {
		t.Fatalf("today: %q", out)
	}
	run(t, s, "recovery taken 3")
	run(t, s, "recovery remove 4")
	run(t, s, "exit")
	if out := run(t, s, "mind"); strings.Contains(out, "stop working") {
		t.Fatalf("removed stop time still reminds: %q", out)
	}
	run(t, s, "exit")
	run(t, s, "mind")
	run(t, s, "recovery stop 00:00")
	run(t, s, "exit")
	if out := run(t, s, "mind"); !strings.Contains(out, "stop working") {
		t.Fatalf("entering mind mode should remind: %q", out)
	}
	run(t, s, "exit")
	if out := run(t, s, "show mind recovery"); !strings.Contains(out, "Breaks taken") {
		t.Fatalf("show: %q", out)
	}
	run(t, s, "mind")
	for _, line := range []string{"recovery downtime", "recovery downtime x", "recovery break 0", "recovery stop 25:00", "recovery stop", "recovery taken 99", "recovery remove", "recovery nap"} {
		if _, err := s.Execute(line); err == nil {
			t.Errorf("%q accepted", line)
		}
	}
}

func TestWellbeingPreviewDoesNotWrite(t *testing.T) {
	store := memoryMind{}
	s := New(nruntime.New(processConfig()), "v1")
	s.SetMindStore(store)
	run(t, s, "mind")
	preview := *s
	preview.preview = true
	for _, line := range []string{"checkin 3 3", "checkin", "recovery break 5", "recovery stop 10:00"} {
		if _, err := preview.Execute(line); err != nil || preview.InputPending() {
			t.Fatalf("%q: %v", line, err)
		}
	}
	if d := store[""]; d != nil {
		t.Fatalf("preview wrote: %+v", d)
	}
}
