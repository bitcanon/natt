package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/storage"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func testThemeFlash(t *testing.T) storage.Flash {
	t.Helper()
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	return flash
}

func TestColorRendering(t *testing.T) {
	text := "pending completed in a title"
	spans := []interpreter.OutputSpan{{Start: 0, End: len("pending"), Role: "status-pending"}}
	colors := model.Colors{Palette: map[string]string{"status-pending": "magenta"}}
	if got := renderSpans(text, spans, colors, colorprofile.TrueColor); got != "\x1b[35mpending\x1b[0m completed in a title" || ansi.Strip(got) != text {
		t.Fatalf("semantic color output: %q", got)
	}
	if got := renderSpans(text, spans, model.Colors{}, colorprofile.TrueColor); got != text {
		t.Fatalf("colorless output: %q", got)
	}
	if got := renderSpans(text, spans, colors, colorprofile.NoTTY); got != text {
		t.Fatalf("unsupported terminal: %q", got)
	}
	marker := []interpreter.OutputSpan{{Start: 0, End: 1, Role: "infobar-collaborator-name"}}
	markerColors := model.Colors{Palette: map[string]string{"prompt-unsaved-marker": "yellow"}}
	if got := renderSpans("@", marker, markerColors, colorprofile.TrueColor); got != "@" {
		t.Fatalf("unthemed role must stay uncolored: %q", got)
	}
	markerColors.Palette["infobar-collaborator-name"] = "red"
	if got := renderSpans("@", marker, markerColors, colorprofile.TrueColor); got != "\x1b[31m@\x1b[0m" {
		t.Fatalf("shared marker custom color: %q", got)
	}
	colors.Palette["status-pending"] = "bright-magenta"
	if got := renderSpans(text, spans, colors, colorprofile.ANSI); got != "\x1b[95mpending\x1b[0m completed in a title" {
		t.Fatalf("bright color output: %q", got)
	}
	colors.Palette["status-pending"] = "#ff8700"
	if got := renderSpans(text, spans, colors, colorprofile.TrueColor); got != "\x1b[38;2;255;135;0mpending\x1b[0m completed in a title" {
		t.Fatalf("true color output: %q", got)
	}
	if got := renderSpans(text, spans, colors, colorprofile.ANSI256); got != "\x1b[38;5;208mpending\x1b[0m completed in a title" {
		t.Fatalf("256-color approximation: %q", got)
	}
	if got := renderSpans(text, spans, colors, colorprofile.ANSI); !strings.HasPrefix(got, "\x1b[") || strings.Contains(got, "38;") || ansi.Strip(got) != text {
		t.Fatalf("16-color approximation: %q", got)
	}
	if remoteColorProfile("dumb") >= colorprofile.ANSI || remoteColorProfile("xterm-256color") < colorprofile.ANSI256 {
		t.Fatal("SSH terminal color capability detected incorrectly")
	}
}

