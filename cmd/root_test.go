package cmd

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/storage"
)

func TestCleanStartupAndWriteErase(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{Directory: filepath.Join(dir, "config")}
	paths.LegacyStartupConfig = filepath.Join(paths.Directory, "startup.config")
	flash := storage.Flash{Directory: filepath.Join(dir, "flash")}
	err := withState(paths, flash.Directory, func(state *nruntime.Runtime, store interpreter.Store, session *interpreter.Session) error {
		cfg := state.Running()
		admin := auth.FindUser(cfg, "admin")
		if admin == nil || admin.Privilege != model.PrivilegeAdmin || len(cfg.Projects) < 2 || len(cfg.Tasks) < 3 ||
			cfg.Theme != "flash:themes/natt.theme" || len(state.Colors().Palette) == 0 {
			t.Fatalf("clean startup = %+v", cfg)
		}
		if ok, err := auth.VerifyPassword(admin.PasswordHash, "natt"); err != nil || !ok {
			t.Fatalf("initial password: %v, %v", ok, err)
		}
		if _, err := os.Stat(filepath.Join(flash.Directory, "startup-config")); err != nil {
			t.Fatalf("clean configuration was not saved: %v", err)
		}
		if err := serveCommand("", paths, state, store, flash); err == nil || !strings.Contains(err.Error(), "change the initial admin password") {
			t.Fatalf("server accepted initial password: %v", err)
		}
		for _, line := range []string{"conf t", "user admin"} {
			if _, err := session.Execute(line); err != nil {
				t.Fatalf("%s: %v", line, err)
			}
		}
		if err := session.SetPassword("a new password"); err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{"end", "write memory"} {
			if _, err := session.Execute(line); err != nil {
				t.Fatalf("%s: %v", line, err)
			}
		}
		if blocked, err := initialPasswordInUse(state.Running()); err != nil || blocked {
			t.Fatalf("changed password remains blocked: %v, %v", blocked, err)
		}
		if err := flash.Save("backup", state.Running(), false); err != nil {
			t.Fatal(err)
		}
		custom := filepath.Join(flash.Directory, "themes", "custom.theme")
		if err := os.WriteFile(custom, []byte("custom"), 0o600); err != nil {
			t.Fatal(err)
		}
		hostKey := filepath.Join(paths.Directory, "ssh_host_ed25519_key")
		if err := os.WriteFile(hostKey, []byte("host key"), 0o600); err != nil {
			t.Fatal(err)
		}
		examplePath := filepath.Join(flash.Directory, "example", "startup.config")
		example, err := os.ReadFile(examplePath)
		if err != nil {
			t.Fatal(err)
		}
		edited := strings.Replace(string(example), "Explore your projects", "Explore the edited example", 1)
		if edited == string(example) {
			t.Fatal("example task was not present")
		}
		if err := os.WriteFile(examplePath, []byte(edited), 0o600); err != nil {
			t.Fatal(err)
		}
		erase := func(command string) {
			t.Helper()
			before := state.Running()
			result, err := session.Execute(command)
			if err != nil || result.ConfirmFlash == nil {
				t.Fatalf("%s: %+v, %v", command, result, err)
			}
			if !reflect.DeepEqual(before, state.Running()) {
				t.Fatal("configuration changed before confirmation")
			}
			if _, err := session.ConfirmFlash(result.ConfirmFlash); err != nil {
				t.Fatal(err)
			}
			if state.Dirty() || !reflect.DeepEqual(state.Running(), state.Startup()) {
				t.Fatal("reset did not immediately save and apply configuration")
			}
		}
		remote := interpreter.New(state, "v1")
		remote.SetStore(store)
		remote.SetFlashStore(flash)
		if err := remote.SetRemoteUser("admin"); err != nil {
			t.Fatal(err)
		}
		if _, err := remote.Execute("write erase"); err == nil || !strings.Contains(err.Error(), "local console") {
			t.Fatalf("remote reset: %v", err)
		}
		pending, err := session.Execute("write erase")
		if err != nil || pending.ConfirmFlash == nil {
			t.Fatalf("reset confirmation: %+v, %v", pending, err)
		}
		if err := remote.StartInteractive(); err != nil {
			t.Fatal(err)
		}
		if _, err := session.ConfirmFlash(pending.ConfirmFlash); err == nil || !strings.Contains(err.Error(), "other sessions") {
			t.Fatalf("reset with another session: %v", err)
		}
		remote.Close()
		if err := flash.DeleteTheme("flash:themes/natt.theme"); err != nil {
			t.Fatal(err)
		}
		erase("write erase")
		reset := state.Running()
		admin = auth.FindUser(reset, "admin")
		if admin == nil || len(reset.Projects) != 0 || len(reset.Tasks) != 0 || reset.Theme != "flash:themes/natt.theme" {
			t.Fatalf("reset did not restore minimal defaults: %+v", reset)
		}
		if ok, err := auth.VerifyPassword(admin.PasswordHash, "natt"); err != nil || !ok {
			t.Fatalf("reset password: %v, %v", ok, err)
		}
		if exists, err := flash.Exists("backup"); err != nil || !exists {
			t.Fatalf("backup lost: %v, %v", exists, err)
		}
		if data, err := os.ReadFile(custom); err != nil || string(data) != "custom" {
			t.Fatalf("custom theme lost: %q, %v", data, err)
		}
		if _, err := os.Stat(hostKey); err != nil {
			t.Fatalf("ordinary reset removed host key: %v", err)
		}
		erase("write erase example")
		reset = state.Running()
		if len(reset.Tasks) != 3 || reset.Tasks[0].Title != "Explore the edited example" {
			t.Fatalf("edited example not restored: %+v", reset.Tasks)
		}
		if err := os.WriteFile(examplePath, []byte("invalid configuration\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := session.Execute("write erase example")
		if err != nil || result.ConfirmFlash == nil {
			t.Fatalf("invalid example prompt: %+v, %v", result, err)
		}
		before := state.Running()
		if _, err := session.ConfirmFlash(result.ConfirmFlash); err == nil || !reflect.DeepEqual(before, state.Running()) {
			t.Fatal("invalid example changed running configuration")
		}
		if err := state.Log(5, "TEST", "SENTINEL", "old log entry"); err != nil {
			t.Fatal(err)
		}
		erase("write erase full")
		if len(state.Running().Tasks) != 0 {
			t.Fatal("full reset did not apply minimal defaults")
		}
		if exists, err := flash.Exists("backup"); err != nil || exists {
			t.Fatalf("full reset retained backup: %v, %v", exists, err)
		}
		for _, path := range []string{custom, hostKey} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("full reset retained %s: %v", path, err)
			}
		}
		if _, err := flash.LoadExample(); err != nil {
			t.Fatalf("full reset did not restore the bundled example: %v", err)
		}
		lines, err := state.Logs()
		if err != nil || strings.Contains(strings.Join(lines, "\n"), "old log entry") {
			t.Fatalf("full reset retained old logs: %v, %v", lines, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := withState(paths, flash.Directory, func(state *nruntime.Runtime, _ interpreter.Store, _ *interpreter.Session) error {
		if len(state.Running().Projects) != 0 || len(state.Running().Tasks) != 0 {
			t.Fatal("minimal reset did not persist across restart")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestStartupLoadsFlashTheme(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{Directory: filepath.Join(dir, "config")}
	paths.LegacyStartupConfig = filepath.Join(paths.Directory, "startup.config")
	flashDir := filepath.Join(dir, "flash")
	themePath := filepath.Join(flashDir, "themes", "custom.theme")
	if err := os.MkdirAll(filepath.Dir(themePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(themePath, []byte("color prompt-hostname blue\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := withState(paths, flashDir, func(state *nruntime.Runtime, _ interpreter.Store, session *interpreter.Session) error {
		if state.Running().Theme != "flash:themes/natt.theme" || len(state.Colors().Palette) == 0 {
			t.Fatal("default startup did not load the natt theme")
		}
		for _, command := range []string{"conf t", "theme flash:themes/custom.theme", "end", "write memory"} {
			if _, err := session.Execute(command); err != nil {
				t.Fatalf("%s: %v", command, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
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
	for _, test := range []struct {
		name  string
		setup func() error
	}{
		{"invalid", func() error { return os.WriteFile(themePath, []byte("color prompt-hostname #invalid\n"), 0o600) }},
		{"missing", func() error { return os.Remove(themePath) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.setup(); err != nil {
				t.Fatal(err)
			}
			previous, err := (&storage.LogBuffer{Flash: storage.Flash{Directory: flashDir}}).Read()
			if err != nil {
				t.Fatal(err)
			}
			previousErrors := strings.Count(strings.Join(previous, "\n"), "%SYS-3-STARTUP_ERROR:")
			err = withState(paths, flashDir, func(state *nruntime.Runtime, store interpreter.Store, _ *interpreter.Session) error {
				if len(state.Colors().Palette) != 0 || state.Running().Theme != "" {
					t.Fatal("invalid theme did not fall back to colorless output")
				}
				saved, err := store.Load()
				if err != nil {
					t.Fatal(err)
				}
				if saved.Theme != "flash:themes/custom.theme" || state.Startup().Theme != saved.Theme {
					t.Fatal("startup theme selection was not preserved")
				}
				lines, err := state.Logs()
				text := strings.Join(lines, "\n")
				if err != nil || !strings.Contains(text, "%SYS-3-STARTUP_ERROR: load startup theme:") ||
					strings.Count(text, "%SYS-3-STARTUP_ERROR:") != previousErrors+1 {
					t.Fatalf("startup error missing from log: %v, %v", lines, err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	if err := os.WriteFile(themePath, []byte("color prompt-hostname #010203\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := withState(paths, flashDir, func(state *nruntime.Runtime, _ interpreter.Store, _ *interpreter.Session) error {
		if got := state.Colors().Color("prompt-hostname"); got != "#010203" {
			t.Fatalf("restored startup theme color = %q", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestStartupReportsPersonalThemeFailure(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{Directory: filepath.Join(dir, "config")}
	flash := storage.Flash{Directory: filepath.Join(dir, "flash")}
	cfg := model.Default()
	cfg.Version = "v1"
	cfg.Theme = "flash:themes/natt.theme"
	cfg.Users = []model.User{{Name: "alice", Privilege: model.PrivilegeReadOnly, Theme: "flash:themes/missing.theme"}}
	if err := (storage.FlashStartup{Flash: flash}).Save(cfg); err != nil {
		t.Fatal(err)
	}
	if err := withState(paths, flash.Directory, func(state *nruntime.Runtime, _ interpreter.Store, session *interpreter.Session) error {
		if err := session.SetRemoteUser("alice"); err != nil {
			t.Fatal(err)
		}
		if got, want := session.Colors().Color("prompt-hostname"), state.Colors().Color("prompt-hostname"); got == "" || got != want {
			t.Fatalf("personal theme did not fall back to shared theme: got %q, want %q", got, want)
		}
		if state.Running().Users[0].Theme != cfg.Users[0].Theme || state.Startup().Users[0].Theme != cfg.Users[0].Theme {
			t.Fatal("personal theme selection changed")
		}
		lines, err := state.Logs()
		if err != nil || !strings.Contains(strings.Join(lines, "\n"), `load theme for user "alice"`) {
			t.Fatalf("personal theme error missing from log: %v, %v", lines, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestStartupContinuesWhenThemesOrLogUnavailable(t *testing.T) {
	for _, test := range []struct {
		name    string
		file    string
		content string
	}{
		{"themes", "themes", "not a directory"},
		{"log", storage.LogFlashName, "incomplete log"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var reports bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&reports)
			t.Cleanup(func() { log.SetOutput(previous) })
			dir := t.TempDir()
			paths := config.Paths{Directory: filepath.Join(dir, "config")}
			flash := storage.Flash{Directory: filepath.Join(dir, "flash")}
			if err := os.MkdirAll(flash.Directory, 0o700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(flash.Directory, test.file)
			if err := os.WriteFile(path, []byte(test.content), 0o600); err != nil {
				t.Fatal(err)
			}
			called := false
			if err := withState(paths, flash.Directory, func(state *nruntime.Runtime, _ interpreter.Store, _ *interpreter.Session) error {
				called = true
				if test.name == "themes" {
					lines, err := state.Logs()
					if err != nil || !strings.Contains(strings.Join(lines, "\n"), "STARTUP_ERROR: prepare bundled themes:") {
						t.Fatalf("theme preparation error missing from log: %v, %v", lines, err)
					}
				}
				return nil
			}); err != nil || !called {
				t.Fatalf("startup failed: called=%v, err=%v", called, err)
			}
			content, err := os.ReadFile(path)
			if err != nil || string(content) != test.content {
				t.Fatalf("existing file changed: %q, %v", content, err)
			}
			if want := map[string]string{"themes": "prepare bundled themes", "log": "resize log buffer"}[test.name]; !strings.Contains(reports.String(), want) {
				t.Fatalf("missing error report %q: %s", want, reports.String())
			}
		})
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
