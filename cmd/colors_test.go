package cmd

import (
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func TestColorRendering(t *testing.T) {
	text := "pending completed in a title"
	spans := []interpreter.OutputSpan{{Start: 0, End: len("pending"), Role: "status-pending"}}
	colors := model.Colors{Overrides: map[string]string{"status-pending": "magenta"}}
	got := renderSpans(text, spans, colors, colorprofile.TrueColor)
	if got != "\x1b[35mpending\x1b[0m completed in a title" || ansi.Strip(got) != text {
		t.Fatalf("semantic color output: %q", got)
	}
	colors.Disabled = true
	if got := renderSpans(text, spans, colors, colorprofile.TrueColor); got != text {
		t.Fatalf("disabled colors: %q", got)
	}
	colors.Disabled = false
	if got := renderSpans(text, spans, colors, colorprofile.NoTTY); got != text {
		t.Fatalf("unsupported terminal: %q", got)
	}
	colors.Overrides["status-pending"] = "bright-magenta"
	if got := renderSpans(text, spans, colors, colorprofile.ANSI); got != "\x1b[95mpending\x1b[0m completed in a title" {
		t.Fatalf("bright color output: %q", got)
	}
	colors.Overrides["status-pending"] = "#ff8700"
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

func TestColoredPaginationRestartsStyles(t *testing.T) {
	firstPrint := func(command tea.Cmd) tea.Msg {
		return reflect.ValueOf(command()).Index(0).Interface().(tea.Cmd)()
	}
	s := interpreter.New(nruntime.New(model.Default()), "v1")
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

func TestShellAppliesConfiguredSemanticColors(t *testing.T) {
	cfg := model.Default()
	cfg.Colors.Overrides = map[string]string{"prompt": "magenta", "status-completed": "red"}
	cfg.Tasks = []model.Task{{ID: 1, Title: "completed is a title", Status: model.TaskCompleted, Priority: model.PriorityNormal}}
	s := interpreter.New(nruntime.New(cfg), "v1")
	result, err := s.Execute("show task status all")
	if err != nil {
		t.Fatal(err)
	}
	output := strings.TrimSuffix(result.Output, "\n")
	for _, header := range []string{"ID", "STATUS", "PRIORITY", "PROJECT", "DUE", "TITLE"} {
		output = strings.Replace(output, header, "\x1b[36m"+header+"\x1b[0m", 1)
	}
	output = strings.Replace(output, "completed", "\x1b[31mcompleted\x1b[0m", 1)
	output = strings.Replace(output, "\n1  ", "\n\x1b[36m1\x1b[0m  ", 1)
	output = strings.Replace(output, "normal", "\x1b[33mnormal\x1b[0m", 1)
	m := shellModel{session: s, input: newShellInput(s), colorProfile: colorprofile.ANSI, height: 24}
	m.input.SetValue("show task status all")
	_, print := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	want := tea.Println("\x1b[35mNATT\x1b[0m\x1b[32m#\x1b[0m show task status all\n" + output)
	if print == nil || !reflect.DeepEqual(print(), want()) {
		t.Fatal("configured colors were not applied to the intended shell output")
	}
}

func TestDisabledColorOutputAndPrompt(t *testing.T) {
	cfg := model.Default()
	cfg.Colors.Disabled = true
	s := interpreter.New(nruntime.New(cfg), "v1")
	m := shellModel{session: s, input: newShellInput(s), colorProfile: colorprofile.ANSI}
	m.syncPromptStyle()
	if got := m.View().Content; strings.Contains(got, "\x1b[36m") || strings.Contains(got, "\x1b[37") {
		t.Fatalf("disabled prompt contains palette color: %q", got)
	}

	result, err := s.Execute("show project status")
	if err != nil {
		t.Fatal(err)
	}
	m.input.SetValue("show project status")
	_, print := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	want := tea.Println("NATT# show project status\n" + strings.TrimSuffix(result.Output, "\n"))
	if print == nil || !reflect.DeepEqual(print(), want()) {
		t.Fatal("disabled output contains color escapes")
	}
}

func TestTaskColorsInShellOutput(t *testing.T) {
	today := time.Now().Format("2006-01-02")
	cfg := model.Default()
	cfg.Colors.Overrides = map[string]string{"task-id": "#ff8700", "priority-high": "bright-red", "due-today": "#22aa55"}
	cfg.Tasks = []model.Task{{ID: 1, Title: "high " + today, Status: model.TaskPending, Priority: model.PriorityHigh, Due: today}}
	s := interpreter.New(nruntime.New(cfg), "v1")
	result, err := s.Execute("show task status all")
	if err != nil {
		t.Fatal(err)
	}
	output := strings.TrimSuffix(result.Output, "\n")
	for _, header := range []string{"ID", "STATUS", "PRIORITY", "PROJECT", "DUE", "TITLE"} {
		output = strings.Replace(output, header, "\x1b[36m"+header+"\x1b[0m", 1)
	}
	output = strings.Replace(output, "\n1  ", "\n\x1b[38;2;255;135;0m1\x1b[0m  ", 1)
	output = strings.Replace(output, "pending", "\x1b[37mpending\x1b[0m", 1)
	output = strings.Replace(output, "high", "\x1b[91mhigh\x1b[0m", 1)
	output = strings.Replace(output, today, "\x1b[38;2;34;170;85m"+today+"\x1b[0m", 1)
	m := shellModel{session: s, input: newShellInput(s), colorProfile: colorprofile.TrueColor, height: 24}
	m.input.SetValue("show task status all")
	_, print := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if time.Now().Format("2006-01-02") != today {
		t.Skip("local day changed during test")
	}
	want := tea.Println("\x1b[36mNATT\x1b[0m\x1b[32m#\x1b[0m show task status all\n" + output)
	if print == nil || !reflect.DeepEqual(print(), want()) {
		t.Fatal("configured task colors were not applied to their intended cells")
	}
}

func TestColorCommandsUpdatePromptImmediately(t *testing.T) {
	s := interpreter.New(nruntime.New(model.Default()), "v1")
	if _, err := s.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}
	m := shellModel{session: s, input: newShellInput(s), colorProfile: colorprofile.TrueColor}
	m.input.SetValue("color prompt #ff8700")
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if got := m.View().Content; !strings.Contains(got, "\x1b[38;2;255;135;0mNATT") {
		t.Fatalf("prompt did not use updated color: %q", got)
	}
	m.input.SetValue("no color enable")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if got := m.View().Content; strings.Contains(got, "\x1b[38;2;255;135;0m") || strings.Contains(got, "\x1b[37") {
		t.Fatalf("prompt remained colored after disabling: %q", got)
	}
}

func TestSegmentedPromptColors(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive}}
	cfg.Colors.Overrides = map[string]string{
		"prompt": "magenta", "prompt-context": "bright-blue", "prompt-separator": "red",
		"prompt-project-name": "bright-magenta", "prompt-dirty": "yellow", "prompt-symbol": "green",
	}
	session := interpreter.New(nruntime.New(cfg), "v1")
	for _, line := range []string{"use project home", "description home project"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	m := shellModel{session: session, input: newShellInput(session), colorProfile: colorprofile.ANSI}
	m.syncPromptStyle()
	want := "\x1b[35mNATT\x1b[0m\x1b[37m(\x1b[0m\x1b[94mproject\x1b[0m\x1b[31m-\x1b[0m\x1b[95mhome\x1b[0m\x1b[37m)\x1b[0m\x1b[33m*\x1b[0m\x1b[32m#\x1b[0m "
	if got := m.View().Content; !strings.HasPrefix(got, want) {
		t.Fatalf("prompt segments: %q, want prefix %q", got, want)
	}
	result, err := session.Execute("show task status")
	if err != nil {
		t.Fatal(err)
	}
	output := strings.TrimSuffix(result.Output, "\n")
	for _, header := range []string{"ID", "STATUS", "PRIORITY", "PROJECT", "DUE", "TITLE"} {
		output = strings.Replace(output, header, "\x1b[36m"+header+"\x1b[0m", 1)
	}
	m.input.SetValue("show task status")
	_, print := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if print == nil || !reflect.DeepEqual(print(), tea.Println(want+"show task status\n"+output)()) {
		t.Fatal("command transcript did not preserve the segmented prompt")
	}
}

func TestPromptSegmentColorsChangeImmediately(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "v1")
	if _, err := session.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}

	m := shellModel{session: session, input: newShellInput(session), colorProfile: colorprofile.TrueColor}
	for _, line := range []string{"color prompt-context #abcdef", "color prompt-parentheses #123456", "color prompt-dirty bright-red", "color prompt-symbol bright-green"} {
		m.input.SetValue(line)
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
	}
	want := "\x1b[36mNATT\x1b[0m\x1b[38;2;18;52;86m(\x1b[0m\x1b[38;2;171;205;239mconfig\x1b[0m\x1b[38;2;18;52;86m)\x1b[0m\x1b[91m*\x1b[0m\x1b[92m#\x1b[0m "
	if got := m.View().Content; !strings.HasPrefix(got, want) {
		t.Fatalf("updated prompt segments: %q, want prefix %q", got, want)
	}
	m.input.SetValue("no color enable")
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	got := m.View().Content
	if !strings.HasPrefix(ansi.Strip(got), "NATT(config)*# ") ||
		strings.Contains(got, "\x1b[38;2;") || strings.Contains(got, "\x1b[91m") || strings.Contains(got, "\x1b[92m") {
		t.Fatalf("disabled segmented prompt: %q", got)
	}
}

func TestProjectPromptColorsConfiguredInShell(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "coding", Status: model.ProjectActive}}
	session := interpreter.New(nruntime.New(cfg), "v1")
	m := shellModel{session: session, input: newShellInput(session), colorProfile: colorprofile.TrueColor}
	for _, line := range []string{
		"conf t", "color prompt-context #abcdef", "color prompt-separator #123456",
		"color prompt-project-name #fedcba", "end", "use project coding",
	} {
		m.input.SetValue(line)
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
		if m.commandFailed {
			t.Fatalf("command failed: %s", line)
		}
	}
	want := "\x1b[36mNATT\x1b[0m\x1b[37m(\x1b[0m\x1b[38;2;171;205;239mproject\x1b[0m\x1b[38;2;18;52;86m-\x1b[0m\x1b[38;2;254;220;186mcoding\x1b[0m\x1b[37m)\x1b[0m\x1b[33m*\x1b[0m\x1b[32m#\x1b[0m "
	if got := m.View().Content; !strings.HasPrefix(got, want) {
		t.Fatalf("configured project prompt: %q, want prefix %q", got, want)
	}
}
