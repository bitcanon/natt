package interpreter

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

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
		{"NATT", "prompt-hostname"}, {"(", "prompt-parentheses"}, {"project", "prompt-mode"},
		{"-", "prompt-separator"}, {"Å(home)-lab", "prompt-project-name"},
		{")", "prompt-parentheses"}, {"*", "prompt-unsaved-marker"}, {"#", "prompt-symbol"},
	})
	execute(t, session, "task 42")
	check("NATT(project-Å(home)-lab-task-42)*# ", []struct{ text, role string }{
		{"NATT", "prompt-hostname"}, {"(", "prompt-parentheses"}, {"project", "prompt-mode"},
		{"-", "prompt-separator"}, {"Å(home)-lab", "prompt-project-name"}, {"-", "prompt-separator"},
		{"task", "prompt-task-label"}, {"-", "prompt-separator"}, {"42", "prompt-task-id"},
		{")", "prompt-parentheses"}, {"*", "prompt-unsaved-marker"}, {"#", "prompt-symbol"},
	})
}

func TestSharedResourceStatusAndColor(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "Å(home)-lab", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{{ID: 42, Title: "example", Project: "Å(home)-lab", Status: model.TaskPending}}
	cfg.Users = []model.User{{Name: "admin", Privilege: model.PrivilegeAdmin}, {Name: "anna", Privilege: model.PrivilegeAdmin}}
	r := nruntime.New(cfg)
	r.SetTheme("", map[string]string{"infobar-collaborator-name": "yellow"})
	first, second := remoteSession(t, r, "admin"), remoteSession(t, r, "anna")
	first.SetSessionLabel("SSH-01")
	second.SetSessionLabel("SSH-02")
	defer first.Close()
	defer second.Close()
	execute(t, first, `use project "å(home)-lab"`)
	if got := first.Prompt(); got != "NATT(project-Å(home)-lab)# " {
		t.Fatalf("unshared prompt: %q", got)
	}
	if got := first.Status().Text; got != "admin (SSH)" {
		t.Fatalf("unshared status: %q", got)
	}
	execute(t, second, `use project "Å(home)-lab"`)
	info := first.Status()
	status, spans := info.Text, info.Spans
	if status != "admin (SSH) - with anna (SSH-02)" {
		t.Fatalf("shared project status: %q", status)
	}
	found := false
	for _, span := range spans {
		if span.Role == "infobar-collaborator-name" && status[span.Start:span.End] == "anna" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing collaborator color span: %+v", spans)
	}
	third := remoteSession(t, r, "anna")
	third.SetSessionLabel("SSH-03")
	defer third.Close()
	execute(t, third, `use project "Å(home)-lab"`)
	if got := first.Status().Text; got != "admin (SSH) - with anna (SSH-02), anna (SSH-03)" {
		t.Fatalf("multiple sessions of the same user: %q", got)
	}
	execute(t, first, "description example")
	if got := second.Status().Text; got != "anna (SSH) - locked by admin (SSH-01) - with anna (SSH-03)" {
		t.Fatalf("project lock and other visitors: %q", got)
	}
	third.Close()
	if got := first.Colors().Color("infobar-collaborator-name"); got != "yellow" {
		t.Fatalf("fallback color = %q", got)
	}
	execute(t, first, "task 42")
	if got := first.Status().Text; got != "admin (SSH) - editing task 42" {
		t.Fatalf("task editor status without visitors: %q", got)
	}
	execute(t, second, "task 42")
	if got := first.Status().Text; got != "admin (SSH) - editing task 42 - viewed by anna (SSH-02)" {
		t.Fatalf("task editor status: %q", got)
	}
	if got := second.Status().Text; got != "anna (SSH) - locked by admin (SSH-01)" {
		t.Fatalf("task viewer status: %q", got)
	}
	if got := second.Prompt(); got != "NATT(project-Å(home)-lab-task-42)*# " {
		t.Fatalf("task prompt contains status: %q", got)
	}
	control := New(r, "v1")
	execute(t, control, "conf t", "color infobar-collaborator-name bright-red")
	if got := first.Colors().Color("infobar-collaborator-name"); got != "bright-red" {
		t.Fatalf("custom color = %q", got)
	}
	execute(t, control, "no color infobar-collaborator-name")
	if got := first.Colors().Color("infobar-collaborator-name"); got != "yellow" {
		t.Fatalf("reset color = %q", got)
	}
	execute(t, first, "exit")
	if got := second.Status().Text; got != "anna (SSH) - reopen to edit" {
		t.Fatalf("task status after lock release: %q", got)
	}
	second.Close()
	if got := first.Status().Text; got != "admin (SSH)" {
		t.Fatalf("project status after other session left: %q", got)
	}
}

