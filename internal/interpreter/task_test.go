package interpreter

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func TestTaskLifecycleAndFilters(t *testing.T) {
	r := nruntime.New(model.Default())
	s := New(r, "v1")
	store := &testStore{cfg: model.Default()}
	s.SetStore(store)
	execute(t, s, "configure terminal", "project homelab", "exit", "tag networking", "exit")
	result, err := s.Execute(`task new "Replace core switch"`)
	if err != nil || result.Output != "Created task 1.\n" || s.Prompt() != "NATT(config-task)*# " {
		t.Fatalf("create: %#v, %v, prompt %q", result, err, s.Prompt())
	}
	execute(t, s, "project HOMELAB", "tag NETWORKING", "tag networking", "priority high", "due 2027-01-15", `notes "Schedule downtime first"`, "status in-progress")
	task := r.Running().Tasks[0]
	if task.ID != 1 || task.Project != "homelab" || !reflect.DeepEqual(task.Tags, []string{"networking"}) ||
		task.Status != model.TaskInProgress || task.Priority != model.PriorityHigh || task.Due != "2027-01-15" || !reflect.DeepEqual(task.Notes, []string{"Schedule downtime first"}) {
		t.Fatalf("task fields: %#v", task)
	}
	before := r.Running()
	for _, line := range []string{"status unknown", "priority urgent", "due 2027-02-29", "due 2027-1-02", "project missing", "tag missing", `title ""`, "no tag missing"} {
		if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(before, r.Running()) {
			t.Errorf("%q was accepted or modified the task: %v", line, err)
		}
	}
	execute(t, s, "exit", `task new "Pay invoice"`, "status completed", "exit", "end")
	for _, tc := range []struct {
		command string
		present []string
		absent  []string
	}{
		{"show task status", []string{"Replace core switch", "in-progress", "homelab"}, []string{"Pay invoice"}},
		{"show task status pending", []string{"Total: 0 tasks"}, []string{"Replace core switch", "Pay invoice"}},
		{"show task status in-progress", []string{"Replace core switch"}, []string{"Pay invoice"}},
		{"show task status completed", []string{"Pay invoice", "default"}, []string{"Replace core switch"}},
		{"show task status all", []string{"Replace core switch", "Pay invoice", "Total: 2 tasks"}, nil},
		{"show task status project homelab", []string{"Replace core switch"}, []string{"Pay invoice"}},
		{"show task status tag NETWORKING", []string{"Replace core switch"}, []string{"Pay invoice"}},
		{"show task status project default", []string{"Total: 0 tasks"}, []string{"Pay invoice"}},
		{"show task 1", []string{"Replace core switch", "Schedule downtime first", "networking", "2027-01-15"}, nil},
	} {
		result, err := s.Execute(tc.command)
		if err != nil {
			t.Errorf("%s: %v", tc.command, err)
			continue
		}
		for _, want := range tc.present {
			if !strings.Contains(result.Output, want) {
				t.Errorf("%s missing %q:\n%s", tc.command, want, result.Output)
			}
		}
		for _, unwanted := range tc.absent {
			if strings.Contains(result.Output, unwanted) {
				t.Errorf("%s unexpectedly includes %q", tc.command, unwanted)
			}
		}
	}
	for _, command := range []string{"show task 99", "show task status project missing", "show task status tag missing", "show task status all extra"} {
		if _, err := s.Execute(command); err == nil {
			t.Errorf("accepted %q", command)
		}
	}

	execute(t, s, "configure terminal", "task 2", "status pending", "end")
	if result, err := s.Execute("show task status pending"); err != nil || !strings.Contains(result.Output, "Pay invoice") {
		t.Fatal("reopened task was not shown as pending")
	}
	execute(t, s, "configure terminal", "task 2", "status completed", "end")
	execute(t, s, "write memory")
	saved := r.Startup()
	execute(t, s, "configure terminal", "task 1", "status completed", "end")
	store.saveErr = errors.New("write failed")
	if _, err := s.Execute("write memory"); err == nil || !r.Dirty() || !reflect.DeepEqual(r.Startup(), saved) {
		t.Fatal("failed task save changed startup or dirty state")
	}
	store.saveErr = nil
	if result, err := s.Execute("reload"); err != nil || !result.ConfirmReload {
		t.Fatalf("reload did not request confirmation: %#v, %v", result, err)
	}
	if _, err := s.ConfirmReload(); err != nil || r.Dirty() || !reflect.DeepEqual(r.Running(), saved) {
		t.Fatal("reload did not restore saved task state")
	}
	execute(t, s, "configure terminal")
	result, err = s.Execute("no project homelab")
	if err != nil || result.ConfirmDeleteProject == nil || !strings.Contains(result.Output, `project "homelab" is referenced by task 1`) {
		t.Fatalf("project deletion confirmation: %+v, %v", result, err)
	}
	if _, err := s.Execute("no tag networking"); err == nil || !strings.Contains(err.Error(), "referenced by task 1") {
		t.Errorf("no tag networking: %v", err)
	}
	execute(t, s, "rename project homelab lab")
	if r.Running().Tasks[0].Project != "lab" {
		t.Fatal("renaming a project did not update its task references")
	}
	execute(t, s, "task 1", "no project", "no tag networking", "no due", "no notes", "no priority", `title "Replace router"`, "status completed")
	task = r.Running().Tasks[0]
	if task.Title != "Replace router" || task.Project != "" || len(task.Tags) != 0 || task.Due != "" || len(task.Notes) != 0 || task.Priority != model.PriorityNormal || task.Status != model.TaskCompleted {
		t.Fatalf("task changes: %#v", task)
	}
	execute(t, s, "exit", "no project lab", "no tag networking")
	before = r.Running()
	result, err = s.Execute("no task 2")
	if err != nil || result.ConfirmDeleteTask != 2 || !reflect.DeepEqual(before, r.Running()) {
		t.Fatalf("delete should request confirmation without changes: %#v, %v", result, err)
	}
	if _, err := s.ConfirmDeleteTask(2); err != nil {
		t.Fatal(err)
	}
	execute(t, s, "end", "write memory")
	restarted := New(nruntime.New(store.cfg), "v2")
	execute(t, restarted, "configure terminal")
	result, err = restarted.Execute("task new third")
	if err != nil || result.Output != "Created task 3.\n" {
		t.Fatalf("saved ID was reused: %#v, %v", result, err)
	}
}

