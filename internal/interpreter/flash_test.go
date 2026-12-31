package interpreter_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/storage"
)

type flashListing struct {
	storage.Flash
	entries []interpreter.FlashEntry
}

func (f flashListing) List() ([]interpreter.FlashEntry, error) { return f.entries, nil }

func TestFlashListingFormat(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "v1")
	for _, tt := range []struct {
		name    string
		entries []interpreter.FlashEntry
		want    string
	}{
		{
			name: "empty",
			want: "Directory of flash:/\n\n0 bytes used by listed files\n",
		},
		{
			name: "files",
			entries: []interpreter.FlashEntry{
				{Name: "backup.config", Size: 1072, Modified: time.Date(2023, time.March, 14, 12, 16, 10, 0, time.UTC)},
				{Name: "startup-config", Size: 2048, Modified: time.Date(2023, time.March, 14, 12, 16, 1, 0, time.FixedZone("test", 5*3600+30*60))},
			},
			want: "Directory of flash:/\n\n" +
				"    1       1072  Mar 14 2023 12:16:10 +00:00  backup.config\n" +
				"    2       2048  Mar 14 2023 12:16:01 +05:30  startup-config\n\n" +
				"3120 bytes used by listed files\n",
		},
		{
			name: "directories and files",
			entries: []interpreter.FlashEntry{
				{Name: "backup.config", Size: 1072, Modified: time.Date(2023, time.March, 14, 12, 16, 10, 0, time.UTC)},
				{Name: "themes", Size: 4096, IsDir: true, Modified: time.Date(2023, time.March, 14, 12, 16, 1, 0, time.UTC)},
				{Name: "unsafe\x1bname", IsDir: true, Modified: time.Date(2023, time.March, 14, 12, 16, 1, 0, time.UTC)},
			},
			want: "Directory of flash:/\n\n" +
				"    1       1072  Mar 14 2023 12:16:10 +00:00  backup.config\n" +
				"    2      <DIR>  Mar 14 2023 12:16:01 +00:00  themes/\n" +
				"    3      <DIR>  Mar 14 2023 12:16:01 +00:00  \"unsafe\\x1bname/\"\n\n" +
				"1072 bytes used by listed files\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			session.SetFlashStore(flashListing{entries: tt.entries})
			for _, command := range []string{"dir flash:", "show flash:"} {
				result, err := session.Execute(command)
				if err != nil || result.Output != tt.want || !result.PageOutput {
					t.Errorf("%s: output %q, paged %v, error %v", command, result.Output, result.PageOutput, err)
				}
				last := 0
				for _, span := range result.Spans {
					if span.Start < last || span.End <= span.Start || span.End > len(result.Output) {
						t.Fatalf("%s: invalid span %+v", command, span)
					}
					last = span.End
				}
				if len(result.Spans) == 0 || result.Spans[0].Role != "file-listing-title" ||
					result.Output[result.Spans[0].Start:result.Spans[0].End] != "Directory of flash:/" {
					t.Fatalf("%s: missing directory heading span: %+v", command, result.Spans)
				}
			}
		})
	}
}

func TestFlashListingSemanticSpans(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "v1")
	session.SetFlashStore(flashListing{entries: []interpreter.FlashEntry{
		{Name: "backup.config", Size: 1072, Modified: time.Date(2023, time.March, 14, 12, 16, 10, 0, time.UTC)},
		{Name: "themes", IsDir: true},
		{Name: "unsafe\x1bname", IsDir: true},
	}})
	for _, command := range []string{"dir flash:", "show flash:"} {
		result, err := session.Execute(command)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]string{
			"backup.config":     "file-name",
			"themes/":           "directory-name",
			`"unsafe\x1bname/"`: "directory-name",
			"1072":              "file-size",
			"Mar 14 2023":       "file-date",
			"12:16:10 +00:00":   "file-time",
			"<DIR>":             "directory-size",
		}
		for _, span := range result.Spans {
			text := strings.TrimSpace(result.Output[span.Start:span.End])
			if role, ok := want[text]; ok && span.Role == role {
				delete(want, text)
			}
		}
		if len(want) != 0 {
			t.Errorf("%s missing styled fields: %v", command, want)
		}
	}
}

