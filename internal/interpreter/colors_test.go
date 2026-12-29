package interpreter

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func TestColorConfigurationRoundTrip(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "v1"
	r := nruntime.New(cfg)
	s := New(r, "v1")
	store := &testStore{cfg: cfg}
	s.SetStore(store)
	execute(t, s, "configure terminal", "color status-completed yellow", "color prompt magenta", "color prompt-context #abcdef", "color prompt-parentheses #123456", "color prompt-separator #fedcba", "color prompt-project-name bright-magenta", "color prompt-dirty red", "color prompt-symbol green", "color task-id bright-magenta", "color due-today #Ff8700", "no color enable")
	before := r.Running()
	for _, line := range []string{"color missing red", "color prompt orange", "color prompt #123", "color prompt #12+abc", "color prompt #zz0000", "color prompt", "no color missing"} {
		if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(before, r.Running()) {
			t.Errorf("%q succeeded or changed configuration: %v", line, err)
		}
	}
	if got := s.Complete("color status-comp"); !reflect.DeepEqual(got, []string{"status-completed"}) {
		t.Fatalf("role completion: %v", got)
	}
	if got := s.Complete("color prompt m"); !reflect.DeepEqual(got, []string{"magenta"}) {
		t.Fatalf("color completion: %v", got)
	}
	if got := s.Complete("color prompt-par"); !reflect.DeepEqual(got, []string{"prompt-parentheses"}) {
		t.Fatalf("prompt parentheses completion: %v", got)
	}
	if got := s.Complete("color prompt-pro"); !reflect.DeepEqual(got, []string{"prompt-project-name"}) {
		t.Fatalf("prompt project name completion: %v", got)
	}
	if got := s.Complete("color prompt-sep"); !reflect.DeepEqual(got, []string{"prompt-separator"}) {
		t.Fatalf("prompt separator completion: %v", got)
	}
	if got := s.Complete("color due-"); !reflect.DeepEqual(got, []string{"due-future", "due-overdue", "due-today"}) {
		t.Fatalf("due color completion: %v", got)
	}
	if got := s.Complete("color task-id bright-m"); !reflect.DeepEqual(got, []string{"bright-magenta"}) {
		t.Fatalf("bright color completion: %v", got)
	}
	if got := s.ArgumentHelp("color task-id "); !reflect.DeepEqual(got, []Completion{{"<#RRGGBB>", "Set a hexadecimal RGB color"}}) {
		t.Fatalf("hex color help: %v", got)
	}
	execute(t, s, "end", "write memory")
	formatted := Format(store.cfg)
	if strings.Contains(formatted, "\x1b") || !strings.Contains(formatted, "no color enable\n") ||
		!strings.Contains(formatted, "color status-completed yellow\n") ||
		!strings.Contains(formatted, "color due-today #ff8700\n") ||
		!strings.Contains(formatted, "color task-id bright-magenta\n") ||
		!strings.Contains(formatted, "color prompt-context #abcdef\n") ||
		!strings.Contains(formatted, "color prompt-parentheses #123456\n") ||
		!strings.Contains(formatted, "color prompt-separator #fedcba\n") ||
		!strings.Contains(formatted, "color prompt-project-name bright-magenta\n") {
		t.Fatalf("invalid saved colors: %q", formatted)
	}

	parsed, err := ParseConfig(strings.NewReader(formatted))
	if err != nil || !reflect.DeepEqual(parsed, store.cfg) {
		t.Fatalf("color settings did not round-trip: %+v, %v", parsed.Colors, err)
	}
	copy := r.Running()
	copy.Colors.Overrides["prompt"] = "red"
	if got := r.Running().Colors.Color("prompt"); got != "magenta" {
		t.Fatalf("color overrides shared with snapshot: %q", got)
	}
	colors := s.Colors()
	colors.Overrides["prompt"] = "red"
	if got := s.Colors().Color("prompt"); got != "magenta" {
		t.Fatalf("color preference snapshot was shared: %q", got)
	}
	execute(t, s, "configure terminal", "color enable", "no color prompt", "no color prompt-parentheses", "no color prompt-separator", "no color prompt-project-name", "end")
	if got := r.Running().Colors; got.Disabled || got.Color("prompt") != "cyan" || got.Color("prompt-parentheses") != "white" || got.Color("prompt-separator") != "white" || got.Color("prompt-project-name") != "cyan" || got.Color("status-completed") != "yellow" {
		t.Fatalf("enable or reset failed: %+v", got)
	}
	result, err := s.Execute("reload")
	if err != nil || !result.ConfirmReload {
		t.Fatalf("reload confirmation: %+v, %v", result, err)
	}
	if _, err := s.ConfirmReload(); err != nil || !reflect.DeepEqual(r.Running(), store.cfg) {
		t.Fatalf("reload did not restore colors: %v", err)
	}
	execute(t, s, "configure terminal", "project home", "color blue", "end")
	if got := r.Running().Projects[0].Color; got != "blue" {
		t.Fatalf("project color setting changed behavior: %q", got)
	}
}