func TestNotesEditCommand(t *testing.T) {
	for _, commands := range [][]string{
		{"conf t", "task 1"},
		{"use project home", "task 1"},
	} {
		cfg := model.Default()
		cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive}}
		cfg.Tasks = []model.Task{{ID: 1, Title: "example", Project: "home", Status: model.TaskPending, Priority: model.PriorityNormal, Notes: []string{"original"}}}
		r := nruntime.New(cfg)
		s := New(r, "v1")
		execute(t, s, commands...)
		before := r.Running()
		result, err := s.Execute("notes EDIT")
		if err != nil || !result.RequestNotes || !reflect.DeepEqual(before, r.Running()) {
			t.Fatalf("%v: notes edit = %+v, %v", commands, result, err)
		}
		if got := s.Complete("notes e"); !reflect.DeepEqual(got, []string{"edit"}) || !s.CanExecute("notes edit ") {
			t.Fatalf("%v: notes edit completion = %v", commands, got)
		}
		for _, line := range []string{"edit-notes", "notes edit extra"} {
			if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(before, r.Running()) {
				t.Errorf("%v: %q accepted or changed notes: %v", commands, line, err)
			}
		}
		execute(t, s, `notes 1 "edit"`)
		if got := r.Running().Tasks[0].Notes; !reflect.DeepEqual(got, []string{"edit"}) {
			t.Fatalf("%v: numbered edit text = %q", commands, got)
		}
	}
}

