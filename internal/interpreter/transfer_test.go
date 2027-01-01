package interpreter_test

import (
	"math"
	"path/filepath"
	"reflect"
	"strings"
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

func TestImportTaskIDLimit(t *testing.T) {
	for _, tc := range []struct {
		name string
		next int
		data string
		fail bool
	}{
		{name: "last available ID", next: math.MaxInt32 - 1, data: `[{"title":"One"}]`},
		{name: "IDs exhausted", next: math.MaxInt32, data: `[{"title":"One"}]`, fail: true},
		{name: "batch exceeds remaining IDs", next: math.MaxInt32 - 1, data: `[{"title":"One"},{"title":"Two"}]`, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := model.Default()
			cfg.NextTaskID = tc.next
			state := nruntime.New(cfg)
			session := interpreter.New(state, "v1")
			flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
			session.SetFlashStore(flash)
			if err := flash.WriteExport("tasks.json", []byte(tc.data), false); err != nil {
				t.Fatal(err)
			}
			_, err := session.Execute("import tasks json tasks.json")
			if tc.fail {
				if err == nil || !strings.Contains(err.Error(), "no task IDs remain") {
					t.Fatalf("expected exhausted IDs error, got %v", err)
				}
				if !reflect.DeepEqual(state.Running(), cfg) {
					t.Fatal("failed import changed running configuration")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			running := state.Running()
			if len(running.Tasks) != 1 || running.Tasks[0].ID != tc.next || running.NextTaskID != math.MaxInt32 {
				t.Fatalf("unexpected imported IDs: tasks=%+v next=%d", running.Tasks, running.NextTaskID)
			}
		})
	}
}