func TestFlashCompletionIncludesThemeDirectory(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "v1")
	session.SetFlashStore(flashListing{entries: []interpreter.FlashEntry{
		{Name: "backup.config"}, {Name: "folder.config", IsDir: true}, {Name: "themes", IsDir: true},
	}})
	choices, err := session.FlashCompletion("delete flash:")
	want := []interpreter.Completion{
		{Value: "flash:backup.config", Description: "Configuration backup"},
		{Value: "flash:themes/", Description: "Theme directory"},
	}
	if err != nil || !reflect.DeepEqual(choices, want) {
		t.Fatalf("completion = %v, %v", choices, err)
	}
}

func TestCopyFlashToRunning(t *testing.T) {
	startup := model.Default()
	startup.Version = "v1"
	startup.Hostname = "SAVED"
	startup.NextTaskID = 10
	startup.Users = []model.User{{Name: "reader", Privilege: model.PrivilegeReadOnly}}
	backup := model.Default()
	backup.Version = "v0"
	backup.Hostname = "LOADED"
	backup.NextTaskID = 2
	backup.Tasks = []model.Task{{ID: 1, Title: "old", Status: model.TaskPending, Priority: model.PriorityNormal}}
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	store := storage.FlashStartup{Flash: flash}
	if err := store.Save(startup); err != nil {
		t.Fatal(err)
	}
	startupPath := filepath.Join(flash.Directory, "startup-config")
	startupBytes, err := os.ReadFile(startupPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := flash.Save("basic-test", backup, false); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(startup)
	session := interpreter.New(state, "v2")
	session.SetFlashStore(flash)
	session.SetStore(store)
	for _, line := range []string{"configure terminal", "hostname DIRTY", "end"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	before, saved := state.Running(), state.Startup()
	if !session.CanExecute("copy flash:basic-test.config running-config ") || !reflect.DeepEqual(before, state.Running()) {
		t.Fatal("context help changed running configuration")
	}
	var pending *interpreter.FlashConfirmation
	for _, line := range []string{"copy flash:basic-test.config running-config", "copy flash:basic-test RUNNING-CONFIG"} {
		result, err := session.Execute(line)
		if err != nil || result.ConfirmFlash == nil ||
			result.ConfirmFlash.Prompt != "Replace running-config with flash:basic-test.config? [y/N] " ||
			!reflect.DeepEqual(before, state.Running()) || !reflect.DeepEqual(saved, state.Startup()) {
			t.Fatalf("%s: %+v, %v", line, result, err)
		}
		pending = result.ConfirmFlash
	}
	reader := interpreter.New(nruntime.New(startup), "v1")
	reader.SetFlashStore(flash)
	if err := reader.SetRemoteUser("reader"); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Execute("copy flash:basic-test running-config"); err == nil {
		t.Fatal("read-only user could load running configuration")
	}
	if _, err := reader.ConfirmFlash(pending); err == nil {
		t.Fatal("read-only user could confirm loading running configuration")
	}
	if _, err := session.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.ConfirmFlash(pending); err == nil {
		t.Fatal("load was confirmed outside privileged mode")
	}
	if _, err := session.Execute("end"); err != nil {
		t.Fatal(err)
	}
	result, err := session.ConfirmFlash(pending)
	if err != nil || !strings.Contains(result.Output, "write memory") ||
		!reflect.DeepEqual(state.Running(), backup) || !reflect.DeepEqual(state.Startup(), saved) || !state.Dirty() {
		t.Fatalf("load running configuration: %+v, %v", result, err)
	}
	if disk, err := store.Load(); err != nil || !reflect.DeepEqual(disk, saved) {
		t.Fatalf("startup changed during load: %+v, %v", disk, err)
	}
	if disk, err := os.ReadFile(startupPath); err != nil || !reflect.DeepEqual(disk, startupBytes) {
		t.Fatalf("startup file changed during load: %v", err)
	}
	if _, err := session.Execute("write memory"); err != nil {
		t.Fatal(err)
	}
	if disk, err := store.Load(); err != nil || disk.Hostname != "LOADED" || disk.NextTaskID != 10 || state.Dirty() {
		t.Fatalf("saved running configuration: %+v, %v", disk, err)
	}
	if _, err := session.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}
	created, err := session.Execute("task new next")
	if err != nil || created.Output != "Created task 10.\n" {
		t.Fatalf("saved task ID was reused: %+v, %v", created, err)
	}
}

func TestCopyFlashToRunningFailsSafely(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "v1"
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	store := storage.FlashStartup{Flash: flash}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if err := flash.Save("valid", cfg, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flash.Directory, "invalid.config"), []byte("invalid configuration\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(cfg)
	session := interpreter.New(state, "v1")
	session.SetFlashStore(flash)
	session.SetStore(store)
	before := state.Running()
	for _, line := range []string{
		"copy flash:missing running-config",
		"copy flash:invalid running-config",
		"copy /etc/passwd running-config",
		"copy flash:../outside running-config",
	} {
		if _, err := session.Execute(line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
	pending, err := session.Execute("copy flash:valid running-config")
	if err != nil || pending.ConfirmFlash == nil {
		t.Fatalf("valid load confirmation: %+v, %v", pending, err)
	}
	if err := os.WriteFile(filepath.Join(flash.Directory, "valid.config"), []byte("invalid configuration\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := session.ConfirmFlash(pending.ConfirmFlash); err == nil {
		t.Fatal("accepted a configuration corrupted after confirmation was requested")
	}
	if err := flash.Save("valid", cfg, true); err != nil {
		t.Fatal(err)
	}
	pending, err = session.Execute("copy flash:valid running-config")
	if err != nil || pending.ConfirmFlash == nil {
		t.Fatalf("valid load confirmation: %+v, %v", pending, err)
	}
	if err := os.Remove(filepath.Join(flash.Directory, "valid.config")); err != nil {
		t.Fatal(err)
	}
	if _, err := session.ConfirmFlash(pending.ConfirmFlash); err == nil {
		t.Fatal("accepted a configuration removed after confirmation was requested")
	}
	if !reflect.DeepEqual(before, state.Running()) || !reflect.DeepEqual(before, state.Startup()) || state.Dirty() {
		t.Fatal("failed load changed configuration")
	}
	result, err := session.Execute("copy flash:startup-config running-config")
	if err != nil || result.ConfirmFlash == nil {
		t.Fatalf("load startup from flash: %+v, %v", result, err)
	}
	if _, err := session.ConfirmFlash(result.ConfirmFlash); err != nil || state.Dirty() {
		t.Fatalf("load identical startup: %v", err)
	}
}

func TestFlashToFlashCopy(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "v1"
	cfg.Users = []model.User{{Name: "reader", Privilege: model.PrivilegeReadOnly}}
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := (storage.FlashStartup{Flash: flash}).Save(cfg); err != nil {
		t.Fatal(err)
	}
	source := []byte("! comment\r\ninvalid configuration\n")
	if err := os.WriteFile(filepath.Join(flash.Directory, "basic-test.config"), source, 0o600); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(cfg)
	session := interpreter.New(state, "v1")
	session.SetFlashStore(flash)
	session.SetStore(storage.FlashStartup{Flash: flash})
	before := state.Running()
	if !session.CanExecute("copy flash:basic-test.config preview ") {
		t.Fatal("valid flash copy was not recognized")
	}
	if exists, err := flash.Exists("preview"); err != nil || exists {
		t.Fatalf("context help copied a file: %v, %v", exists, err)
	}
	created, err := session.Execute("copy flash:basic-test.config test-config")
	if err != nil || created.ConfirmFlash != nil || !strings.Contains(created.Output, "flash:test-config.config") {
		t.Fatalf("copy to bare name: %+v, %v", created, err)
	}
	target := filepath.Join(flash.Directory, "test-config.config")
	if data, err := os.ReadFile(target); err != nil || !reflect.DeepEqual(data, source) {
		t.Fatalf("copied contents: %q, %v", data, err)
	}
	for _, destination := range []string{"run", "flash:running-config"} {
		result, err := session.Execute("copy flash:basic-test " + destination)
		if err != nil || result.ConfirmFlash != nil {
			t.Fatalf("copy to %s: %+v, %v", destination, result, err)
		}
	}
	for _, name := range []string{"run", "running-config"} {
		if data, err := flash.Read(name); err != nil || !reflect.DeepEqual([]byte(data), source) {
			t.Fatalf("copy to flash:%s: %q, %v", name, data, err)
		}
	}
	if err := os.WriteFile(target, []byte("previous destination\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var overwrite *interpreter.FlashConfirmation
	for _, line := range []string{
		"copy flash:basic-test.config flash:test-config",
		"copy flash:basic-test.config flash:test-config.config",
	} {
		result, err := session.Execute(line)
		if err != nil || result.ConfirmFlash == nil ||
			result.ConfirmFlash.Prompt != "Overwrite flash:test-config.config? [y/N] " {
			t.Fatalf("%s: %+v, %v", line, result, err)
		}
		overwrite = result.ConfirmFlash
		if data, err := os.ReadFile(target); err != nil || string(data) != "previous destination\n" {
			t.Fatalf("destination changed before confirmation: %q, %v", data, err)
		}
		if strings.HasSuffix(line, ".config") {
			if _, err := session.ConfirmFlash(result.ConfirmFlash); err != nil {
				t.Fatal(err)
			}
		}
	}
	if data, err := os.ReadFile(target); err != nil || !reflect.DeepEqual(data, source) {
		t.Fatalf("confirmed copy: %q, %v", data, err)
	}
	if _, err := session.Execute("copy flash:startup-config flash:startup-backup"); err != nil {
		t.Fatalf("copy startup configuration: %v", err)
	}
	startup, err := flash.Read("startup-config")
	if backup, readErr := flash.Read("startup-backup"); err != nil || readErr != nil || backup != startup {
		t.Fatalf("startup copy differs: %v, %v", err, readErr)
	}
	for _, line := range []string{
		"copy flash:missing flash:test-config",
		"copy flash:basic-test.config flash:basic-test",
		"copy flash:basic-test /etc/passwd",
		"copy flash:basic-test flash:../outside",
		"copy flash:../outside flash:stolen",
		"copy flash:basic-test flash:startup-config",
	} {
		if _, err := session.Execute(line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
	reader := interpreter.New(nruntime.New(cfg), "v1")
	reader.SetFlashStore(flash)
	if err := reader.SetRemoteUser("reader"); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Execute("copy flash:basic-test.config other"); err == nil {
		t.Fatal("read-only user copied a flash file")
	}
	if _, err := reader.ConfirmFlash(overwrite); err == nil {
		t.Fatal("read-only user confirmed a flash copy")
	}
	if !reflect.DeepEqual(before, state.Running()) || !reflect.DeepEqual(before, state.Startup()) || state.Dirty() {
		t.Fatal("flash-to-flash copy changed the configuration")
	}
}

func TestCopyRunningToStartupAbbreviations(t *testing.T) {
	for _, destination := range []string{"s", "sta", "star", "start", "startup-conf", "STARTUP-CONFIG"} {
		t.Run(destination, func(t *testing.T) {
			cfg := model.Default()
			cfg.Version = "v1"
			flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
			store := storage.FlashStartup{Flash: flash}
			if err := store.Save(cfg); err != nil {
				t.Fatal(err)
			}
			if err := flash.Save("star", cfg, false); err != nil {
				t.Fatal(err)
			}
			backupBefore, err := flash.Read("star")
			if err != nil {
				t.Fatal(err)
			}
			state := nruntime.New(cfg)
			session := interpreter.New(state, "v1")
			session.SetFlashStore(flash)
			session.SetStore(store)
			for _, line := range []string{"configure terminal", "hostname LIVE", "end"} {
				if _, err := session.Execute(line); err != nil {
					t.Fatal(err)
				}
			}
			line := "copy run " + destination
			if !session.CanExecute(line+" ") || !state.Dirty() {
				t.Fatalf("context help changed configuration for %q", line)
			}
			result, err := session.Execute(line)
			if err != nil || result.Output != "Configuration saved.\n" || result.ConfirmFlash != nil || state.Dirty() {
				t.Fatalf("%s: %+v, %v", line, result, err)
			}
			if saved, err := store.Load(); err != nil || saved.Hostname != "LIVE" || state.Startup().Hostname != "LIVE" {
				t.Fatalf("startup not saved: %+v, %v", saved, err)
			}
			if backup, err := flash.Read("star"); err != nil || backup != backupBefore {
				t.Fatalf("existing star.config changed: %v", err)
			}
		})
	}
}

func TestCopyStartupAbbreviationAndExplicitFlashName(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "v1"
	backup := cfg
	backup.Hostname = "BACKUP"
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	store := storage.FlashStartup{Flash: flash}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if err := flash.Save("backup", backup, false); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(cfg)
	session := interpreter.New(state, "v1")
	session.SetFlashStore(flash)
	session.SetStore(store)
	result, err := session.Execute("copy flash:backup star")
	if err != nil || result.ConfirmFlash == nil || state.Startup().Hostname != cfg.Hostname {
		t.Fatalf("restore confirmation: %+v, %v", result, err)
	}
	if _, err := session.ConfirmFlash(result.ConfirmFlash); err != nil {
		t.Fatal(err)
	}
	if saved, err := store.Load(); err != nil || saved.Hostname != "BACKUP" || state.Running().Hostname != cfg.Hostname {
		t.Fatalf("restore changed wrong configuration: %+v, %v", saved, err)
	}
	if result, err := session.Execute("copy run flash:star"); err != nil || result.ConfirmFlash != nil {
		t.Fatalf("explicit flash backup: %+v, %v", result, err)
	}
	if saved, err := flash.Load("star"); err != nil || saved.Hostname != cfg.Hostname || state.Startup().Hostname != "BACKUP" {
		t.Fatalf("explicit flash backup changed startup: %+v, %v", saved, err)
	}
	if result, err := session.Execute("copy flash:backup flash:star"); err != nil || result.ConfirmFlash == nil {
		t.Fatalf("explicit flash overwrite confirmation: %+v, %v", result, err)
	}
	if result, err := session.Execute("copy run starter"); err != nil || result.ConfirmFlash != nil {
		t.Fatalf("non-prefix backup: %+v, %v", result, err)
	}
	if exists, err := flash.Exists("starter"); err != nil || !exists {
		t.Fatalf("non-prefix backup missing: %v, %v", exists, err)
	}
}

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
	for _, line := range []string{"dir flash:", "show flash:", "show flash:themes/", "sh fl", "more flash:old", "copy run other", "delete flash:before.config"} {
		if _, err := reader.Execute(line); err == nil {
			t.Errorf("read-only user could execute %q", line)
		}
		if reader.CanExecute("show flash: ") || reader.CanExecute("show flash:themes/ ") || reader.CanExecute("more flash:old ") ||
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
