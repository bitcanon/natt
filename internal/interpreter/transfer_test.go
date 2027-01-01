package interpreter_test

import (
	"path/filepath"
	"testing"

	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/storage"
)

func TestExportImportTasks(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive, Priority: model.PriorityNormal}}
	cfg.Tasks = []model.Task{{ID: 1, Title: "One", Project: "home", Status: model.TaskPending, Priority: model.PriorityHigh}}
	cfg.NextTaskID = 2
	state := nruntime.New(cfg)
	session := interpreter.New(state, "v1")
	session.SetFlashStore(storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")})

	for _, format := range []string{"json", "csv", "markdown"} {
		name := "out-" + format
		if _, err := session.Execute("export tasks " + format + " " + name); err != nil {
			t.Fatal(format, err)
		}
		if _, err := session.Execute("export tasks " + format + " " + name); err == nil {
			t.Fatal("overwrote an existing export")
		}
		if _, err := session.Execute("import tasks " + format + " " + name); err != nil {
			t.Fatal(format, err)
		}
		if _, err := session.Execute("export tasks " + format); err != nil {
			t.Fatal(format, err)
		}
	}
	tasks := state.Running().Tasks
	if len(tasks) != 8 || tasks[7].ID != 8 || tasks[7].Title != "One" || tasks[7].Project != "home" {
		t.Fatalf("unexpected tasks: %+v", tasks)
	}
	if _, err := session.Execute("import tasks json ../x"); err == nil {
		t.Fatal("accepted path traversal")
	}
}