func TestStatusOmitsHostnameAfterRename(t *testing.T) {
	cfg := model.Default()
	cfg.Hostname = "LAB"
	s := New(nruntime.New(cfg), "v1")
	s.SetLocalUser("mikael")
	if got := s.Status().Text; got != "mikael (local)" || s.Prompt() != "LAB# " {
		t.Fatalf("initial status %q, prompt %q", got, s.Prompt())
	}
	execute(t, s, "conf t", "hostname EDGE", "end")
	if got := s.Status().Text; got != "mikael (local)" || s.Prompt() != "EDGE*# " {
		t.Fatalf("renamed status %q, prompt %q", got, s.Prompt())
	}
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

func TestConfigurationResourceColors(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "26.12.1"
	cfg.Projects = []model.Project{{Name: "nät ops", Status: model.ProjectActive, Priority: model.PriorityHigh, Due: "2099-01-01"}}
	cfg.Tags = []model.Tag{{Name: "networking", Description: "Network work"}}
	cfg.Users = []model.User{{Name: "123", Privilege: model.PrivilegeUser}, {Name: "mikael", Privilege: model.PrivilegeAdmin}}
	cfg.AccessLists = []model.AccessList{{Name: "NETOPS", Entries: []model.AccessEntry{
		{Seq: 10, Permit: true, Project: "networking"}, {Seq: 20, Project: "security"},
	}}}
	cfg.Tasks = []model.Task{
		{ID: 8, Title: `Review "firewall" rules`, Status: model.TaskPending, Priority: model.PriorityHigh,
			Owner: "mikael", Assignee: "olle", Project: "nät ops", Tags: []string{"networking", "security"},
			Due: "2099-01-05", TicketID: "NET-8", Notes: []string{"Review NAT"}},
		{ID: 9, Title: "Completed", Status: model.TaskCompleted, Priority: model.PriorityLow,
			Due: "2000-01-02", CompletedDate: "2000-01-01"},
	}
	cfg.NextTaskID = 10
	s := New(nruntime.New(cfg), "v1")
	check := func(result Result, line, value, role string) {
		t.Helper()
		start := strings.Index(result.Output, line)
		if start < 0 {
			t.Fatalf("missing line %q in %q", line, result.Output)
		}
		offset := strings.Index(line, value)
		if offset < 0 {
			t.Fatalf("missing value %q in test line %q", value, line)
		}
		start += offset
		for _, span := range result.Spans {
			if span.Start == start && span.End == start+len(value) && span.Role == role {
				return
			}
		}
		t.Errorf("missing role %q for %q in %q: %+v", role, value, line, result.Spans)
	}
	for _, command := range []string{"show running-config", "show running-config task 8", "show startup-config"} {
		t.Run(command, func(t *testing.T) {
			result, err := s.Execute(command)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []struct{ line, value, role string }{
				{"task 8\n", "8", model.RoleTaskID},
				{` title "Review \"firewall\" rules"`, `"Review \"firewall\" rules"`, model.RoleTaskTitle},
				{" status pending\n", "pending", model.RoleStatusPending},
				{" priority high\n", "high", model.RolePriorityHigh},
				{" owner mikael\n", "mikael", model.RoleTaskOwner},
				{" assign olle\n", "olle", model.RoleTaskAssignee},
				{` project "nät ops"`, `"nät ops"`, model.RoleTaskProject},
				{" tag networking security\n", "networking", model.RoleTaskTags},
				{" tag networking security\n", "security", model.RoleTaskTags},
				{" due 2099-01-05\n", "2099-01-05", model.RoleDueFuture},
				{` ticket-id "NET-8"`, `"NET-8"`, model.RoleTaskTicketID},
				{` notes 1 "Review NAT"`, "1", model.RoleTaskNoteNumber},
				{` notes 1 "Review NAT"`, `"Review NAT"`, model.RoleTaskNoteText},
			} {
				check(result, want.line, want.value, want.role)
			}
			check(result, "task 8\n", "task", model.RoleConfigCommand)
			if command != "show running-config task 8" {
				header := strings.SplitN(result.Output, "\n", 3)[1]
				size := strings.TrimSuffix(strings.TrimPrefix(header, "Current configuration : "), " bytes")
				check(result, header+"\n", size, model.RoleConfigNumber)
				check(result, "version 26.12.1\n", "26.12.1", model.RoleConfigNumber)
				check(result, "ssh max-sessions 4\n", "4", model.RoleConfigNumber)
				check(result, "logging buffered size 1048576\n", "1048576", model.RoleConfigNumber)
				check(result, "next-task-id 10\n", "10", model.RoleConfigNumber)
				check(result, " 10 permit project networking\n", "10", model.RoleConfigNumber)
				check(result, " 10 permit project networking\n", "permit", model.RoleConfigCommand)
				check(result, " 20 deny project security\n", "20", model.RoleConfigNumber)
				check(result, "user 123\n", "123", model.RoleShowClientUser)
				check(result, "user mikael\n", "mikael", model.RoleShowClientUser)
				check(result, " due 2000-01-02\n", "2000-01-02", model.RoleDueFuture)
				check(result, " completed-date 2000-01-01\n", "2000-01-01", model.RoleTaskCompletedDate)
				check(result, " status completed\n", "completed", model.RoleStatusCompleted)
				check(result, " priority low\n", "low", model.RolePriorityLow)
				check(result, `project "nät ops"`, `"nät ops"`, model.RoleProjectName)
				check(result, " status active\n", "active", model.RoleStatusActive)
				check(result, " due 2099-01-01\n", "2099-01-01", model.RoleDueFuture)
				check(result, "tag networking\n", "networking", model.RoleTagName)
			}
		})
	}
	user, err := s.Execute("show running-config user 123")
	if err != nil {
		t.Fatal(err)
	}
	check(user, "user 123\n", "123", model.RoleShowClientUser)
	acl, err := s.Execute("show running-config access-list NETOPS")
	if err != nil {
		t.Fatal(err)
	}
	check(acl, " 10 permit project networking\n", "10", model.RoleConfigNumber)
	raw := "task 8\n priority high\n"
	result := configResult(raw, nil)
	if result.Output != raw {
		t.Fatalf("generic configuration text changed: %q", result.Output)
	}
	check(result, "task 8\n", "8", model.RoleConfigNumber)
	check(result, " priority high\n", "high", model.RoleConfigArgument)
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
			if titleStart >= 0 && span.Start < titleStart+len(title) && span.End > titleStart && !strings.HasPrefix(span.Role, "config-") && span.Role != "task-title" {
				t.Errorf("%s colored task title as status", command)
			}
		}
	}
	result, err := s.Execute("show running-config")
	if err != nil || len(result.Spans) == 0 || strings.Contains(result.Output, "\x1b") {
		t.Fatalf("configuration display should be styled without ANSI: %+v, %v", result, err)
	}
}

