package interpreter_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/storage"
)

func TestFlashCommands(t *testing.T) {
	dir := t.TempDir()
	cfg := model.Default()
	cfg.Version = "v1"
	cfg.Users = []model.User{{Name: "reader", Privilege: model.PrivilegeReadOnly}}
	store := storage.File{Path: filepath.Join(dir, "startup.config")}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	flash := storage.Flash{Directory: filepath.Join(dir, "flash")}
	state := nruntime.New(cfg)
	session := interpreter.New(state, "v2")
	session.SetStore(store)
	session.SetFlashStore(flash)
	run := func(line string) interpreter.Result {
		t.Helper()
		result, err := session.Execute(line)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		return result
	}
	for _, line := range []string{"copy run old", "copy running-config flash:before.config"} {
		result := run(line)
		if result.ConfirmFlash != nil || state.Dirty() {
			t.Fatalf("new backup changed configuration: %+v", result)
		}
	}
	for _, line := range []string{"configure terminal", "task new example", "end", "copy run start"} {
		run(line)
	}
	if state.Dirty() || state.Startup().NextTaskID != 2 {
		t.Fatal("copy run start did not save running configuration")
	}
	for _, line := range []string{"configure terminal", "hostname LIVE", "end"} {
		run(line)
	}
	if !session.CanExecute("copy run untouched ") {
		t.Fatal("valid copy was not recognized")
	}
	if exists, err := flash.Exists("untouched"); err != nil || exists {
		t.Fatalf("context help wrote a backup: %v, %v", exists, err)
	}
	overwrite := run("copy run before")
	if overwrite.ConfirmFlash == nil {
		t.Fatal("overwrite did not request confirmation")
	}
	if saved, err := flash.Load("before"); err != nil || saved.Hostname != "NATT" {
		t.Fatalf("backup changed before confirmation: %+v, %v", saved, err)
	}
	if _, err := session.ConfirmFlash(overwrite.ConfirmFlash); err != nil {
		t.Fatal(err)
	}
	if saved, err := flash.Load("before"); err != nil || saved.Hostname != "LIVE" || !state.Dirty() {
		t.Fatalf("confirmed overwrite: %+v, %v", saved, err)
	}
	listing := run("dir flash:")
	if !listing.PageOutput || !strings.Contains(listing.Output, "before.config") || !strings.Contains(listing.Output, "old.config") {
		t.Fatalf("flash listing: %+v", listing)
	}
	for _, line := range []string{"show flash:", "sh fl"} {
		if got := run(line); got.Output != listing.Output || !got.PageOutput {
			t.Errorf("%s differs from dir flash: %+v", line, got)
		}
	}
	if !session.CanExecute("show flash: ") || session.CanExecute("show flash: extra ") {
		t.Fatal("show flash: context help does not match the command syntax")
	}
	if _, err := session.Execute("show flash: extra"); err == nil {
		t.Fatal("show flash: accepted extra arguments")
	}
	restore := run("copy flash:old.config start")
	if restore.ConfirmFlash == nil || len(state.Startup().Tasks) != 1 {
		t.Fatal("restore changed startup before confirmation")
	}
	if _, err := session.ConfirmFlash(restore.ConfirmFlash); err != nil {
		t.Fatal(err)
	}
	onDisk, err := store.Load()
	if err != nil || onDisk.Hostname != "NATT" || len(onDisk.Tasks) != 0 || onDisk.NextTaskID != 2 ||
		state.Startup().Hostname != "NATT" || state.Running().Hostname != "LIVE" || !state.Dirty() {
		t.Fatalf("restore snapshots: disk=%+v running=%+v startup=%+v err=%v", onDisk, state.Running(), state.Startup(), err)
	}
	reload := run("reload")
	if !reload.ConfirmReload {
		t.Fatal("reload did not require confirmation for changed startup")
	}
	if _, err := session.ConfirmReload(); err != nil || state.Dirty() || state.Running().NextTaskID != 2 {
		t.Fatalf("reload restored configuration: %v", err)
	}
	deletion := run("delete flash:before.config")
	if deletion.ConfirmFlash == nil {
		t.Fatal("delete did not request confirmation")
	}
	reader := interpreter.New(nruntime.New(state.Running()), "v2")
	reader.SetStore(store)
	reader.SetFlashStore(flash)
	if err := reader.SetRemoteUser("reader"); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"dir flash:", "show flash:", "sh fl", "more flash:old", "copy run other", "delete flash:before.config"} {
		if _, err := reader.Execute(line); err == nil {
			t.Errorf("read-only user could execute %q", line)
		}
		if reader.CanExecute("show flash: ") || reader.CanExecute("more flash:old ") ||
			len(reader.Complete("show fl")) != 0 || len(reader.Complete("more ")) != 0 {
			t.Fatal("read-only context help exposed flash")
		}
	}
	if _, err := reader.ConfirmFlash(deletion.ConfirmFlash); err == nil {
		t.Fatal("read-only user confirmed a deletion")
	}
	if _, err := session.ConfirmFlash(deletion.ConfirmFlash); err != nil {
		t.Fatal(err)
	}
	if exists, err := flash.Exists("before"); err != nil || exists {
		t.Fatalf("confirmed delete: %v, %v", exists, err)
	}
}

