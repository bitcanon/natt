package interpreter

import (
	"reflect"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func TestDoShowInConfigurationAndWorkModes(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive}, {Name: "other", Status: model.ProjectActive}}
	cfg.Tags = []model.Tag{{Name: "network"}}
	cfg.Users = []model.User{{Name: "admin", Privilege: model.PrivilegeAdmin}}
	cfg.Tasks = []model.Task{
		{ID: 1, Title: "home task", Project: "home", Status: model.TaskPending, Priority: model.PriorityNormal},
		{ID: 9, Title: "other task", Project: "other", Status: model.TaskPending, Priority: model.PriorityNormal},
	}
	modes := []struct {
		name     string
		commands []string
	}{
		{"configuration", []string{"conf t"}},
		{"project configuration", []string{"conf t", "project home"}},
		{"tag configuration", []string{"conf t", "tag network"}},
		{"task configuration", []string{"conf t", "task 1"}},
		{"user configuration", []string{"conf t", "user admin"}},
		{"project work", []string{"use project home"}},
		{"task work", []string{"use project home", "task 1"}},
	}
	for _, tc := range modes {
		t.Run(tc.name, func(t *testing.T) {
			r := nruntime.New(cfg)
			s := New(r, "v1")
			privileged := New(r, "v1")
			execute(t, s, tc.commands...)
			before, prompt := r.Running(), s.Prompt()
			for _, line := range []string{"show run task 9", "show task 9", "show run", "show tag summary"} {
				want, err := privileged.Execute(line)
				if err != nil {
					t.Fatal(err)
				}
				got, err := s.Execute("do " + line)
				if err != nil || got.Output != want.Output || !got.PageOutput || s.Prompt() != prompt || !reflect.DeepEqual(before, r.Running()) {
					t.Errorf("do %s: output %q, error %v, prompt %q", line, got.Output, err, s.Prompt())
				}
			}
			for _, line := range []string{"do", "do write memory", "do configure terminal", "do show run task 999"} {
				if _, err := s.Execute(line); err == nil || s.Prompt() != prompt || !reflect.DeepEqual(before, r.Running()) {
					t.Errorf("%q succeeded or changed state: %v", line, err)
				}
			}
			for _, line := range []string{"show ", "show run ", "show run task ", "show task "} {
				if got, want := s.Complete("do "+line), privileged.Complete(line); !reflect.DeepEqual(got, want) {
					t.Errorf("completion for do %s = %v, want %v", line, got, want)
				}
				if got, want := s.ContextHelp("do "+line), privileged.ContextHelp(line); !reflect.DeepEqual(got, want) {
					t.Errorf("help for do %s = %v, want %v", line, got, want)
				}
			}
			if got := s.Complete("do "); !reflect.DeepEqual(got, []string{"show"}) {
				t.Errorf("do completion = %v", got)
			}
			if got := s.Complete("  do sh run task "); !reflect.DeepEqual(got, []string{"1", "9"}) {
				t.Errorf("indented do completion = %v", got)
			}
			if !s.CanExecute("do sh run task 9 ") || !s.CanExecute("do show flash: ") || s.CanExecute("do show run task 999 ") || !reflect.DeepEqual(before, r.Running()) || s.Prompt() != prompt {
				t.Error("do show preview changed state or returned an incorrect result")
			}
		})
	}
	s := New(nruntime.New(cfg), "v1")
	if _, err := s.Execute("do show version"); err == nil {
		t.Fatal("do unexpectedly available at the privileged prompt")
	}
	if _, err := ParseConfig(strings.NewReader("version v1\ndo show run\nend\n")); err == nil {
		t.Fatal("do unexpectedly available while loading configuration")
	}
}

