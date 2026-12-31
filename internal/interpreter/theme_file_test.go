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

func TestThemeLifecycle(t *testing.T) {
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(flash.Directory, "themes", "custom.theme")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("color prompt-hostname #123456\n")
	cfg := model.Default()
	cfg.Version = "v1"
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{{ID: 1, Title: "example", Project: "home", Status: model.TaskPending, Priority: model.PriorityNormal}}
	cfg.NextTaskID = 2
	store := storage.FlashStartup{Flash: flash}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(cfg)
	session := interpreter.New(state, "v1")
	session.SetFlashStore(flash)
	session.SetStore(store)
	run := func(commands ...string) {
		t.Helper()
		for _, command := range commands {
			if _, err := session.Execute(command); err != nil {
				t.Fatalf("%s: %v", command, err)
			}
		}
	}
	if got := session.Colors().Color("prompt-hostname"); got != "" {
		t.Fatalf("default prompt color = %q", got)
	}
	run("conf t", "theme flash:themes/custom.theme")
	if !reflect.DeepEqual(state.Running().Tasks, cfg.Tasks) || !reflect.DeepEqual(state.Running().Projects, cfg.Projects) {
		t.Fatal("theme selection changed application data")
	}
	if got := session.Colors().Color("prompt-hostname"); got != "#123456" {
		t.Fatalf("selected color = %q", got)
	}
	if got := session.Colors().Color("message-error"); got != "" {
		t.Fatalf("unconfigured role = %q", got)
	}
	if result, err := session.Execute("do show run theme"); err != nil || result.Output != "theme flash:themes/custom.theme\n" {
		t.Fatalf("theme section = %q, %v", result.Output, err)
	}
	before := state.Running()
	palette := session.Colors()
	for _, invalid := range []string{"theme natt", "theme flash:themes/missing.theme", "theme flash:themes/../custom.theme"} {
		if _, err := session.Execute(invalid); err == nil {
			t.Errorf("%q unexpectedly succeeded", invalid)
		}
		if !reflect.DeepEqual(before, state.Running()) || !reflect.DeepEqual(palette, session.Colors()) {
			t.Fatalf("%q changed the active configuration or palette", invalid)
		}
	}
	run("end", "write memory")
	text := interpreter.Format(state.Running())
	if !strings.Contains(text, "theme flash:themes/custom.theme\n") || strings.Contains(text, "\ncolor ") {
		t.Fatalf("configuration contains unexpected theme data:\n%s", text)
	}
	parsed, err := interpreter.ParseConfig(strings.NewReader(text))
	if err != nil || !reflect.DeepEqual(parsed, state.Running()) {
		t.Fatalf("round trip = %+v, %v", parsed, err)
	}
	write("color prompt-hostname #abcdef\n")
	run("write memory")
	if got := session.Colors().Color("prompt-hostname"); got != "#123456" {
		t.Fatalf("save reloaded the theme: %q", got)
	}
	run("conf t", "theme flash:themes/custom.theme")
	if got := session.Colors().Color("prompt-hostname"); got != "#abcdef" {
		t.Fatalf("reselection did not reload theme: %q", got)
	}
	write("color prompt-hostname #ff0000\n")
	run("end", "reload")
	if got := session.Colors().Color("prompt-hostname"); got != "#ff0000" {
		t.Fatalf("reload did not reread theme: %q", got)
	}
	before, palette = state.Running(), session.Colors()
	write("hostname MALICIOUS\n")
	if _, err := session.Execute("reload"); err == nil {
		t.Fatal("reload accepted invalid theme")
	}
	if !reflect.DeepEqual(before, state.Running()) || !reflect.DeepEqual(palette, session.Colors()) {
		t.Fatal("failed reload changed active configuration")
	}
	run("conf t", "no theme")
	if state.Running().Theme != "" || session.Colors().Color("prompt-hostname") != "" {
		t.Fatal("no theme did not restore colorless output")
	}
	if strings.Contains(interpreter.Format(state.Running()), "\ntheme ") {
		t.Fatal("colorless configuration retained a theme line")
	}
}