func TestNumberedTaskNotes(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "v1"
	r := nruntime.New(cfg)
	s := New(r, "v1")
	execute(t, s, "conf t", "task new example", `notes "first\n\nthird\n"`)
	want := []string{"first", "", "third", ""}
	if got := r.Running().Tasks[0].Notes; !reflect.DeepEqual(got, want) {
		t.Fatalf("legacy multiline notes: %q", got)
	}
	execute(t, s, `notes 2 "  second  "`, `notes 3 "a \"quote\" and \\\\ slash"`, `notes 5 ""`)
	want = []string{"first", "  second  ", `a "quote" and \\ slash`, "", ""}
	if got := r.Running().Tasks[0].Notes; !reflect.DeepEqual(got, want) {
		t.Fatalf("updated notes: %q, want %q", got, want)
	}
	before := r.Running()
	for _, line := range []string{
		`notes 0 "bad"`, `notes -1 "bad"`, `notes 7 "gap"`, `notes 2 "two\nlines"`,
		"no notes 0", "no notes 6", "no notes invalid", "no notes 1 extra",
	} {
		if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(before, r.Running()) {
			t.Errorf("%q was accepted or changed notes: %v", line, err)
		}
	}
	execute(t, s, "no notes 2")
	want = []string{"first", `a "quote" and \\ slash`, "", ""}
	if got := r.Running().Tasks[0].Notes; !reflect.DeepEqual(got, want) {
		t.Fatalf("note deletion did not renumber: %q", got)
	}
	if got := s.Complete("no notes "); !reflect.DeepEqual(got, []string{"1", "2", "3", "4"}) {
		t.Fatalf("note line completion: %v", got)
	}
	result, err := s.Execute("show")
	if err != nil || !strings.Contains(result.Output, "Notes:     1  first\n           2  a \"quote\" and \\\\ slash\n           3  \n           4  \n") {
		t.Fatalf("numbered notes display: %q, %v", result.Output, err)
	}
	text := Format(r.Running())
	for _, line := range []string{` notes 1 "first"`, ` notes 2 "a \"quote\" and \\\\ slash"`, ` notes 3 ""`, ` notes 4 ""`} {
		if !strings.Contains(text, line+"\n") {
			t.Errorf("missing numbered note %q in %s", line, text)
		}
	}
	loaded, err := ParseConfig(strings.NewReader(text))
	if err != nil || !reflect.DeepEqual(loaded, r.Running()) {
		t.Fatalf("numbered notes did not round-trip: %+v, %v", loaded.Tasks, err)
	}
	snapshot := r.Running()
	snapshot.Tasks[0].Notes[0] = "changed"
	if got := r.Running().Tasks[0].Notes[0]; got != "first" {
		t.Fatalf("note slice shared with snapshot: %q", got)
	}
	execute(t, s, "no notes", `notes 1 ""`)
	if got := r.Running().Tasks[0].Notes; !reflect.DeepEqual(got, []string{""}) {
		t.Fatalf("single empty note: %q", got)
	}
	loaded, err = ParseConfig(strings.NewReader(Format(r.Running())))
	if err != nil || !reflect.DeepEqual(loaded.Tasks[0].Notes, []string{""}) {
		t.Fatalf("empty note did not round-trip: %+v, %v", loaded.Tasks, err)
	}
	execute(t, s, `notes "1 text"`)
	if got := r.Running().Tasks[0].Notes; !reflect.DeepEqual(got, []string{"1 text"}) {
		t.Fatalf("legacy numeric note: %q", got)
	}
}

