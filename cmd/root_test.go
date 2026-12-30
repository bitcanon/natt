package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/storage"
)

func TestStartupLoadsFlashTheme(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{Directory: filepath.Join(dir, "config")}
	paths.LegacyStartupConfig = filepath.Join(paths.Directory, "startup.config")
	flashDir := filepath.Join(dir, "flash")
	if err := withState(paths, flashDir, func(state *nruntime.Runtime, _ interpreter.Store, session *interpreter.Session) error {
		if len(state.Colors().Palette) != 0 {
			t.Fatal("default startup is not colorless")
		}
		for _, command := range []string{"conf t", "theme flash:themes/natt.theme", "end", "write memory"} {
			if _, err := session.Execute(command); err != nil {
				t.Fatalf("%s: %v", command, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	themePath := filepath.Join(flashDir, "themes", "natt.theme")
	if err := os.WriteFile(themePath, []byte("color prompt-hostname #010203\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := withState(paths, flashDir, func(state *nruntime.Runtime, _ interpreter.Store, _ *interpreter.Session) error {
		if got := state.Colors().Color("prompt-hostname"); got != "#010203" {
			t.Fatalf("startup loaded prompt color %q", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(themePath, []byte("color prompt-hostname #invalid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	called := false
	err := withState(paths, flashDir, func(_ *nruntime.Runtime, _ interpreter.Store, _ *interpreter.Session) error {
		called = true
		return nil
	})
	if err == nil || called {
		t.Fatalf("startup accepted invalid theme: called=%v, error=%v", called, err)
	}
}

func TestStartupFlashMigration(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{Directory: filepath.Join(dir, "config")}
	paths.LegacyStartupConfig = filepath.Join(paths.Directory, "startup.config")
	flashDir := filepath.Join(dir, "custom-flash")
	legacy := model.Default()
	legacy.Version = "v1"
	legacy.Hostname = "MIGRATED"
	if err := (storage.File{Path: paths.LegacyStartupConfig}).Save(legacy); err != nil {
		t.Fatal(err)
	}
	oldBytes, err := os.ReadFile(paths.LegacyStartupConfig)
	if err != nil {
		t.Fatal(err)
	}
	err = withState(paths, flashDir, func(state *nruntime.Runtime, store interpreter.Store, session *interpreter.Session) error {
		if state.Running().Hostname != "MIGRATED" || state.Startup().Hostname != "MIGRATED" {
			t.Fatal("previous startup configuration was not loaded")
		}
		listing, err := session.Execute("dir flash:")
		if err != nil || !strings.Contains(listing.Output, "startup-config") {
			t.Fatalf("startup-config not visible in flash: %+v, %v", listing, err)
		}
		for _, line := range []string{"delete flash:startup-config", "copy run flash:startup-config", "copy flash:startup-config start"} {
			if _, err := session.Execute(line); err == nil {
				t.Errorf("allowed protected operation %q", line)
			}
		}
		if _, err := session.Execute("copy run startup-config.config"); err != nil {
			t.Fatalf("existing backup name no longer supported: %v", err)
		}
		for _, line := range []string{"configure terminal", "hostname SAVED", "end", "write memory"} {
			if _, err := session.Execute(line); err != nil {
				t.Fatalf("%s: %v", line, err)
			}
		}
		if saved, err := store.Load(); err != nil || saved.Hostname != "SAVED" {
			t.Fatalf("write memory did not update flash startup: %+v, %v", saved, err)
		}
		restore, err := session.Execute("copy flash:startup-config.config start")
		if err != nil || restore.ConfirmFlash == nil {
			t.Fatalf("restore prompt: %+v, %v", restore, err)
		}
		if _, err := session.ConfirmFlash(restore.ConfirmFlash); err != nil {
			t.Fatal(err)
		}
		if state.Running().Hostname != "SAVED" || state.Startup().Hostname != "MIGRATED" {
			t.Fatal("restore did not preserve the running configuration")
		}
		reload, err := session.Execute("reload")
		if err != nil || !reload.ConfirmReload {
			t.Fatalf("reload prompt: %+v, %v", reload, err)
		}
		if _, err := session.ConfirmReload(); err != nil || state.Running().Hostname != "MIGRATED" {
			t.Fatalf("reload did not apply flash startup: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(paths.LegacyStartupConfig); !os.IsNotExist(err) {
		t.Fatalf("old active startup path remains: %v", err)
	}
	backups, err := filepath.Glob(filepath.Join(paths.Directory, "startup.config.migrated-*"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("previous startup backup: %v, %v", backups, err)
	}
	if data, err := os.ReadFile(backups[0]); err != nil || string(data) != string(oldBytes) {
		t.Fatalf("previous startup backup changed: %q, %v", data, err)
	}
	err = withState(paths, flashDir, func(state *nruntime.Runtime, _ interpreter.Store, _ *interpreter.Session) error {
		if state.Running().Hostname != "MIGRATED" {
			t.Fatal("flash startup was not loaded on restart")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLogSurvivesProcessRestarts(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{Directory: filepath.Join(dir, "config"), LegacyStartupConfig: filepath.Join(dir, "config", "startup.config")}
	flash := filepath.Join(dir, "flash")
	for i := 0; i < 2; i++ {
		if err := withState(paths, flash, func(_ *nruntime.Runtime, _ interpreter.Store, session *interpreter.Session) error {
			for _, line := range []string{"configure terminal", "project home", "end"} {
				if _, err := session.Execute(line); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	lines, err := (&storage.LogBuffer{Flash: storage.Flash{Directory: flash}}).Read()
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(lines, "\n")
	if strings.Count(text, "NATT started") != 2 || strings.Count(text, "NATT stopped") != 2 ||
		strings.Count(text, `Project "home" created`) != 2 {
		t.Fatalf("events missing after restart:\n%s", text)
	}
}

func TestStartupFlashMigrationPreservesExistingFiles(t *testing.T) {
	for _, invalidLegacy := range []bool{false, true} {
		t.Run(map[bool]string{false: "flash takes precedence", true: "invalid legacy"}[invalidLegacy], func(t *testing.T) {
			dir := t.TempDir()
			paths := config.Paths{Directory: filepath.Join(dir, "config"), LegacyStartupConfig: filepath.Join(dir, "config", "startup.config")}
			if err := os.MkdirAll(paths.Directory, 0o700); err != nil {
				t.Fatal(err)
			}
			legacy := []byte("invalid configuration\n")
			if err := os.WriteFile(paths.LegacyStartupConfig, legacy, 0o600); err != nil {
				t.Fatal(err)
			}
			flashDir := filepath.Join(dir, "flash")
			startup := storage.FlashStartup{Flash: storage.Flash{Directory: flashDir}}
			if !invalidLegacy {
				cfg := model.Config{Version: "v1", Hostname: "FLASH"}
				if err := startup.Save(cfg); err != nil {
					t.Fatal(err)
				}
			}
			called := false
			err := withState(paths, flashDir, func(state *nruntime.Runtime, _ interpreter.Store, _ *interpreter.Session) error {
				called = true
				if state.Running().Hostname != "FLASH" {
					t.Fatal("did not use existing flash startup")
				}
				return nil
			})
			if invalidLegacy && (err == nil || called) || !invalidLegacy && (err != nil || !called) {
				t.Fatalf("migration result: called=%v, err=%v", called, err)
			}
			if data, err := os.ReadFile(paths.LegacyStartupConfig); err != nil || string(data) != string(legacy) {
				t.Fatalf("legacy file changed: %q, %v", data, err)
			}
			if invalidLegacy {
				if _, err := os.Lstat(filepath.Join(flashDir, interpreter.StartupFlashName)); !os.IsNotExist(err) {
					t.Fatalf("invalid startup was migrated: %v", err)
				}
			}
		})
	}
}

func TestFlashLockAcrossConfigurationDirectories(t *testing.T) {
	dir := t.TempDir()
	paths := func(name string) config.Paths {
		directory := filepath.Join(dir, name)
		return config.Paths{Directory: directory, LegacyStartupConfig: filepath.Join(directory, "startup.config")}
	}
	flashDir := filepath.Join(dir, "flash")
	err := withState(paths("first"), flashDir, func(_ *nruntime.Runtime, _ interpreter.Store, _ *interpreter.Session) error {
		err := withState(paths("second"), flashDir, func(_ *nruntime.Runtime, _ interpreter.Store, _ *interpreter.Session) error {
			t.Fatal("shared flash lock was not held")
			return nil
		})
		if err == nil || !strings.Contains(err.Error(), "flash storage is in use") {
			t.Fatalf("shared flash lock: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
