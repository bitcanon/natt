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
	r.Reload(initial, nil)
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

func TestThemeSnapshotsStayMatched(t *testing.T) {
	r := New(model.Default())
	palette := map[string]string{"prompt-hostname": "one"}
	r.SetTheme("one", palette)
	palette["prompt-hostname"] = "modified"
	copy := r.Colors()
	copy.Palette["prompt-hostname"] = "modified"
	if got := r.Colors().Color("prompt-hostname"); got != "one" {
		t.Fatalf("palette escaped runtime: %q", got)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			r.SetTheme("one", map[string]string{"prompt-hostname": "one"})
			r.SetTheme("two", map[string]string{"prompt-hostname": "two"})
		}
	}()
	for i := 0; i < 1000; i++ {
		cfg, colors := r.RunningWithPalette()
		if cfg.Theme != colors["prompt-hostname"] {
			t.Errorf("configuration and palette differ: %q, %q", cfg.Theme, colors["prompt-hostname"])
			break
		}
		<-done
	}
}

func TestSavedSnapshotPreservesConcurrentThemeAndPreviews(t *testing.T) {
	r := New(model.Default())
	saved := r.Running()
	saved.Version = "v2"
	r.SetTheme("flash:themes/new.theme", map[string]string{"prompt-hostname": "red"})
	r.SetColorOverride("prompt-hostname", "blue")
	r.Saved(saved)
	if r.Startup().Theme != "" || r.Running().Theme != "flash:themes/new.theme" ||
		r.Running().Version != "v2" || r.Colors().Color("prompt-hostname") != "blue" || !r.Dirty() {
		t.Fatal("saving a snapshot discarded a concurrent change")
	}
	r.ClearColorOverrides("")
	if r.Colors().Color("prompt-hostname") != "red" {
		t.Fatal("save changed the base palette")
	}
}