func TestDeleteThemeConfirmationAndCompletion(t *testing.T) {
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	path := "flash:themes/custom.theme"
	if err := os.WriteFile(filepath.Join(flash.Directory, "themes", "custom.theme"), []byte("invalid theme"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "reader", Privilege: model.PrivilegeReadOnly}}
	state := nruntime.New(cfg)
	session := interpreter.New(state, "v1")
	session.SetFlashStore(flash)
	for _, line := range []string{"delete flash:theme", "delete flash:themes/", "delete flash:themes/cust"} {
		choices, err := session.FlashCompletion(line)
		if err != nil || len(choices) == 0 {
			t.Fatalf("%s completion = %v, %v", line, choices, err)
		}
		want := path
		if line == "delete flash:theme" {
			want = "flash:themes/"
		}
		found := false
		for _, choice := range choices {
			found = found || choice.Value == want
		}
		if !found {
			t.Errorf("%s completion missing %s: %v", line, want, choices)
		}
	}
	if !session.CanExecute("delete "+path+" ") || session.CanExecute("delete flash:themes/../custom.theme ") {
		t.Fatal("theme deletion executable preview is incorrect")
	}
	help := session.ArgumentHelp("delete flash:theme ")
	if len(help) != 1 || help[0].Value != "flash:themes/<name>.theme" {
		t.Fatalf("partial theme help = %v", help)
	}
	for _, invalid := range []string{"delete flash:themes/missing.theme", "delete flash:themes/../custom.theme"} {
		if _, err := session.Execute(invalid); err == nil {
			t.Errorf("%s succeeded", invalid)
		}
	}
	reader := interpreter.New(state, "v1")
	reader.SetFlashStore(flash)
	if err := reader.SetRemoteUser("reader"); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Execute("delete " + path); err == nil {
		t.Fatal("read-only user could delete a theme")
	}
	result, err := session.Execute("delete " + path)
	if err != nil || result.ConfirmFlash == nil {
		t.Fatalf("delete confirmation = %+v, %v", result, err)
	}
	if exists, err := flash.ThemeExists(path); err != nil || !exists {
		t.Fatalf("theme deleted before confirmation: %v, %v", exists, err)
	}
	if err := state.Update(func(cfg *model.Config) error {
		cfg.Users[0].Theme = path
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := session.ConfirmFlash(result.ConfirmFlash); err == nil || !strings.Contains(err.Error(), "running-config") {
		t.Fatalf("confirmation after selection: %v", err)
	}
	if exists, err := flash.ThemeExists(path); err != nil || !exists {
		t.Fatalf("selected theme deleted: %v, %v", exists, err)
	}
	if err := state.Update(func(cfg *model.Config) error {
		cfg.Users[0].Theme = ""
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := session.ConfirmFlash(result.ConfirmFlash); err != nil {
		t.Fatal(err)
	}
	if exists, err := flash.ThemeExists(path); err != nil || exists {
		t.Fatalf("theme not deleted after confirmation: %v, %v", exists, err)
	}
}

func TestDeleteThemeProtectsRunningAndStartupSelections(t *testing.T) {
	const path = "flash:themes/natt.theme"
	for _, tc := range []struct {
		name, config string
		personal     bool
	}{
		{"running global", "running-config", false},
		{"running personal", "running-config", true},
		{"startup global", "startup-config", false},
		{"startup personal", "startup-config", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
			if err := flash.EnsureThemes(); err != nil {
				t.Fatal(err)
			}
			cfg := model.Default()
			cfg.Users = []model.User{{Name: "alice"}}
			state := nruntime.New(cfg)
			if tc.config == "startup-config" {
				if tc.personal {
					cfg.Users[0].Theme = path
				} else {
					cfg.Theme = path
				}
				state.SetStartup(cfg)
			} else if err := state.Update(func(cfg *model.Config) error {
				if tc.personal {
					cfg.Users[0].Theme = path
				} else {
					cfg.Theme = path
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			session := interpreter.New(state, "v1")
			session.SetFlashStore(flash)
			result, err := session.Execute("delete " + path)
			if err == nil || !strings.Contains(err.Error(), tc.config) || result.ConfirmFlash != nil {
				t.Fatalf("selected theme deletion = %+v, %v", result, err)
			}
			if exists, err := flash.ThemeExists(path); err != nil || !exists {
				t.Fatalf("selected theme deleted: %v, %v", exists, err)
			}
		})
	}
}

func TestThemeCompletionAndInspection(t *testing.T) {
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	content := "color prompt-hostname #123456\n"
	if err := os.WriteFile(filepath.Join(flash.Directory, "themes", "mine.theme"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	session := interpreter.New(nruntime.New(model.Default()), "v1")
	session.SetFlashStore(flash)
	result, err := session.Execute("dir flash:")
	if err != nil || !strings.Contains(result.Output, "<DIR>") || !strings.Contains(result.Output, "themes/") {
		t.Fatalf("flash directory listing: %q, %v", result.Output, err)
	}
	result, err = session.Execute("dir flash:themes/")
	if err != nil || !strings.Contains(result.Output, "mine.theme") {
		t.Fatalf("theme directory: %q, %v", result.Output, err)
	}
	for _, line := range []string{"show flash:themes/", "show FLASH:themes/"} {
		shown, err := session.Execute(line)
		if err != nil || !shown.PageOutput || shown.Output != result.Output {
			t.Fatalf("%s: %+v, %v", line, shown, err)
		}
	}
	if !session.CanExecute("show flash:themes/ ") || session.CanExecute("show flash:themes/ extra ") ||
		session.CanExecute("show flash:../outside/ ") {
		t.Fatal("show flash directory preview does not match the command syntax")
	}
	for _, line := range []string{"show flash:themes/ extra", "show flash:missing/"} {
		if _, err := session.Execute(line); err == nil {
			t.Errorf("%s unexpectedly succeeded", line)
		}
	}
	result, err = session.Execute("more flash:themes/mine.theme")
	if err != nil || result.Output != content {
		t.Fatalf("theme contents: %q, %v", result.Output, err)
	}
	if _, err := session.Execute("conf t"); err != nil {
		t.Fatal(err)
	}
	if result, err := session.Execute("do show flash:themes/"); err != nil || !strings.Contains(result.Output, "mine.theme") {
		t.Fatalf("do show theme directory: %q, %v", result.Output, err)
	}
	choices, err := session.FlashCompletion("theme flash:themes/mi")
	if err != nil || len(choices) != 1 || choices[0].Value != "flash:themes/mine.theme" {
		t.Fatalf("theme completion = %v, %v", choices, err)
	}
	choices, err = session.FlashCompletion("theme ")
	if err != nil || len(choices) < 2 {
		t.Fatalf("theme listing completion = %v, %v", choices, err)
	}
	choices, err = session.FlashCompletion("theme flash:themes/mand")
	if err != nil || len(choices) != 1 || choices[0].Value != "flash:themes/mandalorian.theme" {
		t.Fatalf("Mandalorian theme completion = %v, %v", choices, err)
	}
	if _, err := session.Execute("theme flash:themes/mandalorian.theme"); err != nil ||
		session.Colors().Color(model.RoleProjectProgressDone) == "" ||
		session.Colors().Color(model.RoleMessageError) == "" {
		t.Fatalf("select Mandalorian theme: %v", err)
	}
	colors := session.Colors()
	idColor := colors.Color(model.RoleTaskID)
	for _, role := range []string{model.RoleTaskTitle, model.RoleTableHeader, model.RoleStatusPending, model.RolePriorityNormal} {
		if idColor == "" || idColor == colors.Color(role) {
			t.Errorf("task IDs are not distinct from %s", role)
		}
	}
	for _, theme := range []struct{ prefix, name string }{
		{"aur", "aurora"},
		{"prof", "professional"},
	} {
		path := "flash:themes/" + theme.name + ".theme"
		choices, err = session.FlashCompletion("theme flash:themes/" + theme.prefix)
		if err != nil || len(choices) != 1 || choices[0].Value != path {
			t.Fatalf("%s theme completion = %v, %v", theme.name, choices, err)
		}
		if _, err := session.Execute("theme " + path); err != nil {
			t.Fatalf("select %s theme: %v", theme.name, err)
		}
		colors = session.Colors()
		for _, roles := range [][]string{
			{model.RoleTaskID, model.RoleTaskTitle, model.RoleTableHeader, model.RoleStatusPending, model.RolePriorityNormal},
			{model.RoleStatusPending, model.RoleStatusInProgress, model.RoleStatusCompleted},
			{model.RolePriorityHigh, model.RolePriorityNormal, model.RolePriorityLow},
		} {
			seen := make(map[string]bool)
			for _, role := range roles {
				color := colors.Color(role)
				if color == "" || seen[color] {
					t.Errorf("%s role %s lacks a distinct color in %v", theme.name, role, roles)
				}
				seen[color] = true
			}
		}
	}
	if err := os.Rename(filepath.Join(flash.Directory, "themes"), filepath.Join(flash.Directory, "moved-themes")); err != nil {
		t.Fatal(err)
	}
	if _, err := session.FlashCompletion("theme "); err == nil {
		t.Fatal("completion hid a theme-directory error")
	}
}

func TestShowNestedFlashDirectories(t *testing.T) {
	dir := t.TempDir()
	flash := storage.Flash{Directory: filepath.Join(dir, "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"backups/archive", "themes/subdir", "folder with spaces"} {
		if err := os.MkdirAll(filepath.Join(flash.Directory, path), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(flash.Directory, "backups", "archive", "notes.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	session := interpreter.New(nruntime.New(model.Default()), "v1")
	session.SetFlashStore(flash)
	for _, tt := range []struct {
		command string
		want    string
	}{
		{"show flash:", "backups/"},
		{"show flash:/", "themes/"},
		{"show flash:backups/", "archive/"},
		{"show flash:backups/archive/", "notes.txt"},
		{"show flash:themes/", "subdir/"},
		{`show "flash:folder with spaces/"`, "Directory of flash:folder with spaces/"},
	} {
		result, err := session.Execute(tt.command)
		if err != nil || !result.PageOutput || !strings.Contains(result.Output, tt.want) {
			t.Errorf("%s: %q, %v", tt.command, result.Output, err)
		}
	}
	dirResult, err := session.Execute("dir flash:backups/archive/")
	if err != nil {
		t.Fatal(err)
	}
	showResult, err := session.Execute("show flash:backups/archive/")
	if err != nil || showResult.Output != dirResult.Output || !strings.Contains(showResult.Output, "5 bytes used") {
		t.Fatalf("show and dir differ: %q, %v", showResult.Output, err)
	}
	for _, line := range []string{"show flash:../", "show flash:backups/../../", "show flash:/backups/", "show flash:missing/"} {
		if _, err := session.Execute(line); err == nil {
			t.Errorf("%s unexpectedly succeeded", line)
		}
	}
	choices, err := session.FlashCompletion("show flash:backups/ar")
	if err != nil || len(choices) != 1 || choices[0].Value != "flash:backups/archive/" {
		t.Fatalf("nested directory completion = %v, %v", choices, err)
	}
	if _, err := session.Execute("conf t"); err != nil {
		t.Fatal(err)
	}
	result, err := session.Execute("do show flash:backups/archive/")
	if err != nil || result.Output != dirResult.Output {
		t.Fatalf("do show nested directory: %q, %v", result.Output, err)
	}
	choices, err = session.FlashCompletion("do show flash:backups/ar")
	if err != nil || len(choices) != 1 || choices[0].Value != "flash:backups/archive/" {
		t.Fatalf("do show directory completion = %v, %v", choices, err)
	}
}

func TestLegacyThemeConfigurationRejected(t *testing.T) {
	for _, line := range []string{"color prompt-hostname red", "no color enable", "theme natt"} {
		if _, err := interpreter.ParseConfig(strings.NewReader("version v1\n" + line + "\nend\n")); err == nil {
			t.Errorf("accepted legacy configuration %q", line)
		}
	}
}

func TestSharedColorPreviews(t *testing.T) {
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	cfg := model.Default()
	cfg.Version = "v1"
	store := storage.FlashStartup{Flash: flash}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(cfg)
	first, second := interpreter.New(state, "v1"), interpreter.New(state, "v1")
	first.SetFlashStore(flash)
	first.SetStore(store)
	run := func(line string) {
		t.Helper()
		if _, err := first.Execute(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	run("conf t")
	for _, invalid := range []string{"color missing red", "color prompt-hostname #123", "color prompt-hostname #xyz123", "color prompt-hostname nope", "no color missing"} {
		if _, err := first.Execute(invalid); err == nil {
			t.Errorf("%s unexpectedly succeeded", invalid)
		}
	}
	run("color prompt-hostname #AABBCC")
	if got := second.Colors().Color("prompt-hostname"); got != "#aabbcc" || state.Dirty() {
		t.Fatalf("shared preview = %q; dirty = %v", got, state.Dirty())
	}
	run("color message-error bright-red")
	run("no color prompt-hostname")
	if first.Colors().Color("prompt-hostname") != "" || second.Colors().Color("message-error") != "bright-red" {
		t.Fatal("per-role reset affected other previews")
	}
	run("no color")
	if len(second.Colors().Palette) != 0 {
		t.Fatal("reset did not clear all previews")
	}
	run("theme flash:themes/natt.theme")
	base := first.Colors().Color("prompt-hostname")
	run("color prompt-hostname red")
	run("end")
	run("write memory")
	if first.Colors().Color("prompt-hostname") != "red" || strings.Contains(interpreter.Format(state.Startup()), "\ncolor ") {
		t.Fatal("write memory changed or serialized the preview")
	}
	run("conf t")
	run("no color prompt-hostname")
	if first.Colors().Color("prompt-hostname") != base {
		t.Fatal("reset did not restore the theme color")
	}
	run("color prompt-hostname blue")
	if _, err := first.Execute("theme flash:themes/missing.theme"); err == nil || first.Colors().Color("prompt-hostname") != "blue" {
		t.Fatal("failed selection cleared preview")
	}
	run("theme flash:themes/natt.theme")
	if first.Colors().Color("prompt-hostname") != base {
		t.Fatal("theme reselection did not clear previews")
	}
	run("color prompt-hostname red")
	second.Close()
	if first.Colors().Color("prompt-hostname") != base {
		t.Fatal("disconnect did not clear shared previews")
	}
	run("color prompt-hostname blue")
	run("end")
	run("reload")
	if first.Colors().Color("prompt-hostname") != base {
		t.Fatal("reload did not clear previews")
	}
}

func TestWriteThemeAndCompletion(t *testing.T) {
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	cfg := model.Default()
	cfg.Version = "v1"
	state := nruntime.New(cfg)
	session := interpreter.New(state, "v1")
	session.SetFlashStore(flash)
	session.SetStore(storage.FlashStartup{Flash: flash})
	target := "flash:themes/mine.theme"
	if _, err := session.Execute("write theme " + target); err == nil {
		t.Fatal("saved an empty palette")
	}
	for _, line := range []string{"conf t", "color prompt-hostname #123456", "color message-error red", "end"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	if !session.CanExecute("write theme "+target) || session.CanExecute("write theme flash:themes/../bad.theme") {
		t.Fatal("write theme syntax preview is incorrect")
	}
	filename := filepath.Join(flash.Directory, "themes", "mine.theme")
	if _, err := os.Stat(filename); !os.IsNotExist(err) {
		t.Fatalf("completion created a theme: %v", err)
	}
	result, err := session.Execute("write theme " + target)
	if err != nil || !strings.Contains(result.Output, "write memory") {
		t.Fatalf("write theme: %q, %v", result.Output, err)
	}
	content, err := os.ReadFile(filename)
	if err != nil || string(content) != "color prompt-hostname #123456\ncolor message-error red\n" {
		t.Fatalf("saved theme = %q, %v", content, err)
	}
	if state.Running().Theme != target || state.Startup().Theme != "" {
		t.Fatal("theme was not selected in running-config only")
	}
	if _, err := session.Execute("conf t"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Execute("no color"); err != nil {
		t.Fatal(err)
	}
	if session.Colors().Color("prompt-hostname") != "#123456" {
		t.Fatal("saved theme retained only temporary colors")
	}
	if _, err := session.Execute("color prompt-hostname blue"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Execute("end"); err != nil {
		t.Fatal(err)
	}
	before := state.Colors()
	for _, line := range []string{"write theme " + target, "write theme flash:themes/../bad.theme"} {
		if _, err := session.Execute(line); err == nil || !reflect.DeepEqual(before, state.Colors()) || state.Running().Theme != target {
			t.Fatalf("%s changed state on failure: %v", line, err)
		}
	}
	after, err := os.ReadFile(filename)
	if err != nil || string(after) != string(content) {
		t.Fatal("existing theme was overwritten")
	}
	if _, err := session.Execute("write memory"); err != nil || state.Startup().Theme != target || state.Colors().Color("prompt-hostname") != "blue" {
		t.Fatalf("persisting selection lost preview: %v", err)
	}
}

type concurrentThemeFlash struct {
	storage.Flash
	state *nruntime.Runtime
}

func (f concurrentThemeFlash) SaveTheme(path string, palette map[string]string) error {
	if err := f.Flash.SaveTheme(path, palette); err != nil {
		return err
	}
	f.state.SetColorOverride("prompt-hostname", "blue")
	return nil
}

func TestWriteThemeDetectsConcurrentPreviewChange(t *testing.T) {
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}

	state := nruntime.New(model.Default())
	state.SetColorOverride("prompt-hostname", "red")
	session := interpreter.New(state, "v1")
	session.SetFlashStore(concurrentThemeFlash{Flash: flash, state: state})
	_, err := session.Execute("write theme flash:themes/race.theme")
	if err == nil || !strings.Contains(err.Error(), "saved") || !strings.Contains(err.Error(), "not selected") {
		t.Fatalf("concurrent change not reported: %v", err)
	}
	if state.Running().Theme != "" || state.Colors().Color("prompt-hostname") != "blue" {
		t.Fatal("concurrent preview was overwritten")
	}
	saved, err := flash.LoadTheme("flash:themes/race.theme")
	if err != nil || saved["prompt-hostname"] != "red" {
		t.Fatalf("saved snapshot = %v, %v", saved, err)
	}
}

func TestColorPreviewHelpAndReadOnly(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "reader", Privilege: model.PrivilegeReadOnly}}
	state := nruntime.New(cfg)
	session := interpreter.New(state, "v1")
	if _, err := session.Execute("conf t"); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		line, want string
	}{
		{"color ", "status-active"},
		{"color file-", "file-size"},
		{"color file-", "file-date"},
		{"color file-", "file-time"},
		{"color file-", "file-name"},
		{"color dir", "directory-name"},
		{"color chat-", "chat-time"},
		{"color chat-", "chat-user"},
		{"color chat-", "chat-separator"},
		{"color prompt-hostname ", "bright-red"},
		{"no color ", "prompt-hostname"},
	} {
		if !containsCompletion(session.Complete(tt.line), tt.want) {
			t.Errorf("%s missing %s: %v", tt.line, tt.want, session.Complete(tt.line))
		}
	}
	if help := session.ArgumentHelp("color prompt-hostname "); len(help) != 1 || help[0].Value != "<#RRGGBB>" {
		t.Fatalf("missing hex help: %v", help)
	}
	reader := interpreter.New(state, "v1")
	if err := reader.SetRemoteUser("reader"); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"conf t", "color prompt-hostname red", "write theme flash:themes/denied.theme"} {
		if _, err := reader.Execute(line); err == nil || reader.CanExecute(line) {
			t.Errorf("read-only user could execute %q", line)
		}
	}
}

func containsCompletion(choices []string, want string) bool {
	for _, choice := range choices {
		if choice == want {
			return true
		}
	}
	return false
}

func TestThemeLoadingDuringFlashReplacement(t *testing.T) {
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	startup := model.Default()
	startup.Version = "v1"
	store := storage.FlashStartup{Flash: flash}
	if err := store.Save(startup); err != nil {
		t.Fatal(err)
	}
	backup := startup.Clone()
	backup.Hostname = "BACKUP"
	backup.Theme = "flash:themes/dracula.theme"
	if err := flash.Save("backup", backup, false); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(startup)
	session := interpreter.New(state, "v1")
	session.SetStore(store)
	session.SetFlashStore(flash)
	result, err := session.Execute("copy flash:backup running-config")
	if err != nil || result.ConfirmFlash == nil {
		t.Fatalf("request: %+v, %v", result, err)
	}
	themePath := filepath.Join(flash.Directory, "themes", "dracula.theme")
	movedPath := filepath.Join(flash.Directory, "themes", "dracula.moved")
	if err := os.Rename(themePath, movedPath); err != nil {
		t.Fatal(err)
	}
	if _, err := session.ConfirmFlash(result.ConfirmFlash); err == nil || !reflect.DeepEqual(state.Running(), startup) || len(state.Colors().Palette) != 0 {
		t.Fatalf("confirmation accepted a missing theme or changed state: %v", err)
	}
	if err := os.Rename(movedPath, themePath); err != nil {
		t.Fatal(err)
	}
	if _, err := session.ConfirmFlash(result.ConfirmFlash); err != nil {
		t.Fatal(err)
	}
	want, err := flash.LoadTheme(backup.Theme)
	if err != nil || state.Running().Hostname != "BACKUP" || !reflect.DeepEqual(state.Colors().Palette, want) {
		t.Fatalf("replacement did not load theme: %v", err)
	}
	missing := startup.Clone()
	missing.Hostname = "MISSING"
	missing.Theme = "flash:themes/missing.theme"
	if err := flash.Save("missing", missing, false); err != nil {
		t.Fatal(err)
	}
	before, palette := state.Running(), state.Colors()
	for _, command := range []string{"copy flash:missing running-config", "copy flash:missing startup-config"} {
		if _, err := session.Execute(command); err == nil {
			t.Errorf("%s unexpectedly succeeded", command)
		}
	}
	if !reflect.DeepEqual(before, state.Running()) || !reflect.DeepEqual(palette, state.Colors()) {
		t.Fatal("failed replacement changed running state")
	}
}