func TestAccessListOutputColorSpans(t *testing.T) {
	s := New(nruntime.New(model.Default()), "v1")
	execute(t, s, "conf t", `project "café lan"`, "exit", "access-list TEAM",
		"remark Example list", `10 permit project "café lan" read-only`, "20 deny project any", "exit",
		"user alice", "access-group TEAM", "end")
	wantOutput := "Access list TEAM (used by: alice)\n" +
		"    remark Example list\n" +
		"    10 permit project \"café lan\" read-only\n" +
		"    20 deny project any\n" +
		"    implicit deny project any\n"
	wantSpans := []struct{ text, role string }{
		{"Access list TEAM", model.RoleShowTitle},
		{"used by:", model.RoleShowFieldName},
		{"alice", model.RoleShowClientUser},
		{"remark", model.RoleConfigCommand},
		{"Example list", model.RoleShowFieldValue},
		{"10", model.RoleConfigNumber},
		{"permit", model.RoleMessageSuccess},
		{"project", model.RoleConfigCommand},
		{`"café lan"`, model.RoleProjectName},
		{"read-only", model.RoleMessageWarning},
		{"20", model.RoleConfigNumber},
		{"deny", model.RoleMessageError},
		{"project", model.RoleConfigCommand},
		{"any", model.RoleProjectName},
		{"implicit", model.RoleShowFieldName},
		{"deny", model.RoleMessageError},
		{"project", model.RoleConfigCommand},
		{"any", model.RoleShowFieldValue},
	}
	check := func(command string) {
		t.Helper()
		result, err := s.Execute(command)
		if err != nil || result.Output != wantOutput || len(result.Spans) != len(wantSpans) {
			t.Fatalf("%s: output %q, spans %+v, error %v", command, result.Output, result.Spans, err)
		}
		last := 0
		for i, span := range result.Spans {
			if span.Start < last || span.End > len(result.Output) || span.Start >= span.End ||
				result.Output[span.Start:span.End] != wantSpans[i].text || span.Role != wantSpans[i].role {
				t.Fatalf("%s: span %d = %+v, want %+v", command, i, span, wantSpans[i])
			}
			last = span.End
		}
	}
	check("show access-list TEAM")
	execute(t, s, "conf t", "access-list TEAM")
	check("show")
}