func TestMandalorianRunningConfigColors(t *testing.T) {
	flash := testThemeFlash(t)
	palette, err := flash.LoadTheme("flash:themes/mandalorian.theme")
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.Default()
	cfg.Version = "26.12.1"
	cfg.Projects = []model.Project{{Name: "testing", Status: model.ProjectActive}}
	cfg.Tags = []model.Tag{{Name: "automation"}}
	cfg.Users = []model.User{{Name: "mikael", Privilege: model.PrivilegeAdmin}}
	cfg.AccessLists = []model.AccessList{{Name: "NETOPS", Entries: []model.AccessEntry{
		{Seq: 10, Permit: true, Project: "networking"},
	}}}
	cfg.Tasks = []model.Task{
		{ID: 8, Title: "Review firewall rules", Status: model.TaskPending,
			Priority: model.PriorityHigh, Project: "testing", Owner: "mikael", Notes: []string{"Review NAT"}},
		{ID: 39, Title: "Install outlets", Status: model.TaskPending, Priority: model.PriorityNormal,
			Project: "testing", Tags: []string{"household", "networking"}, Due: "2099-01-05"},
		{ID: 40, Title: "Document network", Status: model.TaskCompleted, Priority: model.PriorityLow, Project: "testing"},
		{ID: 41, Title: "Check DNS", Status: model.TaskInProgress, Priority: model.PriorityNormal,
			Project: "testing", Due: "2000-01-01"},
	}
	cfg.NextTaskID = 45
	state := nruntime.New(cfg)
	state.SetTheme("flash:themes/mandalorian.theme", palette)
	session := interpreter.New(state, "v1")
	result, err := session.Execute("show running-config")
	if err != nil {
		t.Fatal(err)
	}
	colored := renderSpans(result.Output, result.Spans, session.Colors(), colorprofile.TrueColor)
	for _, want := range []string{
		"\x1b[38;2;255;230;109m8\x1b[0m",
		"\x1b[38;2;255;230;109m45\x1b[0m",
		"\x1b[38;2;255;230;109m10\x1b[0m",
		"\x1b[38;2;255;230;109m26.12.1\x1b[0m",
		"\x1b[38;2;255;230;109m1048576\x1b[0m",
		"\x1b[38;2;255;230;109m1\x1b[0m",
		"\x1b[38;2;255;118;132mhigh\x1b[0m",
		"\x1b[38;2;255;155;114mmikael\x1b[0m",
		"\x1b[38;2;169;216;242mpending\x1b[0m",
		"\x1b[38;2;121;217;190mcompleted\x1b[0m",
		"\x1b[38;2;83;199;255min-progress\x1b[0m",
		"\x1b[38;2;135;201;255mnormal\x1b[0m",
		"\x1b[38;2;160;185;255mlow\x1b[0m",
		"\x1b[38;2;220;232;240mtesting\x1b[0m",
		"\x1b[38;2;220;232;240mautomation\x1b[0m",
		"\x1b[38;2;220;232;240mhousehold\x1b[0m \x1b[38;2;220;232;240mnetworking\x1b[0m",
		"\x1b[38;2;121;217;190m2099-01-05\x1b[0m",
	} {
		if !strings.Contains(colored, want) {
			t.Errorf("missing distinctive color %q in %q", want, colored)
		}
	}
	if strings.Count(colored, "\x1b[38;2;255;155;114mmikael\x1b[0m") != 2 {
		t.Fatalf("username and task owner are not both highlighted: %q", colored)
	}
	if ansi.Strip(colored) != result.Output {
		t.Fatal("color rendering changed configuration text")
	}
	project, err := session.Execute("show project testing")
	if err != nil {
		t.Fatal(err)
	}
	colored = renderSpans(project.Output, project.Spans, session.Colors(), colorprofile.TrueColor)
	for _, want := range []string{
		"\x1b[38;2;169;216;242mpending\x1b[0m",
		"\x1b[38;2;121;217;190mcompleted\x1b[0m",
		"\x1b[38;2;83;199;255min-progress\x1b[0m",
		"\x1b[38;2;135;201;255mnormal\x1b[0m",
		"\x1b[38;2;160;185;255mlow\x1b[0m",
	} {
		if !strings.Contains(colored, want) {
			t.Errorf("missing project task color %q in %q", want, colored)
		}
	}
	if ansi.Strip(colored) != project.Output {
		t.Fatal("color rendering changed project text")
	}
	projectStatus, err := session.Execute("show project status")
	if err != nil {
		t.Fatal(err)
	}
	colored = renderSpans(projectStatus.Output, projectStatus.Spans, session.Colors(), colorprofile.TrueColor)
	if !strings.Contains(colored, "\x1b[38;2;83;199;255mactive\x1b[0m") || ansi.Strip(colored) != projectStatus.Output {
		t.Fatalf("project status color or text changed unexpectedly: %q", colored)
	}
	tasks, err := session.Execute("show task status all")
	if err != nil {
		t.Fatal(err)
	}
	colored = renderSpans(tasks.Output, tasks.Spans, session.Colors(), colorprofile.TrueColor)
	for _, want := range []string{
		"\x1b[38;2;169;216;242mpending\x1b[0m",
		"\x1b[38;2;121;217;190mcompleted\x1b[0m",
		"\x1b[38;2;83;199;255min-progress\x1b[0m",
		"\x1b[38;2;255;118;132mhigh\x1b[0m",
		"\x1b[38;2;135;201;255mnormal\x1b[0m",
		"\x1b[38;2;160;185;255mlow\x1b[0m",
		"\x1b[38;2;255;83;100m2000-01-01\x1b[0m",
		"\x1b[38;2;121;217;190m2099-01-05\x1b[0m",
	} {
		if !strings.Contains(colored, want) {
			t.Errorf("missing task table color %q in %q", want, colored)
		}
	}
	if ansi.Strip(colored) != tasks.Output {
		t.Fatal("color rendering changed task table text")
	}
}

