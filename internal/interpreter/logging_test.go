package interpreter_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/storage"
)

func TestLoggingEventsAndShow(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "reader", Privilege: model.PrivilegeReadOnly}}
	state := nruntime.New(cfg)
	buffer := &storage.LogBuffer{Flash: storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}}
	state.SetLogger(buffer)
	s := interpreter.New(state, "v1")
	run := func(line string) interpreter.Result {
		t.Helper()
		result, err := s.Execute(line)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		return result
	}
	run("configure terminal")
	if !s.CanExecute("project preview") || len(state.Running().Projects) != 0 {
		t.Fatal("completion preview changed configuration")
	}
	if lines, err := buffer.Read(); err != nil || len(lines) != 0 {
		t.Fatalf("completion preview wrote events: %v, %v", lines, err)
	}
	for _, line := range []string{"project home", "description private", "exit", "tag indoor", "exit", "task new secret-title", "project home", "tag indoor", "notes secret-notes"} {
		run(line)
	}
	if err := s.SetTaskNotes([]string{"secret-editor-notes"}); err != nil {
		t.Fatal(err)
	}
	run("no tag indoor")
	before, err := buffer.Read()
	if err != nil {
		t.Fatal(err)
	}
	run("status pending")
	if after, err := buffer.Read(); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("no-op produced a log event")
	}
	run("end")
	output := run("show logging").Output
	for _, want := range []string{`Project "home" created`, `Project "home" updated`, `Tag "indoor" created`, "Task 1 created", `Tag "indoor" added to task 1`, `Tag "indoor" removed from task 1`, "[user: \"console\"]"} {
		if !strings.Contains(output, want) {
			t.Errorf("missing %q in log:\n%s", want, output)
		}
	}
	for _, secret := range []string{"secret-title", "secret-notes", "secret-editor-notes", "private"} {
		if strings.Contains(output, secret) {
			t.Errorf("log exposed %q", secret)
		}
	}
	last := run("show logging last 2 reverse").Output
	lastLines := strings.Split(strings.TrimSpace(last), "\n")
	if len(lastLines) < 2 || !strings.Contains(lastLines[len(lastLines)-2], `removed from task 1`) ||
		!strings.Contains(lastLines[len(lastLines)-1], "Task 1 updated") {
		t.Fatalf("last/reverse ordering:\n%s", last)
	}
	for _, line := range []string{"show logging last 0", "show logging last nope", "show logging reverse reverse"} {
		if _, err := s.Execute(line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
	reader := interpreter.New(state, "v1")
	if err := reader.SetRemoteUser("reader"); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Execute("show logging"); err == nil {
		t.Fatal("read-only user could view logging")
	}
	if !s.CanExecute("show log last 2 reverse") || len(s.ArgumentHelp("show log last ")) == 0 {
		t.Fatal("logging command preview or count help unavailable")
	}
	if choices := s.Complete("show log reverse "); len(choices) != 1 || choices[0] != "last" {
		t.Fatalf("reverse completion: %v", choices)
	}
	if choices := reader.Complete("show log"); len(choices) != 0 {
		t.Fatalf("read-only user saw logging completion: %v", choices)
	}
	run("configure terminal")
	pending := run("no project home")
	if pending.ConfirmDeleteProject == nil {
		t.Fatal("project deletion not confirmed")
	}
	if _, err := s.ConfirmDeleteProject(pending.ConfirmDeleteProject); err != nil {
		t.Fatal(err)
	}
	run("end")
	output = run("show logging").Output
	if !strings.Contains(output, `Project "home" deleted`) || !strings.Contains(output, "Task 1 deleted") {
		t.Fatalf("cascade events missing:\n%s", output)
	}
	reopened := &storage.LogBuffer{Flash: buffer.Flash}
	lines, err := reopened.Read()
	if err != nil || len(lines) <= len(before) {
		t.Fatalf("events did not persist: %d, %v", len(lines), err)
	}
}

func TestLoggingFailureReportsAppliedChange(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "flash")
	flash := storage.Flash{Directory: dir}
	if err := flash.Ensure(); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, storage.LogFlashName), 0o700); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(model.Default())
	state.SetLogger(&storage.LogBuffer{Flash: flash})
	s := interpreter.New(state, "v1")
	if _, err := s.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Execute("project home"); err == nil || !strings.Contains(err.Error(), "configuration changed but logging failed") {
		t.Fatalf("logging failure not surfaced: %v", err)
	}
	if len(state.Running().Projects) != 1 {
		t.Fatal("test expected the configuration change to have been applied")
	}
}

func TestDisabledLoggingStillShrinksBuffer(t *testing.T) {
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	buffer := &storage.LogBuffer{Flash: flash}
	settings := model.Logging{Level: "informational", Size: 8192}
	for i := 0; i < 40; i++ {
		if err := buffer.Record(settings, 5, "NATT", "TEST", strings.Repeat("x", 150)); err != nil {
			t.Fatal(err)
		}
	}
	cfg := model.Default()
	cfg.Logging = settings
	state := nruntime.New(cfg)
	state.SetLogger(buffer)
	s := interpreter.New(state, "v1")
	for _, command := range []string{"configure terminal", "no logging on", "logging buffered size 4096"} {
		if _, err := s.Execute(command); err != nil {
			t.Fatalf("%s: %v", command, err)
		}
	}
	info, err := os.Stat(filepath.Join(flash.Directory, storage.LogFlashName))
	if err != nil || info.Size() > 4096 {
		t.Fatalf("disabled buffer not shrunk: %v, %v", info, err)
	}
}

func TestLoggingConfigurationRoundTrip(t *testing.T) {
	state := nruntime.New(model.Default())
	s := interpreter.New(state, "v1")
	for _, command := range []string{"configure terminal", "logging buffered warnings", "logging buffered size 4096", "no logging on", "end"} {
		if _, err := s.Execute(command); err != nil {
			t.Fatalf("%s: %v", command, err)
		}
	}
	cfg := state.Running()
	cfg.Version = "v1"
	text := interpreter.Format(cfg)
	got, err := interpreter.ParseConfig(strings.NewReader(text))
	if err != nil || !reflect.DeepEqual(got, cfg) {
		t.Fatalf("configuration round trip: %+v, %v\n%s", got, err, text)
	}
	legacy, err := interpreter.ParseConfig(strings.NewReader("version v1\nhostname NATT\nend\n"))
	if err != nil || legacy.Logging.Level != "informational" || legacy.Logging.Size != 1048576 || legacy.Logging.Disabled {
		t.Fatalf("legacy defaults: %+v, %v", legacy.Logging, err)
	}
	if _, err := s.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"logging buffered size 4095", "logging buffered size 16777217", "logging buffered invalid", "no logging off"} {
		if _, err := s.Execute(command); err == nil {
			t.Errorf("accepted %q", command)
		}
	}
}
