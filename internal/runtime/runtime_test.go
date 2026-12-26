package runtime

import (
	"errors"
	"testing"

	"github.com/bitcanon/natt/internal/model"
)

func TestSnapshotsAndDirtyState(t *testing.T) {
	initial := model.Config{Hostname: "NATT", Projects: []model.Project{{Name: "home", Status: model.ProjectActive}}}
	r := New(initial)
	initial.Projects[0].Name = "changed"
	snapshot := r.Running()
	snapshot.Projects[0].Name = "changed"
	if r.Dirty() || r.Running().Projects[0].Name != "home" {
		t.Fatal("runtime was not isolated from snapshots")
	}

	var leaked *model.Config
	if err := r.Update(func(c *model.Config) error {
		leaked = c
		c.Projects[0].Description = "network"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	leaked.Projects[0].Description = "changed"
	if !r.Dirty() || r.Startup().Projects[0].Description != "" || r.Running().Projects[0].Description != "network" {
		t.Fatal("running and startup snapshots were not isolated")
	}
	wantErr := errors.New("rejected")
	if err := r.Update(func(c *model.Config) error {
		c.Projects[0].Description = "rejected"
		return wantErr
	}); !errors.Is(err, wantErr) || r.Running().Projects[0].Description != "network" {
		t.Fatal("failed update modified running-config")
	}
	r.Saved(r.Running())
	if r.Dirty() || r.Startup().Projects[0].Description != "network" {
		t.Fatal("saved configuration not reflected in startup")
	}
	if err := r.Update(func(c *model.Config) error {
		c.Tags = append(c.Tags, model.Tag{Name: "temporary"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r.Reload(initial)
	if r.Dirty() || r.Running().Projects[0].Name != "changed" || len(r.Running().Tags) != 0 {
		t.Fatal("reload did not replace both snapshots")
	}
}

func TestTaskTagSnapshotsAreIndependent(t *testing.T) {
	cfg := model.Config{Tasks: []model.Task{{ID: 1, Tags: []string{"network"}}}}
	r := New(cfg)
	cfg.Tasks[0].Tags[0] = "changed"
	running := r.Running()
	running.Tasks[0].Tags[0] = "also changed"
	if got := r.Running().Tasks[0].Tags[0]; got != "network" || r.Dirty() {
		t.Fatalf("task tags leaked across snapshots: %q", got)
	}
}