func TestDoShowAfterPrivilegeRevocation(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "admin", Privilege: model.PrivilegeAdmin}}
	r := nruntime.New(cfg)
	s := New(r, "v1")
	if err := s.SetRemoteUser("admin"); err != nil {
		t.Fatal(err)
	}
	execute(t, s, "conf t")
	if err := r.Update(func(cfg *model.Config) error {
		cfg.Users[0].Privilege = model.PrivilegeReadOnly
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Execute("do show run user"); err == nil || s.CanExecute("do show run user ") || len(s.Complete("do ")) != 0 {
		t.Fatal("do show remained available after privilege revocation")
	}
}

func TestProjectWorkMode(t *testing.T) {
	cfg := model.Config{
		Hostname: "NATT", NextTaskID: 5,
		Projects: []model.Project{{Name: "Home Lab", Status: model.ProjectActive}, {Name: "other", Status: model.ProjectActive}},
		Tags:     []model.Tag{{Name: "network"}},
		Tasks: []model.Task{
			{ID: 1, Title: "open home", Project: "Home Lab", Tags: []string{"network"}, Status: model.TaskPending, Priority: model.PriorityNormal},
			{ID: 2, Title: "done home", Project: "Home Lab", Status: model.TaskCompleted, Priority: model.PriorityNormal},
			{ID: 3, Title: "other project", Project: "other", Tags: []string{"network"}, Status: model.TaskPending, Priority: model.PriorityNormal},
			{ID: 4, Title: "unassigned", Status: model.TaskPending, Priority: model.PriorityNormal},
		},
	}
	r := nruntime.New(cfg)
	s := New(r, "v1")
	store := &testStore{cfg: cfg}
	s.SetStore(store)
	before := r.Running()
	for _, line := range []string{"work project home", "use project missing", "use project", "use project home extra"} {
		if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(before, r.Running()) || s.Prompt() != "NATT# " {
			t.Errorf("%q changed state or succeeded: %v", line, err)
		}
	}
	if !s.CanExecute(`use project "home lab" `) || s.Prompt() != "NATT# " {
		t.Fatal("work mode preview changed the session or was rejected")
	}
	globalListing, err := s.Execute(`show task status project "Home Lab"`)
	if err != nil {
		t.Fatal(err)
	}
	execute(t, s, `use project "home LAB"`)
	if got := s.Prompt(); got != "NATT(project-Home Lab)# " {
		t.Fatalf("project prompt: %q", got)
	}
	for _, tc := range []struct {
		command string
		include []string
		exclude []string
	}{
		{"show task 2", []string{"done home"}, nil},
		{"show task status", []string{"open home", "Total: 1 tasks"}, []string{"done home", "other project", "unassigned"}},
		{"show task status all", []string{"open home", "done home", "Total: 2 tasks"}, []string{"other project", "unassigned"}},
		{"show task status pen", []string{"open home", "Total: 1 tasks"}, []string{"done home", "other project"}},
		{"show task status completed", []string{"done home", "Total: 1 tasks"}, []string{"open home", "other project"}},
		{"show task status tag NETWORK", []string{"open home", "Total: 1 tasks"}, []string{"other project", "unassigned"}},
		{`show task status project "Home Lab"`, []string{"open home", "Total: 1 tasks"}, []string{"other project"}},
		{"show task status project other", []string{"Total: 0 tasks"}, []string{"other project", "open home"}},
	} {
		result, err := s.Execute(tc.command)
		if err != nil || !result.PageOutput {
			t.Errorf("%s: %v", tc.command, err)
			continue
		}
		for _, want := range tc.include {
			if !strings.Contains(result.Output, want) {
				t.Errorf("%s missing %q:\n%s", tc.command, want, result.Output)
			}
		}
		for _, unwanted := range tc.exclude {
			if strings.Contains(result.Output, unwanted) {
				t.Errorf("%s includes %q", tc.command, unwanted)
			}
		}
	}
	listing, err := s.Execute("show task status")
	if err != nil || listing.Output != globalListing.Output {
		t.Fatalf("project task table differs from main-prompt listing: %v", err)
	}
	if !s.CanExecute("show task status ") || !s.CanExecute("show task status all ") || s.CanExecute("show task status bogus ") {
		t.Fatal("show task status context help does not match syntax")
	}
	for _, line := range []string{"task new forbidden", "no task 1", "task 3", "show task 3", "show task brief", "show task b", "show task brief completed", "show task status bogus", "show task status tag missing", "show task status all extra"} {
		if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(before, r.Running()) {
			t.Errorf("%q changed state or succeeded: %v", line, err)
		}
	}
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"task ", []string{"1", "2", "add"}},
		{"task a", []string{"add"}},
		{"show task ", []string{"1", "2", "status"}},
		{"show ", []string{"task"}},
		{"show task status ", []string{"all", "completed", "in-progress", "mine", "overdue", "pending", "project", "tag", "today", "user", "week"}},
		{"show task status project ", []string{"Home Lab", "default", "other"}},
		{"show task status tag ", []string{"network"}},
	} {
		if got := s.Complete(tc.line); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("completion %q = %v, want %v", tc.line, got, tc.want)
		}
	}
	execute(t, s, "description New description", "status completed", "color blue", "no color", "task 1")
	if got := s.Prompt(); got != "NATT(project-Home Lab-task-1)*# " {
		t.Fatalf("task prompt: %q", got)
	}
	execute(t, s, "status in-progress", "priority high", "tag network", "project other", "exit")
	if got := s.Prompt(); got != "NATT(project-Home Lab)*# " {
		t.Fatalf("return prompt: %q", got)
	}
	if _, err := s.Execute("task 1"); err == nil {
		t.Fatal("moved task remained accessible in its original project")
	}
	if task := r.Running().Tasks[0]; task.Project != "other" || task.Priority != model.PriorityHigh || task.Status != model.TaskInProgress || !reflect.DeepEqual(task.Tags, []string{"network"}) {
		t.Fatalf("updated task: %#v", task)
	}
	project := r.Running().Projects[0]
	if project.Description != "New description" || project.Status != model.ProjectCompleted || project.Color != "" {
		t.Fatalf("updated project: %#v", project)
	}
	execute(t, s, "end", "write memory", "use project other", "task 1", "status completed", "end")
	if s.Prompt() != "NATT*# " || !r.Dirty() {
		t.Fatal("task changes were unexpectedly saved")
	}
	if result, err := s.Execute("reload"); err != nil || !result.ConfirmReload {
		t.Fatalf("reload did not request confirmation: %#v, %v", result, err)
	}
	if _, err := s.ConfirmReload(); err != nil || r.Running().Tasks[0].Status != model.TaskInProgress {
		t.Fatalf("reload did not restore saved task: %v", err)
	}
}