func TestTaskURLAndTicketID(t *testing.T) {
	r := nruntime.New(model.Default())
	s := New(r, "v1")
	store := &testStore{cfg: model.Default()}
	s.SetStore(store)
	execute(t, s, "conf t", "task new example", `url "https://example.com/ticket/123?view=full#details"`, "ticket-id ABC-123")
	task := r.Running().Tasks[0]
	if task.URL != "https://example.com/ticket/123?view=full#details" || task.TicketID != "ABC-123" {
		t.Fatalf("task references: %+v", task)
	}
	before := r.Running()
	for _, line := range []string{"url", "url not-a-url", "url ftp://example.com", "url https://", `url "https://example.com/a b"`, "ticket-id", `ticket-id ""`, "ticket-id ABC 123", "no url extra", "no ticket-id extra"} {
		if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(before, r.Running()) {
			t.Errorf("%q was accepted or modified the task: %v", line, err)
		}
	}
	if got := s.Complete("ur"); !reflect.DeepEqual(got, []string{"url"}) {
		t.Fatalf("URL completion: %v", got)
	}
	if got := s.Complete("no ticket-"); !reflect.DeepEqual(got, []string{"ticket-id"}) {
		t.Fatalf("ticket removal completion: %v", got)
	}
	if result, err := s.Execute("show"); err != nil ||
		!strings.Contains(result.Output, "URL:       https://example.com/ticket/123?view=full#details\n") ||
		!strings.Contains(result.Output, "Ticket ID: ABC-123\n") {
		t.Fatalf("task reference display: %q, %v", result.Output, err)
	}
	execute(t, s, "end", "write memory")
	formatted := Format(store.cfg)
	parsed, err := ParseConfig(strings.NewReader(formatted))
	if err != nil || !reflect.DeepEqual(parsed, store.cfg) {
		t.Fatalf("task references did not round-trip: %+v, %v", parsed.Tasks, err)
	}
	execute(t, s, "use project default", "task 1", "url http://example.com/new", `ticket-id "OPS 42"`)
	if got := r.Running().Tasks[0]; got.URL != "http://example.com/new" || got.TicketID != "OPS 42" {
		t.Fatalf("project task references: %+v", got)
	}
	execute(t, s, "no url", "no ticket-id")
	if got := r.Running().Tasks[0]; got.URL != "" || got.TicketID != "" {
		t.Fatalf("task references not removed: %+v", got)
	}
}

func TestTaskCompletionDateLifecycle(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "v1"
	cfg.NextTaskID = 4
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{
		{ID: 1, Title: "new", Project: "home", Status: model.TaskPending, Priority: model.PriorityNormal},
		{ID: 2, Title: "legacy", Status: model.TaskCompleted, Priority: model.PriorityNormal},
		{ID: 3, Title: "previous", Status: model.TaskCompleted, Priority: model.PriorityNormal, CompletedDate: "2020-01-02"},
	}
	r := nruntime.New(cfg)
	s := New(r, "v1")
	before := time.Now().Format("2006-01-02")
	execute(t, s, "conf t", "task 1")
	initial := r.Running()
	if _, err := s.Execute("completed-date 2000-01-01"); err == nil || !reflect.DeepEqual(r.Running(), initial) {
		t.Fatal("completion date accepted on an unfinished task")
	}
	execute(t, s, "status completed")
	after := time.Now().Format("2006-01-02")
	date := r.Running().Tasks[0].CompletedDate
	if date != before && date != after {
		t.Fatalf("completion date = %q, want %q or %q", date, before, after)
	}
	execute(t, s, "status completed")
	if got := r.Running().Tasks[0].CompletedDate; got != date {
		t.Fatalf("repeated completion changed date: %q", got)
	}
	initial = r.Running()
	for _, line := range []string{"completed-date", "completed-date 2027-02-29", "completed-date 2027-1-01", "completed-date 2027-01-01 extra"} {
		if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(r.Running(), initial) {
			t.Errorf("%q was accepted or modified the task: %v", line, err)
		}
	}
	execute(t, s, "completed-date 2000-01-01", "status completed")
	date = "2000-01-01"
	if got := r.Running().Tasks[0].CompletedDate; got != date {
		t.Fatalf("completion date was not updated or was overwritten: %q", got)
	}
	execute(t, s, "exit", "task 2", "status completed", "exit", "task 3", "status completed", "end")
	if got := r.Running().Tasks; got[1].CompletedDate != "" || got[2].CompletedDate != "2020-01-02" {
		t.Fatalf("existing completion dates changed: %+v", got)
	}
	text := Format(r.Running())
	loaded, err := ParseConfig(strings.NewReader(text))
	if err != nil || !reflect.DeepEqual(loaded, r.Running()) {
		t.Fatalf("completion dates did not round-trip: %+v, %v", loaded.Tasks, err)
	}
	if !strings.Contains(text, "completed-date "+date+"\n") {
		t.Fatalf("completion date missing from configuration: %s", text)
	}
	execute(t, s, "use project home", "task 1", "status in-progress")
	if got := r.Running().Tasks[0].CompletedDate; got != "" {
		t.Fatalf("reopening did not clear completion date: %q", got)
	}
	before = time.Now().Format("2006-01-02")
	execute(t, s, "status completed")
	after = time.Now().Format("2006-01-02")
	if got := r.Running().Tasks[0].CompletedDate; got != before && got != after {
		t.Fatalf("recompletion date = %q, want %q or %q", got, before, after)
	}
	execute(t, s, "completed-date 2024-02-29")
	if got := r.Running().Tasks[0].CompletedDate; got != "2024-02-29" {
		t.Fatalf("completion date not editable in project work mode: %q", got)
	}
}