func TestFlashCommandsRejectExternalSources(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "v1"
	dir := t.TempDir()
	flash := storage.Flash{Directory: filepath.Join(dir, "flash")}
	session := interpreter.New(nruntime.New(cfg), "v1")
	session.SetStore(storage.File{Path: filepath.Join(dir, "startup.config")})
	session.SetFlashStore(flash)
	for _, line := range []string{
		"copy /etc/passwd flash:stolen",
		"copy /etc/passwd stolen",
		"copy run /etc/passwd",
		`copy C:\Windows\system.ini flash:stolen`,
		`copy flash:..\outside start`,
		"copy flash:../../etc/passwd start",
		"copy flash:backup flash:other",
		"delete /etc/passwd",
		"delete flash:../outside.config",
		"dir /etc",
	} {
		if _, err := session.Execute(line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
	if entries, err := flash.List(); err != nil || len(entries) != 0 {
		t.Fatalf("rejected commands changed flash: %+v, %v", entries, err)
	}
}

func TestRestoredTaskIDsStayReservedBeforeReload(t *testing.T) {
	for _, createTask := range []bool{false, true} {
		t.Run(map[bool]string{false: "save", true: "create task"}[createTask], func(t *testing.T) {
			cfg := model.Default()
			cfg.Version = "v1"
			dir := t.TempDir()
			flash := storage.Flash{Directory: filepath.Join(dir, "flash")}
			backup := cfg
			backup.NextTaskID = 50
			if err := flash.Save("future", backup, false); err != nil {
				t.Fatal(err)
			}

			state := nruntime.New(cfg)
			store := storage.File{Path: filepath.Join(dir, "startup.config")}
			session := interpreter.New(state, "v1")
			session.SetFlashStore(flash)
			session.SetStore(store)
			pending, err := session.Execute("copy flash:future start")
			if err != nil || pending.ConfirmFlash == nil {
				t.Fatalf("restore prompt: %+v, %v", pending, err)
			}
			if _, err := session.ConfirmFlash(pending.ConfirmFlash); err != nil {
				t.Fatal(err)
			}
			if state.Running().NextTaskID != 0 {
				t.Fatal("restore changed running configuration")
			}
			if createTask {
				for _, line := range []string{"configure terminal", "task new example", "end"} {
					if _, err := session.Execute(line); err != nil {
						t.Fatalf("%s: %v", line, err)
					}
				}
				if got := state.Running().Tasks[0].ID; got != 50 {
					t.Fatalf("reused a saved task ID: %d", got)
				}
			}
			if _, err := session.Execute("copy run start"); err != nil {
				t.Fatal(err)
			}
			saved, err := store.Load()
			want := 50
			if createTask {
				want++
			}
			if err != nil || saved.NextTaskID != want {
				t.Fatalf("saved next task ID: %d, want %d; %v", saved.NextTaskID, want, err)
			}
		})
	}
}

func TestMoreFlashFiles(t *testing.T) {
	dir := t.TempDir()
	flash := storage.Flash{Directory: filepath.Join(dir, "flash")}
	cfg := model.Default()
	cfg.Version = "v1"
	if err := (storage.FlashStartup{Flash: flash}).Save(cfg); err != nil {
		t.Fatal(err)
	}
	if err := flash.Save("backup", cfg, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flash.Directory, "invalid.config"), []byte("not a valid configuration\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	session := interpreter.New(nruntime.New(cfg), "v1")
	session.SetFlashStore(flash)
	for _, tt := range []struct{ command, filename string }{
		{"more flash:startup-config", "startup-config"},
		{"mo FLASH:STARTUP-CONFIG", "startup-config"},
		{"more flash:backup", "backup.config"},
		{"more flash:invalid.config", "invalid.config"},
	} {
		want, err := os.ReadFile(filepath.Join(flash.Directory, tt.filename))
		if err != nil {
			t.Fatal(err)
		}
		result, err := session.Execute(tt.command)
		if err != nil || result.Output != string(want) || !result.PageOutput {
			t.Errorf("%s: %+v, %v", tt.command, result, err)
		}
	}
	for _, line := range []string{
		"more", "more /etc/passwd", "more flash:", "more flash:../outside",
		`more flash:..\outside`, "more flash:.natt.lock", "more flash:missing", "more flash:backup extra",
	} {
		if _, err := session.Execute(line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
	if !session.CanExecute("more flash:startup-config ") || session.CanExecute("more flash: ") {
		t.Fatal("more context help does not match the command syntax")
	}
}