func TestPromptSpansHandleProjectNames(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "Å(home)-lab", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{{ID: 42, Title: "example", Project: "Å(home)-lab", Status: model.TaskPending}}
	session := New(nruntime.New(cfg), "v1")
	execute(t, session, `use project "å(home)-lab"`, "description example")
	check := func(expected string, want []struct{ text, role string }) {
		t.Helper()
		prompt, spans := session.PromptWithSpans()
		if prompt != expected || session.Prompt() != prompt {
			t.Fatalf("prompt: %q", prompt)
		}
		if len(spans) != len(want) {
			t.Fatalf("prompt spans: %+v", spans)
		}
		for i, span := range spans {
			if span.Start < 0 || span.End > len(prompt) || prompt[span.Start:span.End] != want[i].text || span.Role != want[i].role {
				t.Errorf("prompt span %d: %+v", i, span)
			}
		}
	}
	check("NATT(project-Å(home)-lab)*# ", []struct{ text, role string }{
		{"NATT", "prompt"}, {"(", "prompt-parentheses"}, {"project", "prompt-context"},
		{"-", "prompt-separator"}, {"Å(home)-lab", "prompt-project-name"},
		{")", "prompt-parentheses"}, {"*", "prompt-dirty"}, {"#", "prompt-symbol"},
	})
	execute(t, session, "task 42")
	check("NATT(project-Å(home)-lab-task-42)*# ", []struct{ text, role string }{
		{"NATT", "prompt"}, {"(", "prompt-parentheses"}, {"project", "prompt-context"},
		{"-", "prompt-separator"}, {"Å(home)-lab", "prompt-project-name"}, {"-", "prompt-separator"},
		{"task", "prompt-context"}, {"-", "prompt-separator"}, {"42", "prompt-context"},
		{")", "prompt-parentheses"}, {"*", "prompt-dirty"}, {"#", "prompt-symbol"},
	})
}

func TestDueRolesUseLocalCalendarDates(t *testing.T) {
	now := time.Date(2027, time.January, 1, 0, 1, 0, 0, time.FixedZone("test", 14*60*60))
	for _, tc := range []struct {
		due, completed string
		status         model.TaskStatus
		want           string
	}{
		{"2026-12-31", "", model.TaskPending, "due-overdue"},
		{"2027-01-01", "", model.TaskInProgress, "due-today"},
		{"2027-01-02", "", model.TaskPending, "due-future"},
		{"2026-12-31", "2026-12-30", model.TaskCompleted, "due-future"},
		{"2026-12-31", "2026-12-31", model.TaskCompleted, "due-future"},
		{"2026-12-31", "2027-01-01", model.TaskCompleted, "due-overdue"},
		{"2027-01-01", "", model.TaskCompleted, ""},
		{"2027-01-01", "invalid", model.TaskCompleted, ""},
		{"", "2027-01-01", model.TaskCompleted, ""},
		{"", "", model.TaskPending, ""},
		{"2027-02-29", "", model.TaskPending, ""},
	} {
		task := model.Task{Due: tc.due, CompletedDate: tc.completed, Status: tc.status}
		if got := dueRole(task, now); got != tc.want {
			t.Errorf("dueRole(%+v) = %q, want %q", task, got, tc.want)
		}
	}
}

