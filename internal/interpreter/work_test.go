package interpreter

import (
	"reflect"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func TestProjectWorkMode(t *testing.T) {
	cfg := model.Config{
		Hostname: "NATT", NextTaskID: 5,
		Projects: []model.Project{{Name: "Home Lab", Status: model.ProjectActive}, {Name: "other", Status: model.ProjectActive}},
		Tags:     []model.Tag{{Name: "network"}},
		Tasks: []model.Task{
			{ID: 1, Title: "open home", Project: "Home Lab", Status: model.TaskPending, Priority: model.PriorityNormal},
			{ID: 2, Title: "done home", Project: "Home Lab", Status: model.TaskCompleted, Priority: model.PriorityNormal},
			{ID: 3, Title: "other project", Project: "other", Status: model.TaskPending, Priority: model.PriorityNormal},
			{ID: 4, Title: "unassigned", Status: model.TaskPending, Priority: model.PriorityNormal},
		},
	}
	r := nruntime.New(cfg)
	s := New(r, "v1")
	store := &testStore{cfg: cfg}
	s.SetStore(store)
	before := r.Running()
	for _, line := range []string{"work project missing", "work project", "work project home extra"} {
		if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(before, r.Running()) || s.Prompt() != "NATT# " {
			t.Errorf("%q changed state or succeeded: %v", line, err)
		}
	}
	if !s.CanExecute(`work project "home lab" `) || s.Prompt() != "NATT# " {
		t.Fatal("work mode preview changed the session or was rejected")
	}
	execute(t, s, `work project "home LAB"`)
	if got := s.Prompt(); got != "NATT(project-Home Lab)# " {
		t.Fatalf("project prompt: %q", got)
	}
	for _, tc := range []struct {
		command string
		include []string
		exclude []string
	}{
		{"show task brief", []string{"open home", "Total: 1 tasks"}, []string{"done home", "other project", "unassigned"}},
		{"show task brief all", []string{"open home", "done home", "Total: 2 tasks"}, []string{"other project", "unassigned"}},
		{"show task brief p", []string{"open home", "Total: 1 tasks"}, []string{"done home", "other project"}},
		{"show task brief completed", []string{"done home", "Total: 1 tasks"}, []string{"open home", "other project"}},
		{"show task 2", []string{"done home"}, nil},
	} {
		result, err := s.Execute(tc.command)
		if err != nil {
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
	for _, line := range []string{"task new forbidden", "no task 1", "task 3", "show task 3", "show task brief project other", "show task brief invalid"} {
		if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(before, r.Running()) {
			t.Errorf("%q changed state or succeeded: %v", line, err)
		}
	}
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"task ", []string{"1", "2"}},
		{"show task ", []string{"1", "2", "brief"}},
		{"show task brief ", []string{"all", "completed", "in-progress", "pending"}},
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
	execute(t, s, "end", "write memory", "work project other", "task 1", "status completed", "end")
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

func TestDefaultProjectWorkMode(t *testing.T) {
	cfg := model.Default()
	cfg.Tasks = []model.Task{{ID: 1, Title: "default task", Status: model.TaskPending, Priority: model.PriorityNormal}}
	cfg.NextTaskID = 2
	r := nruntime.New(cfg)
	s := New(r, "v1")
	execute(t, s, "work project DEFAULT")
	if s.Prompt() != "NATT(project-default)# " {
		t.Fatalf("default prompt: %q", s.Prompt())
	}
	result, err := s.Execute("show task brief")
	if err != nil || !strings.Contains(result.Output, "default task") {
		t.Fatalf("default tasks: %q, %v", result.Output, err)
	}
	for _, command := range []string{"description forbidden", "status completed", "color blue", "no description", "task new forbidden"} {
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
	if _, err := s.Execute("work project default"); err == nil || !strings.Contains(err.Error(), "rename") {
		t.Fatal("legacy default project should require migration")
	}
}