func TestProjectProgressColorSpans(t *testing.T) {
	project := model.Project{Name: "café", Status: model.ProjectActive, Owner: "Alice", Priority: model.PriorityHigh, Due: "2099-01-01", URL: "https://example.com"}
	cfg := model.Default()
	cfg.Tasks = []model.Task{
		{Project: "CAFÉ", Status: model.TaskCompleted},
		{Project: "café", Status: model.TaskPending},
	}
	result := showProject(cfg, cfg, project, false)
	if strings.Contains(result.Output, "\x1b") {
		t.Fatal("plain output contains ANSI escapes")
	}
	want := map[string]string{
		model.RoleProjectOwner:        "Alice",
		model.RoleProjectURL:          "https://example.com",
		model.RolePriorityHigh:        "high",
		model.RoleDueFuture:           "2099-01-01",
		model.RoleProjectProgressDone: "██████████",
		model.RoleProjectProgressLeft: "░░░░░░░░░░",
		model.RoleProjectProgressText: "50%1 completed · 1 remaining",
	}
	found := map[string]string{}
	last := 0
	for _, span := range result.Spans {
		if span.Start < last || span.End > len(result.Output) || span.Start >= span.End {
			t.Fatalf("invalid span: %+v", span)
		}
		if _, ok := want[span.Role]; ok {
			found[span.Role] += result.Output[span.Start:span.End]
		}
		last = span.End
	}
	if !reflect.DeepEqual(found, want) {
		t.Fatalf("styled text = %v, want %v", found, want)
	}
	cfg.Tasks = append(cfg.Tasks, model.Task{Project: "café", Status: model.TaskPending})
	result = showProject(cfg, cfg, project, false)
	if !strings.Contains(result.Output, strings.Repeat("█", 7)+strings.Repeat("░", 13)+"  33%\n             1 completed · 2 remaining") {
		t.Fatalf("fractional progress: %q", result.Output)
	}
	cfg.Tasks = append(cfg.Tasks,
		model.Task{Project: "café", Status: model.TaskCompleted},
		model.Task{Project: "café", Status: model.TaskPending},
		model.Task{Project: "café", Status: model.TaskPending},
		model.Task{Project: "café", Status: model.TaskPending},
		model.Task{Project: "café", Status: model.TaskPending})
	result = showProject(cfg, cfg, project, false)
	if !strings.Contains(result.Output, "█████░░░░░░░░░░░░░░░  25%\n             2 completed · 6 remaining") {
		t.Fatalf("quarter progress: %q", result.Output)
	}
	tasks := make([]model.Task, 200)
	for i := range tasks {
		tasks[i].Status = model.TaskCompleted
	}
	tasks[199].Status = model.TaskPending
	var progress outputBuilder
	writeProjectProgress(&progress, tasks)
	if got := progress.String(); !strings.Contains(got, "███████████████████░  99%\n") {
		t.Fatalf("almost-complete progress: %q", got)
	}
}