func TestAddTaskInProjectWorkMode(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "Home Lab", Status: model.ProjectActive}}
	r := nruntime.New(cfg)
	s := New(r, "v1")
	store := &testStore{cfg: cfg}
	s.SetStore(store)
	execute(t, s, `use project "home lab"`)
	before := r.Running()
	for _, line := range []string{"task add", `task add ""`, `task add "   "`} {
		if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(before, r.Running()) || s.Prompt() != "NATT(project-Home Lab)# " {
			t.Errorf("%q changed state or succeeded: %v", line, err)
		}
	}
	result, err := s.Execute("task add take out the dishes")
	if err != nil || result.Output != "Created task 1.\n" || s.Prompt() != "NATT(project-Home Lab-task-1)*# " {
		t.Fatalf("create: %+v, %v, prompt %q", result, err, s.Prompt())
	}
	want := model.Task{ID: 1, Title: "take out the dishes", Project: "Home Lab", Status: model.TaskPending, Priority: model.PriorityNormal}
	if got := r.Running().Tasks[0]; !reflect.DeepEqual(got, want) {
		t.Fatalf("created task: %+v", got)
	}
	execute(t, s, "priority high", "exit")
	result, err = s.Execute("show task status")
	if err != nil || !strings.Contains(result.Output, "take out the dishes") {
		t.Fatalf("new task missing from project: %q, %v", result.Output, err)
	}
	execute(t, s, "end", "write memory", "use project default")
	result, err = s.Execute(`task a "unassigned task"`)
	if err != nil || result.Output != "Created task 2.\n" || s.Prompt() != "NATT(project-default-task-2)*# " {
		t.Fatalf("create in default: %+v, %v, prompt %q", result, err, s.Prompt())
	}
	if got := r.Running().Tasks[1]; got.Project != "" || got.Title != "unassigned task" {
		t.Fatalf("created default task: %+v", got)
	}
	execute(t, s, "exit", "end", "write memory")
	restarted := New(nruntime.New(store.cfg), "v1")
	result, err = restarted.Execute("show task status all")
	if err != nil || !strings.Contains(result.Output, "take out the dishes") || !strings.Contains(result.Output, "unassigned task") {
		t.Fatalf("saved tasks missing after restart: %q, %v", result.Output, err)
	}
}