func TestBundledThemeTaskTableRendering(t *testing.T) {
	for _, theme := range []struct {
		name string
		want []string
	}{
		{"aurora", []string{
			"\x1b[38;2;88;230;193mSTATUS\x1b[0m",
			"\x1b[38;2;255;208;117m42\x1b[0m",
			"\x1b[38;2;200;183;255mpending\x1b[0m",
			"\x1b[38;2;255;113;138mhigh\x1b[0m",
			"\x1b[38;2;145;232;167m2099-12-31\x1b[0m",
		}},
		{"professional", []string{
			"\x1b[38;2;87;191;255mSTATUS\x1b[0m",
			"\x1b[38;2;255;209;102m42\x1b[0m",
			"\x1b[38;2;210;224;237mpending\x1b[0m",
			"\x1b[38;2;255;102;92mhigh\x1b[0m",
			"\x1b[38;2;114;214;160m2099-12-31\x1b[0m",
		}},
	} {
		t.Run(theme.name, func(t *testing.T) {
			flash := testThemeFlash(t)
			cfg := model.Default()
			cfg.Tasks = []model.Task{{ID: 42, Title: "Explore the stars", Status: model.TaskPending,
				Priority: model.PriorityHigh, Due: "2099-12-31"}}
			session := interpreter.New(nruntime.New(cfg), "v1")
			session.SetFlashStore(flash)
			for _, command := range []string{"configure terminal", "theme flash:themes/" + theme.name + ".theme", "end"} {
				if _, err := session.Execute(command); err != nil {
					t.Fatalf("%s: %v", command, err)
				}
			}
			result, err := session.Execute("show task status all")
			if err != nil {
				t.Fatal(err)
			}
			colored := renderSpans(result.Output, result.Spans, session.Colors(), colorprofile.TrueColor)
			for _, want := range theme.want {
				if !strings.Contains(colored, want) {
					t.Errorf("missing %s color %q in %q", theme.name, want, colored)
				}
			}
			if ansi.Strip(colored) != result.Output {
				t.Fatalf("%s colors changed task table text", theme.name)
			}
		})
	}
}