func TestProjectDeletionWithTasks(t *testing.T) {
	cfg := model.Config{
		Version: "v1", Hostname: "NATT", NextTaskID: 7,
		Projects: []model.Project{
			{Name: "Home Lab", Status: model.ProjectActive},
			{Name: "other", Status: model.ProjectActive},
			{Name: "empty", Status: model.ProjectActive},
		},
		Tasks: []model.Task{
			{ID: 1, Title: "one", Project: "Home Lab", Status: model.TaskPending, Priority: model.PriorityNormal},
			{ID: 2, Title: "other", Project: "other", Status: model.TaskPending, Priority: model.PriorityNormal},
			{ID: 3, Title: "three", Project: "HOME LAB", Status: model.TaskCompleted, Priority: model.PriorityNormal},
			{ID: 4, Title: "unassigned", Status: model.TaskPending, Priority: model.PriorityNormal},
			{ID: 6, Title: "six", Project: "Home Lab", Status: model.TaskInProgress, Priority: model.PriorityNormal},
		},
	}
	r := nruntime.New(cfg)
	s := New(r, "v2")
	store := &testStore{cfg: cfg}
	s.SetStore(store)
	execute(t, s, "configure terminal")
	before := r.Running()
	single, err := s.Execute("no project other")
	if err != nil || single.ConfirmDeleteProject == nil ||
		single.Output != "% project \"other\" is referenced by task 2\n" ||
		single.ConfirmDeleteProject.Prompt != "Delete project \"other\" and 1 associated task? [y/N] " {
		t.Fatalf("single-task confirmation: %+v, %v", single, err)
	}
	if !s.CanExecute(`no project "Home Lab" `) || !reflect.DeepEqual(before, r.Running()) {
		t.Fatal("context help changed configuration")
	}
	result, err := s.Execute(`no project "home lab"`)
	if err != nil || result.ConfirmDeleteProject == nil ||
		result.Output != "% project \"Home Lab\" is referenced by tasks 1, 3, 6\n" ||
		result.ConfirmDeleteProject.Prompt != "Delete project \"Home Lab\" and 3 associated tasks? [y/N] " ||
		!reflect.DeepEqual(before, r.Running()) || r.Dirty() {
		t.Fatalf("confirmation: %+v, %v", result, err)
	}
	execute(t, s, "end")
	if _, err := s.ConfirmDeleteProject(result.ConfirmDeleteProject); err == nil || !reflect.DeepEqual(before, r.Running()) {
		t.Fatalf("project deletion outside configuration mode: %v", err)
	}
	execute(t, s, "configure terminal")
	if err := r.Update(func(cfg *model.Config) error {
		cfg.Tasks = append(cfg.Tasks, model.Task{ID: 7, Title: "new", Project: "Home Lab", Status: model.TaskPending, Priority: model.PriorityNormal})
		cfg.NextTaskID = 8
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	changed := r.Running()
	if _, err := s.ConfirmDeleteProject(result.ConfirmDeleteProject); err == nil || !reflect.DeepEqual(changed, r.Running()) {
		t.Fatalf("confirmation accepted changed task list: %v", err)
	}
	r.Reload(cfg, nil)
	result, err = s.Execute(`no project "HOME LAB"`)
	if err != nil || result.ConfirmDeleteProject == nil {
		t.Fatalf("repeat deletion: %+v, %v", result, err)
	}
	deleted, err := s.ConfirmDeleteProject(result.ConfirmDeleteProject)
	if err != nil || deleted.Output != "Project \"Home Lab\" and 3 tasks deleted.\n" {
		t.Fatalf("delete: %+v, %v", deleted, err)
	}
	running := r.Running()
	if len(running.Tasks) != 2 || running.Tasks[0].ID != 2 || running.Tasks[1].ID != 4 ||
		len(running.Projects) != 2 || running.NextTaskID != 7 || !r.Dirty() ||
		!reflect.DeepEqual(r.Startup(), before) {
		t.Fatalf("unexpected cascade: %+v", running)
	}
	if result, err := s.Execute("no project empty"); err != nil || result.ConfirmDeleteProject != nil {
		t.Fatalf("empty project deletion changed behavior: %+v, %v", result, err)
	}
	if _, err := s.Execute("no project missing"); err == nil {
		t.Fatal("missing project accepted")
	}
	execute(t, s, "end", "write memory")
	if r.Dirty() || len(store.cfg.Tasks) != 2 || store.cfg.NextTaskID != 7 {
		t.Fatal("cascade was not saved correctly")
	}
}

func TestTaskConfigurationRoundTripAndValidation(t *testing.T) {
	cfg := model.Config{
		Version: "v1", Hostname: "NATT", NextTaskID: 8,
		Projects: []model.Project{{Name: "home", Status: model.ProjectActive}},
		Tags:     []model.Tag{{Name: "network"}},
		Tasks: []model.Task{{
			ID: 7, Title: `Migrate "nät"`, Project: "home", Tags: []string{"network"},
			Status: model.TaskInProgress, Priority: model.PriorityHigh, Due: "2028-02-29",
			URL: "https://example.com/issue?query=one#details", TicketID: "OPS 42", Notes: []string{"First", "second"},
		}},
	}
	cfg.Normalize()
	text := Format(cfg)
	if !strings.Contains(text, "task 7\n title \"Migrate \\\"nät\\\"\"\n status in-progress\n") {
		t.Fatalf("task title is not in its section:\n%s", text)
	}
	got, err := ParseConfig(strings.NewReader(text))
	if err != nil || !reflect.DeepEqual(got, cfg) || Format(got) != text {
		t.Fatalf("round trip: %#v, %v\n%s", got, err, text)
	}
	got.Tasks[0].Tags[0] = "changed"
	if cfg.Tasks[0].Tags[0] != "network" {
		t.Fatal("task tag slices were shared")
	}
	legacy := strings.Replace(text, "task 7\n title \"Migrate \\\"nät\\\"\"\n", "task 7 \"Migrate \\\"nät\\\"\"\n", 1)
	legacy = strings.Replace(legacy, " notes 1 \"First\"\n notes 2 \"second\"\n", " notes \"First\\nsecond\"\n", 1)
	if loaded, err := ParseConfig(strings.NewReader(legacy)); err != nil || !reflect.DeepEqual(loaded, cfg) || Format(loaded) != text {
		t.Fatalf("legacy task title did not load and normalize: %#v, %v", loaded, err)
	}
	for _, input := range []string{
		"version v1\nnext-task-id 2\n!\ntask 1\n!\nend\n",
		"version v1\nnext-task-id 2\n!\ntask 1\n title \"\"\n!\nend\n",
		"version v1\nnext-task-id 2\n!\ntask 1\n title \"   \"\n!\nend\n",
		"version v1\nnext-task-id 3\n!\ntask 1\n title valid\n!\ntask 2\n!\nend\n",
		"version v1\nnext-task-id 1\n!\ntask 1 title\n!\nend\n",
		"version v1\n!\ntask 1 title\n!\nend\n",
		"version v1\nnext-task-id 3\n!\ntask 1 one\n!\ntask 1 two\n!\nend\n",
		"version v1\nnext-task-id 2\n!\ntask 1 title\n due 2027-02-29\n!\nend\n",
		"version v1\nnext-task-id 2\n!\ntask 1 title\n status completed\n completed-date 2027-02-29\n!\nend\n",
		"version v1\nnext-task-id 2\n!\ntask 1 title\n completed-date 2027-01-01\n!\nend\n",
		"version v1\nnext-task-id 2\n!\ntask 1 title\n project missing\n!\nend\n",
		"version v1\nnext-task-id 2\n!\ntask 1 title\n tag missing\n!\nend\n",
		"version v1\nnext-task-id 2\n!\ntask 0 title\n!\nend\n",
		"version v1\nnext-task-id 2\n!\ntask 1 title\n status invalid\n!\nend\n",
		"version v1\nnext-task-id 2\n!\nproject default\n!\ntask 1 title\n!\nend\n",
	} {
		if _, err := ParseConfig(strings.NewReader(input)); err == nil {
			t.Errorf("accepted invalid task configuration: %q", input)
		}
	}
}

func TestTaskTagsInlineAndLegacyConfiguration(t *testing.T) {
	r := nruntime.New(model.Default())
	s := New(r, "v1")
	execute(t, s, "configure terminal",
		"tag homelab", "exit", "tag maintenance", "exit", "tag security", "exit",
		`tag "home lab"`, "exit", "task new Upgrade Vaultwarden")

	before := r.Running()
	for _, line := range []string{
		"tag homelab missing security",
		`tag homelab "" security`,
	} {
		if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(r.Running(), before) {
			t.Errorf("%q did not fail atomically: %v", line, err)
		}
	}
	execute(t, s, `tag HOMELAB maintenance "home lab" homelab`, "tag security")
	wantTags := []string{"home lab", "homelab", "maintenance", "security"}
	if got := r.Running().Tasks[0].Tags; !reflect.DeepEqual(got, wantTags) {
		t.Fatalf("task tags = %v, want %v", got, wantTags)
	}
	if got := s.Complete(`tag "home lab" main`); !reflect.DeepEqual(got, []string{"maintenance"}) {
		t.Fatalf("inline tag completion = %v", got)
	}
	execute(t, s, "end")
	cfg := r.Running()
	cfg.Version = "v1"
	text := Format(cfg)
	line := " tag \"home lab\" homelab maintenance security\n"
	if !strings.Contains(text, line) || strings.Contains(text, "\n tag homelab\n") {
		t.Fatalf("tags were not serialized on one line:\n%s", text)
	}
	got, err := ParseConfig(strings.NewReader(text))
	if err != nil || !reflect.DeepEqual(got, cfg) {
		t.Fatalf("inline round trip: %#v, %v", got, err)
	}
	legacy := strings.Replace(text, line, " tag \"home lab\"\n tag homelab\n tag maintenance\n tag security\n", 1)
	got, err = ParseConfig(strings.NewReader(legacy))
	if err != nil || !reflect.DeepEqual(got, cfg) || Format(got) != text {
		t.Fatalf("legacy tag lines did not load and normalize: %#v, %v", got, err)
	}
}

func TestLegacyDefaultProjectCanBeRenamedSafely(t *testing.T) {
	legacy := "version v1\nhostname NATT\n!\nproject default\n description \"Existing project\"\n status active\n!\nend\n"
	cfg, err := ParseConfig(strings.NewReader(legacy))
	if err != nil {
		t.Fatal(err)
	}
	r := nruntime.New(cfg)
	s := New(r, "v1")
	execute(t, s, "configure terminal")
	before := r.Running()
	if _, err := s.Execute("task new example"); err == nil || !reflect.DeepEqual(before, r.Running()) {
		t.Fatal("task creation did not guard the conflicting legacy project")
	}
	execute(t, s, "rename project default old-default")
	if len(r.Running().Projects) != 1 || r.Running().Projects[0].Description != "Existing project" {
		t.Fatal("renaming lost project data")
	}
	if _, err := s.Execute("project DEFAULT"); err == nil {
		t.Fatal("reserved default project was created")
	}
	result, err := s.Execute("task new example")
	if err != nil || result.Output != "Created task 1.\n" {
		t.Fatalf("create after migration: %#v, %v", result, err)
	}
}

func TestShowTasksTable(t *testing.T) {
	s := New(nruntime.New(model.Default()), "v1")
	execute(t, s, "configure terminal", "task new example", "end")
	result, err := s.Execute("show task status")
	want := "ID  STATUS      PRIORITY PROJECT   DUE        TITLE\n" +
		"--- ----------- -------- --------- ---------- --------------------------\n" +
		"1   pending     normal   default   -          example\n" +
		"\nTotal: 1 tasks\n"
	if err != nil || result.Output != want {
		t.Fatalf("task table: %v\n%q\nwant:\n%q", err, result.Output, want)
	}
	result, err = s.Execute("show task status project DEFAULT")
	if err != nil || result.Output != want {
		t.Fatalf("default project filter: %v\n%q\nwant:\n%q", err, result.Output, want)
	}
}

func TestOverdueFilterAndInfobarNotice(t *testing.T) {
	now := time.Now()
	day := func(offset int) string { return now.AddDate(0, 0, offset).Format("2006-01-02") }
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "admin", Privilege: model.PrivilegeAdmin}}
	cfg.Tasks = []model.Task{
		{ID: 1, Title: "late", Owner: "admin", Status: model.TaskPending, Priority: model.PriorityNormal, Due: day(-3)},
		{ID: 2, Title: "today", Owner: "admin", Status: model.TaskPending, Priority: model.PriorityNormal, Due: day(0)},
		{ID: 3, Title: "later", Owner: "admin", Status: model.TaskPending, Priority: model.PriorityNormal, Due: day(5)},
		{ID: 4, Title: "done", Owner: "admin", Status: model.TaskCompleted, Priority: model.PriorityNormal, Due: day(-9)},
	}
	s := remoteSession(t, nruntime.New(cfg), "admin")
	defer s.Close()
	result, err := s.Execute("show task status overdue")
	if err != nil || !strings.Contains(result.Output, "late") || strings.Contains(result.Output, "today") ||
		strings.Contains(result.Output, "later") || strings.Contains(result.Output, "done") {
		t.Fatalf("overdue filter: %q, %v", result.Output, err)
	}
	for _, cmd := range []string{"show task status today", "show task status mine today"} {
		result, err = s.Execute(cmd)
		if err != nil || !strings.Contains(result.Output, "today") || strings.Contains(result.Output, "late") ||
			strings.Contains(result.Output, "later") || strings.Contains(result.Output, "done") {
			t.Fatalf("%s: %q, %v", cmd, result.Output, err)
		}
	}
	result, err = s.Execute("show task status mine week")
	if err != nil || !strings.Contains(result.Output, "today") || !strings.Contains(result.Output, "later") ||
		strings.Contains(result.Output, "late\n") || strings.Contains(result.Output, "done") {
		t.Fatalf("week filter: %q, %v", result.Output, err)
	}
	if got := s.Status().Text; got != "admin (SSH) - 1 overdue, 1 due today" {
		t.Fatalf("status: %q", got)
	}
	execute(t, s, "configure terminal", "no infobar due")
	if got := s.Status().Text; got != "admin (SSH)" {
		t.Fatalf("hidden status: %q", got)
	}
	if !strings.Contains(Format(s.runtime.Running()), " no infobar due\n") {
		t.Fatal("setting not serialized")
	}
	execute(t, s, "infobar due")
	if got := s.Status().Text; got != "admin (SSH) - 1 overdue, 1 due today" {
		t.Fatalf("re-enabled status: %q", got)
	}
}
