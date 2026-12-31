package storage

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/model"
)

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "natt", "startup.config")
	store := File{Path: path}
	if cfg, err := store.Load(); err != nil || !reflect.DeepEqual(cfg, model.Default()) {
		t.Fatalf("missing config: %#v, %v", cfg, err)
	}
	cfg := model.Config{Version: "v1", Hostname: "ROUTER", Projects: []model.Project{{Name: "home", Status: model.ProjectActive, Description: "test"}}, Tags: []model.Tag{{Name: "network"}}}
	cfg.Users = []model.User{{Name: "alice", Privilege: model.PrivilegeUser}}
	cfg.Projects[0].Owner = "alice"
	cfg.Projects[0].Priority = model.PriorityHigh
	cfg.Projects[0].Due = "2028-02-29"
	cfg.Projects[0].URL = "https://example.com/project"
	cfg.Theme = "flash:themes/natt.theme"
	cfg.Normalize()
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil || !reflect.DeepEqual(got, cfg) {
		t.Fatalf("load: %#v, %v", got, err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(before), "theme flash:themes/natt.theme\n") || strings.Contains(string(before), "\ncolor ") {
		t.Fatalf("unexpected theme configuration:\n%s", before)
	}
	badTheme := cfg.Clone()
	badTheme.Theme = "missing"
	if err := store.Save(badTheme); err == nil {
		t.Fatal("invalid theme saved")
	}
	bad := cfg.Clone()
	bad.Projects[0].Status = "invalid"
	if err := store.Save(bad); err == nil {
		t.Fatal("invalid configuration saved")
	}
	for _, invalid := range []model.Config{
		func() model.Config { c := cfg.Clone(); c.Projects[0].Owner = "missing"; return c }(),
		func() model.Config { c := cfg.Clone(); c.Projects[0].Priority = "urgent"; return c }(),
		func() model.Config { c := cfg.Clone(); c.Projects[0].Due = "2027-02-29"; return c }(),
		func() model.Config { c := cfg.Clone(); c.Projects[0].URL = "invalid"; return c }(),
	} {
		if err := store.Save(invalid); err == nil {
			t.Fatal("invalid project properties were saved")
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("failed save changed startup-config: %v", err)
	}
	if err := os.WriteFile(path, []byte("version v1\nproject home\n status invalid\n!\nend\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err == nil || !strings.Contains(err.Error(), "line 3") {
		t.Fatalf("invalid config: %v", err)
	}
	if _, err := LoadStartup(filepath.Dir(path)); err == nil {
		t.Fatal("expected directory read error")
	}
}

func TestFailedRenameCleansTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "startup.config")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	marker := filepath.Join(path, "existing")
	if err := os.WriteFile(marker, []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := model.Default()
	cfg.Version = "v1"
	if err := (File{Path: path}).Save(cfg); err == nil {
		t.Fatal("expected rename to fail")
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "unchanged" {
		t.Fatalf("existing destination changed: %q, %v", data, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "startup.config" {
		t.Fatalf("temporary file was not cleaned up: %v, %v", entries, err)
	}
}

func TestTaskPersistenceAndFailedSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "startup.config")
	store := File{Path: path}
	cfg := model.Config{
		Version: "v1", Hostname: "NATT", NextTaskID: 8,
		Projects: []model.Project{{Name: "home", Status: model.ProjectActive}},
		Tags:     []model.Tag{{Name: "network"}},
		Tasks: []model.Task{{
			ID: 7, Title: "Replace switch", Project: "home", Tags: []string{"network"},
			Status: model.TaskCompleted, Priority: model.PriorityHigh, Due: "2027-01-15", CompletedDate: "2027-01-14",
			URL: "https://example.com/ticket/42?view=full", TicketID: "OPS-42",
			Notes: []string{"Schedule downtime", "", `Check "backup" \ first`, ""},
		}},
	}
	cfg.Normalize()
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || !reflect.DeepEqual(loaded, cfg) {
		t.Fatalf("load tasks: %#v, %v", loaded, err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(before), "task 7\n title \"Replace switch\"\n") {
		t.Fatalf("saved task title is not in its section:\n%s", before)
	}
	for _, invalid := range []model.Config{
		func() model.Config { c := cfg.Clone(); c.Tasks[0].Title = ""; return c }(),
		func() model.Config { c := cfg.Clone(); c.NextTaskID = 7; return c }(),
		func() model.Config { c := cfg.Clone(); c.Tasks[0].Project = "missing"; return c }(),
		func() model.Config { c := cfg.Clone(); c.Tasks[0].Due = "2027-02-29"; return c }(),
		func() model.Config { c := cfg.Clone(); c.Tasks[0].CompletedDate = "2027-02-29"; return c }(),
		func() model.Config { c := cfg.Clone(); c.Tasks[0].URL = "invalid"; return c }(),
		func() model.Config { c := cfg.Clone(); c.Tasks[0].Status = model.TaskPending; return c }(),
	} {
		if err := store.Save(invalid); err == nil {
			t.Fatal("invalid task configuration was saved")
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(before) {
			t.Fatalf("failed save changed the file: %v", err)
		}
	}
	cfg.Tasks = nil
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.Load()
	if err != nil || loaded.NextTaskID != 8 || len(loaded.Tasks) != 0 {
		t.Fatalf("deleted task ID counter was not preserved: %#v, %v", loaded, err)
	}
}