func TestCompletedTaskDueColorsInDetailsAndTables(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{
		{ID: 1, Title: "early", Project: "home", Status: model.TaskCompleted, Priority: model.PriorityNormal, Due: "2027-01-02", CompletedDate: "2027-01-01"},
		{ID: 2, Title: "on time", Project: "home", Status: model.TaskCompleted, Priority: model.PriorityNormal, Due: "2027-01-02", CompletedDate: "2027-01-02"},
		{ID: 3, Title: "late", Project: "home", Status: model.TaskCompleted, Priority: model.PriorityNormal, Due: "2027-01-02", CompletedDate: "2027-01-03"},
		{ID: 4, Title: "legacy", Project: "home", Status: model.TaskCompleted, Priority: model.PriorityNormal, Due: "2027-01-02"},
		{ID: 5, Title: "no due", Project: "home", Status: model.TaskCompleted, Priority: model.PriorityNormal, CompletedDate: "2027-01-01"},
	}
	s := New(nruntime.New(cfg), "v1")
	check := func(command string, want []string) {
		t.Helper()
		result, err := s.Execute(command)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, span := range result.Spans {
			if span.Role == "due-future" || span.Role == "due-overdue" || span.Role == "due-today" {
				got = append(got, span.Role+":"+result.Output[span.Start:span.End])
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", command, got, want)
		}
	}
	check("show task 1", []string{"due-future:2027-01-02"})
	check("show task 2", []string{"due-future:2027-01-02"})
	check("show task 3", []string{"due-overdue:2027-01-02"})
	check("show task 4", nil)
	check("show task 5", nil)
	want := []string{"due-future:2027-01-02", "due-future:2027-01-02", "due-overdue:2027-01-02"}
	check("show task status completed", want)
	execute(t, s, "use project home")
	check("show task status all", want)
	result, err := s.Execute("show task 2")
	if err != nil || !strings.Contains(result.Output, "Completed: 2027-01-02\n") {
		t.Fatalf("completion date missing from task details: %q, %v", result.Output, err)
	}
}

func TestTaskPriorityDueAndIDSpans(t *testing.T) {
	now := time.Now()
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	today := now.Format("2006-01-02")
	tomorrow := now.AddDate(0, 0, 1).Format("2006-01-02")
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{
		{ID: 1, Title: "first", Project: "home", Status: model.TaskPending, Priority: model.PriorityHigh, Due: yesterday},
		{ID: 2, Title: "second", Project: "home", Status: model.TaskInProgress, Priority: model.PriorityNormal, Due: today},
		{ID: 3, Title: "third", Project: "home", Status: model.TaskPending, Priority: model.PriorityLow, Due: tomorrow},
		{ID: 4, Title: "completed", Project: "home", Status: model.TaskCompleted, Priority: model.PriorityHigh, Due: yesterday},
		{ID: 5, Title: "no due date", Project: "home", Status: model.TaskPending, Priority: model.PriorityNormal},
	}
	s := New(nruntime.New(cfg), "v1")
	check := func(command string, want map[string][]string) {
		t.Helper()
		result, err := s.Execute(command)
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		if time.Now().Format("2006-01-02") != today {
			t.Skip("local day changed during test")
		}
		got := make(map[string][]string)
		for _, span := range result.Spans {
			switch span.Role {
			case "task-id", "priority-high", "priority-normal", "priority-low", "due-overdue", "due-today", "due-future":
				got[span.Role] = append(got[span.Role], result.Output[span.Start:span.End])
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got roles %v, want %v", command, got, want)
		}
	}
	check("show task status all", map[string][]string{
		"task-id": {"1", "2", "3", "4", "5"}, "priority-high": {"high", "high"},
		"priority-normal": {"normal", "normal"}, "priority-low": {"low"},
		"due-overdue": {yesterday}, "due-today": {today}, "due-future": {tomorrow},
	})
	check("show task 1", map[string][]string{"task-id": {"1"}, "priority-high": {"high"}, "due-overdue": {yesterday}})
	check("show task 2", map[string][]string{"task-id": {"2"}, "priority-normal": {"normal"}, "due-today": {today}})
	check("show task 3", map[string][]string{"task-id": {"3"}, "priority-low": {"low"}, "due-future": {tomorrow}})
	check("show task 4", map[string][]string{"task-id": {"4"}, "priority-high": {"high"}})
	check("show task 5", map[string][]string{"task-id": {"5"}, "priority-normal": {"normal"}})
	execute(t, s, "use project home")
	check("show task status all", map[string][]string{
		"task-id": {"1", "2", "3", "4", "5"}, "priority-high": {"high", "high"},
		"priority-normal": {"normal", "normal"}, "priority-low": {"low"},
		"due-overdue": {yesterday}, "due-today": {today}, "due-future": {tomorrow},
	})
}

func TestShowOutputColorSpans(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectCompleted}}
	cfg.Tasks = []model.Task{{ID: 1, Title: "completed is only a title", Project: "home", Status: model.TaskPending, Priority: model.PriorityNormal}}
	s := New(nruntime.New(cfg), "v1")
	for _, command := range []string{"show project status", "show project home", "show task status", "show task 1", "show tag summary", "show status", "show version", "show logging"} {
		result, err := s.Execute(command)
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		if len(result.Spans) == 0 || strings.Contains(result.Output, "\x1b") {
			t.Errorf("%s has no styling metadata or contains ANSI: %+v", command, result)
		}
		title := "completed is only a title"
		titleStart := strings.Index(result.Output, title)
		for _, span := range result.Spans {
			if span.Start < 0 || span.End > len(result.Output) || span.Start >= span.End {
				t.Fatalf("%s has invalid span %+v", command, span)
			}
			if titleStart >= 0 && span.Start < titleStart+len(title) && span.End > titleStart {
				t.Errorf("%s colored task title as status", command)
			}
		}
	}
	result, err := s.Execute("show running-config")
	if err != nil || len(result.Spans) != 0 || strings.Contains(result.Output, "\x1b") {
		t.Fatalf("configuration display should be plain: %+v, %v", result, err)
	}
}