func TestAccessListShowColors(t *testing.T) {
	state := nruntime.New(model.Default())
	state.SetTheme("", map[string]string{
		"config-number": "yellow", "config-command": "blue", "project-name": "cyan",
		"message-success": "green", "message-error": "red",
	})
	session := interpreter.New(state, "v1")
	for _, line := range []string{"conf t", "access-list TEAM", "permit project networking", "deny project any"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	result, err := session.Execute("show")
	if err != nil {
		t.Fatal(err)
	}
	m := shellModel{session: session, colorProfile: colorprofile.ANSI}
	colored := m.render(result.Output, result.Spans)
	for _, want := range []string{
		"\x1b[33m10\x1b[0m \x1b[32mpermit\x1b[0m \x1b[34mproject\x1b[0m \x1b[36mnetworking\x1b[0m",
		"\x1b[33m20\x1b[0m \x1b[31mdeny\x1b[0m \x1b[34mproject\x1b[0m \x1b[36many\x1b[0m",
		"implicit \x1b[31mdeny\x1b[0m \x1b[34mproject\x1b[0m any",
	} {
		if !strings.Contains(colored, want) {
			t.Fatalf("missing colored access-list line %q in %q", want, colored)
		}
	}
	if ansi.Strip(colored) != result.Output {
		t.Fatal("color rendering changed access-list text")
	}
	m.colorProfile = colorprofile.NoTTY
	if got := m.render(result.Output, result.Spans); got != result.Output {
		t.Fatalf("colorless output = %q", got)
	}
}

func TestProjectProgressRendering(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "web", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{
		{ID: 1, Project: "web", Status: model.TaskCompleted},
		{ID: 2, Project: "web", Status: model.TaskPending},
	}
	state := nruntime.New(cfg)
	state.SetTheme("", map[string]string{
		model.RoleProjectProgressDone: "green", model.RoleProjectProgressLeft: "blue",
		model.RoleProjectProgressText: "yellow",
	})
	session := interpreter.New(state, "v1")
	result, err := session.Execute("show project web")
	if err != nil {
		t.Fatal(err)
	}
	colored := renderSpans(result.Output, result.Spans, session.Colors(), colorprofile.ANSI)
	if !strings.Contains(colored, "\x1b[32m██████████\x1b[0m\x1b[34m░░░░░░░░░░\x1b[0m") ||
		!strings.Contains(colored, "\x1b[33m50%\x1b[0m") ||
		!strings.Contains(colored, "\x1b[33m1 completed · 1 remaining\x1b[0m") || ansi.Strip(colored) != result.Output {
		t.Fatalf("colored progress = %q", colored)
	}
	if got := renderSpans(result.Output, result.Spans, session.Colors(), colorprofile.NoTTY); got != result.Output {
		t.Fatalf("colorless progress = %q", got)
	}
}

func TestCustomFlashListingColors(t *testing.T) {
	flash := testThemeFlash(t)
	filename := filepath.Join(flash.Directory, "backup.config")
	if err := os.WriteFile(filename, []byte("example"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filename)
	if err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(model.Default())
	session := interpreter.New(state, "v1")
	session.SetFlashStore(flash)
	for _, line := range []string{
		"conf t", "color file-size red", "color file-date magenta", "color file-time yellow",
		"color file-name green", "color directory-name bright-blue", "end",
	} {
		if _, err := session.Execute(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	for _, command := range []string{"dir flash:", "show flash:"} {
		result, err := session.Execute(command)
		if err != nil {
			t.Fatal(err)
		}
		rendered := renderSpans(result.Output, result.Spans, session.Colors(), colorprofile.ANSI)
		for _, want := range []string{
			fmt.Sprintf("\x1b[31m%10d\x1b[0m", info.Size()),
			"\x1b[35m" + info.ModTime().Format("Jan 02 2006") + "\x1b[0m",
			"\x1b[33m" + info.ModTime().Format("15:04:05 -07:00") + "\x1b[0m",
			"\x1b[32mbackup.config\x1b[0m",
			"\x1b[94mthemes/\x1b[0m",
		} {
			if !strings.Contains(rendered, want) {
				t.Errorf("%s missing %q in %q", command, want, rendered)
			}
		}
		if ansi.Strip(rendered) != result.Output {
			t.Errorf("%s changed the plain output", command)
		}
	}
}

func TestFlashListingColorRendering(t *testing.T) {
	flash := testThemeFlash(t)
	if err := os.WriteFile(filepath.Join(flash.Directory, "backup.config"), []byte("example"), 0o600); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(model.Default())
	session := interpreter.New(state, "v1")
	session.SetFlashStore(flash)
	state.SetTheme("flash:themes/test.theme", map[string]string{
		"file-listing-title": "cyan", "file-name": "blue", "directory-name": "cyan",
	})
	for _, tt := range []struct {
		command string
		want    []string
	}{
		{"dir flash:", []string{"\x1b[36mDirectory of flash:/\x1b[0m", "\x1b[34mbackup.config\x1b[0m", "\x1b[36mthemes/\x1b[0m"}},
		{"show flash:", []string{"\x1b[34mbackup.config\x1b[0m", "\x1b[36mthemes/\x1b[0m"}},
		{"show flash:themes/", []string{"\x1b[36mDirectory of flash:themes/\x1b[0m", "\x1b[34mnatt.theme\x1b[0m"}},
	} {
		result, err := session.Execute(tt.command)
		if err != nil || !result.PageOutput {
			t.Fatalf("%s: %v", tt.command, err)
		}
		rendered := renderSpans(result.Output, result.Spans, session.Colors(), colorprofile.ANSI)
		for _, want := range tt.want {
			if !strings.Contains(rendered, want) {
				t.Errorf("%s missing %q in %q", tt.command, want, rendered)
			}
		}
		if ansi.Strip(rendered) != result.Output ||
			renderSpans(result.Output, result.Spans, session.Colors(), colorprofile.NoTTY) != result.Output ||
			renderSpans(result.Output, result.Spans, model.Colors{}, colorprofile.ANSI) != result.Output {
			t.Errorf("%s changed the plain output", tt.command)
		}
	}
	result, err := session.Execute("dir flash:")
	if err != nil {
		t.Fatal(err)
	}
	m := shellModel{session: session, input: newShellInput(session), colorProfile: colorprofile.ANSI, width: 200, height: 20}
	m.input.SetValue("dir flash:")
	_, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	want := session.Prompt() + "dir flash:\n" + strings.TrimSuffix(renderSpans(result.Output, result.Spans, session.Colors(), colorprofile.ANSI), "\n")
	if command == nil {
		t.Fatal("shell did not render the themed listing")
	}
	if got, expected := command(), tea.Println(want)(); !reflect.DeepEqual(got, expected) {
		t.Fatalf("shell output = %#v, want %#v", got, expected)
	}
}

func TestChatMuteNoticeColors(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "alice", Privilege: model.PrivilegeAdmin}}
	state := nruntime.New(cfg)
	state.SetTheme("", map[string]string{"chat-muted-notice": "red"})
	sender, recipient := interpreter.New(state, "v1"), interpreter.New(state, "v1")
	if err := recipient.SetRemoteUser("alice"); err != nil {
		t.Fatal(err)
	}
	for _, session := range []*interpreter.Session{sender, recipient} {
		if err := session.StartInteractive(); err != nil {
			t.Fatal(err)
		}
		defer session.Close()
	}
	if _, err := recipient.Execute("chat mute console"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		profile colorprofile.Profile
		notice  string
	}{
		{colorprofile.ANSI, "\x1b[31m% alice has muted you; message not sent\x1b[0m"},
		{colorprofile.NoTTY, "% alice has muted you; message not sent"},
	} {
		m := shellModel{session: sender, input: newShellInput(sender), colorProfile: tc.profile}
		m.input.SetValue("chat alice hello")
		_, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		want := tea.Println("NATT# chat alice hello\n" + tc.notice)
		if command == nil || !reflect.DeepEqual(command(), want()) {
			t.Fatalf("mute notice for %v: want %q", tc.profile, tc.notice)
		}
	}
}

func TestChatMessageColors(t *testing.T) {
	state := nruntime.New(model.Default())
	session := interpreter.New(state, "v1")
	for _, line := range []string{"conf t", "color chat-time bright-black", "color chat-user cyan", "color chat-separator white", "end"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	message := nruntime.ChatMessage{
		From: nruntime.ResourceVisitor{Name: "anna", Label: "SSH-02"}, Text: "Hello",
		SentAt: time.Date(2026, 12, 30, 16, 42, 0, 0, time.UTC), ShowSession: true,
	}
	for _, tt := range []struct {
		profile colorprofile.Profile
		want    string
	}{
		{colorprofile.ANSI, "\x1b[90m[16:42]\x1b[0m \x1b[36manna\x1b[0m (SSH-02)\x1b[37m#\x1b[0m Hello"},
		{colorprofile.NoTTY, "[16:42] anna (SSH-02)# Hello"},
	} {
		m := shellModel{session: session, input: newShellInput(session), colorProfile: tt.profile}
		_, command := m.Update(chatReceivedMsg{message})
		if command == nil || !reflect.DeepEqual(command(), tea.Println(tt.want)()) {
			t.Fatalf("chat output for %v: want %q", tt.profile, tt.want)
		}
	}
	if got := (model.Colors{}).Color("chat-separator"); got != "" {
		t.Fatalf("unconfigured theme colored chat separator: %q", got)
	}
	plain := interpreter.New(nruntime.New(model.Default()), "v1")
	m := shellModel{session: plain, input: newShellInput(plain), colorProfile: colorprofile.ANSI}
	_, command := m.Update(chatReceivedMsg{message})
	if command == nil || !reflect.DeepEqual(command(), tea.Println("[16:42] anna (SSH-02)# Hello")()) {
		t.Fatal("chat without a theme should be uncolored")
	}
}

func TestFlashCompletionPathColors(t *testing.T) {
	flash := testThemeFlash(t)
	state := nruntime.New(model.Default())
	state.SetTheme("", map[string]string{
		"completion-flash-prefix": "blue", "completion-flash-directory": "cyan", "completion-flash-separator": "red", "completion-flash-file": "green",
	})
	session := interpreter.New(state, "v1")
	session.SetFlashStore(flash)
	input := "more flash:themes/"
	choices, err := session.FlashCompletion(input)
	if err != nil || len(choices) == 0 {
		t.Fatalf("theme completions: %v, %v", choices, err)
	}
	width := 0
	for _, choice := range choices {
		width = max(width, len(choice.Value))
	}
	var expected strings.Builder
	expected.WriteString(session.Prompt() + input + "?")
	for _, choice := range choices {
		name := strings.TrimPrefix(choice.Value, "flash:themes/")
		fmt.Fprintf(&expected, "\n  \x1b[34mflash:\x1b[0m\x1b[36mthemes\x1b[0m\x1b[31m/\x1b[0m\x1b[32m%s\x1b[0m%sTheme file",
			name, strings.Repeat(" ", width-len(choice.Value)+2))
	}
	for _, profile := range []colorprofile.Profile{colorprofile.ANSI, colorprofile.NoTTY} {
		m := shellModel{session: session, input: newShellInput(session), colorProfile: profile}
		m.input.SetValue(input)
		m.input.CursorEnd()
		updated, command := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
		if command == nil || updated.(shellModel).input.Value() != input {
			t.Fatal("completion help changed the input")
		}
		want := expected.String()
		if profile == colorprofile.NoTTY {
			want = ansi.Strip(want)
		}
		if got := command(); !reflect.DeepEqual(got, tea.Println(want)()) {
			t.Fatalf("completion output = %#v, want %q", got, want)
		}
	}
	directory := colorFlashCompletion("flash:themes/nested/", session.Colors(), colorprofile.ANSI)
	if directory != "\x1b[34mflash:\x1b[0m\x1b[36mthemes\x1b[0m\x1b[31m/\x1b[0m\x1b[36mnested\x1b[0m\x1b[31m/\x1b[0m" {
		t.Fatalf("directory completion = %q", directory)
	}
}

func TestColoredPaginationRestartsStyles(t *testing.T) {
	firstPrint := func(command tea.Cmd) tea.Msg {
		return reflect.ValueOf(command()).Index(0).Interface().(tea.Cmd)()
	}
	state := nruntime.New(model.Default())
	state.SetTheme("flash:themes/test.theme", map[string]string{"status-pending": "white"})
	s := interpreter.New(state, "v1")
	m := shellModel{
		session: s, colorProfile: colorprofile.ANSI, width: 4, height: 2,
		page: "pending\n", pageSpans: []interpreter.OutputSpan{{Start: 0, End: 7, Role: "status-pending"}},
	}
	updated, first := m.nextPage(pageScreen)
	m = updated.(shellModel)
	if got := firstPrint(first); !reflect.DeepEqual(got, tea.Println("\x1b[37mpend\x1b[0m")()) {
		t.Fatalf("first page did not close its color: %#v", got)
	}
	updated, second := m.nextPage(pageScreen)
	m = updated.(shellModel)
	if got := firstPrint(second); !reflect.DeepEqual(got, tea.Println("\x1b[37ming\x1b[0m")()) || m.page != "" || len(m.pageSpans) != 0 {
		t.Fatalf("second page did not restore its color: %#v", got)
	}
}

func TestThemeUpdatesShellColorsImmediately(t *testing.T) {
	flash := testThemeFlash(t)
	state := nruntime.New(model.Default())
	s := interpreter.New(state, "v1")
	s.SetFlashStore(flash)
	if _, err := s.Execute("conf t"); err != nil {
		t.Fatal(err)
	}
	m := shellModel{session: s, input: newShellInput(s), colorProfile: colorprofile.TrueColor}
	m.input.SetValue("theme flash:themes/natt.theme")
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if got := m.View().Content; !strings.Contains(got, colorText("NATT", "prompt-hostname", s.Colors(), colorprofile.TrueColor)) ||
		!strings.Contains(got, colorText("config", "prompt-mode", s.Colors(), colorprofile.TrueColor)) || s.Colors().Color("prompt-hostname") == "" {
		t.Fatalf("NATT theme was not applied to the prompt: %q", got)
	}
	if got := colorText("done", "status-completed", s.Colors(), colorprofile.TrueColor); got == "done" || ansi.Strip(got) != "done" {
		t.Fatalf("NATT theme was not applied to output: %q", got)
	}
	m.input.SetValue("theme flash:themes/nord.theme")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if got := m.View().Content; !strings.Contains(got, "\x1b[38;2;136;192;208mNATT") {
		t.Fatalf("theme switch did not update the prompt: %q", got)
	}
	m.input.SetValue("no theme")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if got := m.View().Content; strings.Contains(got, "\x1b[38;2;") || !strings.HasPrefix(ansi.Strip(got), "NATT(config)# ") {
		t.Fatalf("no theme did not restore colorless output: %q", got)
	}
}

func TestCustomThemeColorsPromptAndOutput(t *testing.T) {
	flash := testThemeFlash(t)
	content := "color prompt-hostname magenta\ncolor prompt-mode bright-blue\ncolor prompt-separator red\n" +
		"color prompt-project-name bright-magenta\ncolor prompt-parentheses white\ncolor prompt-unsaved-marker yellow\ncolor prompt-symbol green\n" +
		"color show-title cyan\ncolor status-completed red\ncolor task-id cyan\ncolor priority-normal yellow\n"
	if err := os.WriteFile(filepath.Join(flash.Directory, "themes", "custom.theme"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{{ID: 1, Title: "completed is a title", Project: "home", Status: model.TaskCompleted, Priority: model.PriorityNormal}}
	state := nruntime.New(cfg)
	session := interpreter.New(state, "v1")
	session.SetFlashStore(flash)
	for _, line := range []string{"conf t", "theme flash:themes/custom.theme", "end", "use project home", "description home project"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	m := shellModel{session: session, input: newShellInput(session), colorProfile: colorprofile.ANSI}
	m.syncPromptStyle()
	want := "\x1b[35mNATT\x1b[0m\x1b[37m(\x1b[0m\x1b[94mproject\x1b[0m\x1b[31m-\x1b[0m\x1b[95mhome\x1b[0m\x1b[37m)\x1b[0m\x1b[33m*\x1b[0m\x1b[32m#\x1b[0m "
	if got := m.View().Content; !strings.Contains(got, want) {
		t.Fatalf("prompt segments: %q, want %q", got, want)
	}
	if got := colorText("completed", "status-completed", session.Colors(), colorprofile.ANSI); got != "\x1b[31mcompleted\x1b[0m" {
		t.Fatalf("custom output color: %q", got)
	}
	if got := colorText("missing", "no-such-role", session.Colors(), colorprofile.ANSI); got != "missing" {
		t.Fatalf("missing role should be uncolored: %q", got)
	}
	result, err := session.Execute("show task status all")
	if err != nil {
		t.Fatal(err)
	}
	rendered := renderSpans(result.Output, result.Spans, session.Colors(), colorprofile.ANSI)
	if !strings.Contains(rendered, "\x1b[31mcompleted\x1b[0m") ||
		!strings.Contains(rendered, "completed is a title") || ansi.Strip(rendered) != result.Output {
		t.Fatalf("semantic task output: %q", rendered)
	}
}