func TestAddTaskWhenSelectedProjectWasRemoved(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive}}
	r := nruntime.New(cfg)
	s := New(r, "v1")
	execute(t, s, "use project home")
	if err := r.Update(func(cfg *model.Config) error {
		cfg.Projects = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := r.Running()
	if _, err := s.Execute("task add orphan"); err == nil || !reflect.DeepEqual(before, r.Running()) {
		t.Fatalf("created task for removed project: %v", err)
	}
}

func TestDefaultProjectWorkMode(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "other", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{
		{ID: 1, Title: "default task", Status: model.TaskPending, Priority: model.PriorityNormal},
		{ID: 2, Title: "other task", Project: "other", Status: model.TaskPending, Priority: model.PriorityNormal},
	}
	cfg.NextTaskID = 3
	r := nruntime.New(cfg)
	s := New(r, "v1")
	execute(t, s, "use project DEFAULT")
	if s.Prompt() != "NATT(project-default)# " {
		t.Fatalf("default prompt: %q", s.Prompt())
	}
	result, err := s.Execute("show task status")
	if err != nil || !strings.Contains(result.Output, "default task") || strings.Contains(result.Output, "other task") || !result.PageOutput {
		t.Fatalf("default tasks: %q, %v", result.Output, err)
	}
	for _, command := range []string{"description forbidden", "status completed", "color blue", "owner user", "priority high", "due 2028-01-01", "url https://example.com", "no description", "task new forbidden"} {
		if _, err := s.Execute(command); err == nil {
			t.Errorf("%q unexpectedly succeeded", command)
		}
	}
	execute(t, s, "task 1", "status completed", "exit", "exit")
	if s.Prompt() != "NATT*# " || r.Running().Tasks[0].Status != model.TaskCompleted {
		t.Fatal("default task update or exit failed")
	}
	legacy := model.Default()
	legacy.Projects = []model.Project{{Name: "default", Status: model.ProjectActive}}
	s = New(nruntime.New(legacy), "v1")
	if _, err := s.Execute("use project default"); err == nil || !strings.Contains(err.Error(), "rename") {
		t.Fatal("legacy default project should require migration")
	}
}

func TestProjectProgressFollowsTaskStatus(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "web", Status: model.ProjectActive}, {Name: "empty", Status: model.ProjectActive}, {Name: "other", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{
		{ID: 1, Title: "first", Project: "web", Status: model.TaskPending, Priority: model.PriorityNormal},
		{ID: 2, Title: "second", Project: "WEB", Status: model.TaskPending, Priority: model.PriorityNormal},
		{ID: 3, Title: "other", Project: "other", Status: model.TaskCompleted, Priority: model.PriorityNormal},
		{ID: 4, Title: "default", Status: model.TaskPending, Priority: model.PriorityNormal},
	}
	cfg.NextTaskID = 5
	s := New(nruntime.New(cfg), "v1")
	check := func(command, expected string) {
		t.Helper()
		result, err := s.Execute(command)
		if err != nil || !strings.Contains(result.Output, expected) {
			t.Fatalf("%s: %q, %v; want %q", command, result.Output, err, expected)
		}
	}
	check("show project empty", "░░░░░░░░░░░░░░░░░░░░  no tasks")
	check("show project empty", "Tasks: -\n")
	check("show project web", "░░░░░░░░░░░░░░░░░░░░  0%\n             0 completed · 2 remaining")
	execute(t, s, "conf t", "task 1", "status completed", "end")
	check("show project web", "██████████░░░░░░░░░░  50%\n             1 completed · 1 remaining")
	overview, err := s.Execute("show project web")
	if err != nil || !overview.PageOutput || !strings.Contains(overview.Output, "completed") ||
		!strings.Contains(overview.Output, "pending") || !strings.Contains(overview.Output, "first") ||
		!strings.Contains(overview.Output, "second") || strings.Contains(overview.Output, "other") ||
		strings.Contains(overview.Output, "default") || !strings.Contains(overview.Output, "Total: 2 tasks") {
		t.Fatalf("project task overview = %q, %v", overview.Output, err)
	}
	execute(t, s, "conf t", "task 2", "status completed", "end")
	check("show project web", "████████████████████  100%\n             2 completed · 0 remaining")
	execute(t, s, "conf t", "task 1", "status in-progress", "end")
	check("show project web", "██████████░░░░░░░░░░  50%\n             1 completed · 1 remaining")
	execute(t, s, "use project default")
	check("show", "░░░░░░░░░░░░░░░░░░░░  0%\n             0 completed · 1 remaining")
	overview, err = s.Execute("show")
	if err != nil || !strings.Contains(overview.Output, "default") || strings.Contains(overview.Output, "first") ||
		!strings.Contains(overview.Output, "Total: 1 tasks") {
		t.Fatalf("default task overview = %q, %v", overview.Output, err)
	}
	execute(t, s, "task 4", "status completed", "exit")
	check("show", "████████████████████  100%\n             1 completed · 0 remaining")
}

func TestProjectTaskOverviewColumns(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "networking", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{
		{ID: 7, Title: "Fix DNS", Project: "networking", Status: model.TaskInProgress, Priority: model.PriorityHigh, Due: "2099-01-05", Owner: "hidden-owner", Assignee: "Åsa"},
		{ID: 8, Title: "Completed task", Project: "NETWORKING", Status: model.TaskCompleted, Priority: model.PriorityLow},
		{ID: 9, Title: "Default task", Status: model.TaskPending, Priority: model.PriorityNormal},
	}
	cfg.NextTaskID = 10
	s := New(nruntime.New(cfg), "v1")
	result, err := s.Execute("show project networking")
	header := "ID  STATUS      PRIORITY DUE        ASSIGNEE TITLE\n"
	if err != nil || !strings.Contains(result.Output, header) ||
		!strings.Contains(result.Output, "7   in-progress high     2099-01-05 Åsa      Fix DNS\n") ||
		!strings.Contains(result.Output, "8   completed   low      -          -        Completed task\n") ||
		strings.Contains(result.Output, "hidden-owner") || strings.Contains(result.Output, "Default task") {
		t.Fatalf("compact project tasks = %q, %v", result.Output, err)
	}
	wantSpans := map[string]string{
		"7": model.RoleTaskID, "in-progress": model.RoleStatusInProgress, "high": model.RolePriorityHigh,
		"2099-01-05": model.RoleDueFuture, "Åsa": model.RoleTaskAssignee, "Fix DNS": model.RoleTaskTitle,
	}
	taskStart := strings.Index(result.Output, "Tasks:\n")
	for _, span := range result.Spans {
		if span.Start >= taskStart && span.Start >= 0 && span.End <= len(result.Output) {
			text := result.Output[span.Start:span.End]
			if role, ok := wantSpans[text]; ok && span.Role == role {
				delete(wantSpans, text)
			}
		}
	}
	if len(wantSpans) != 0 {
		t.Fatalf("missing compact task spans: %v", wantSpans)
	}
	full, err := s.Execute("show task status all")
	if err != nil || !strings.Contains(full.Output, "PROJECT") || !strings.Contains(full.Output, "OWNER") ||
		!strings.Contains(full.Output, "hidden-owner") || !strings.Contains(full.Output, "Default task") {
		t.Fatalf("full task listing changed = %q, %v", full.Output, err)
	}
	execute(t, s, "use project default")
	def, err := s.Execute("show")
	if err != nil || !strings.Contains(def.Output, header) || !strings.Contains(def.Output, "Default task") ||
		strings.Contains(def.Output, "Fix DNS") {
		t.Fatalf("default project tasks = %q, %v", def.Output, err)
	}
}

func TestProjectPropertyChangesRespectEditLocks(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "web", Status: model.ProjectActive}}
	cfg.Users = []model.User{{Name: "admin", Privilege: model.PrivilegeAdmin}}
	r := nruntime.New(cfg)
	first, second := remoteSession(t, r, "admin"), remoteSession(t, r, "admin")
	defer first.Close()
	defer second.Close()
	execute(t, first, "use project web", "priority high")
	execute(t, second, "use project web")
	for _, line := range []string{"owner admin", "priority low", "due 2028-01-01", "url https://example.com", "no priority"} {
		if _, err := second.Execute(line); err == nil || !strings.Contains(err.Error(), "being edited") {
			t.Errorf("%q did not respect lock: %v", line, err)
		}
	}
	execute(t, first, "end")
	execute(t, second, "priority low")
}
