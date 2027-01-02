package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/storage"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func TestShellCompletionAndError(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Config{}), "dev")
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	m := shellModel{session: session, input: input}

	m.input.SetValue("show r")
	m.input.CursorEnd()
	updated, command := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(shellModel)
	if command != nil || m.input.Value() != "show running-config " {
		t.Fatalf("completion = %q", m.input.Value())
	}

	m.input.SetValue("show ")
	m.input.CursorEnd()
	updated, command = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	want := tea.Println("NATT# show ?\n" +
		"  access-list     Show project access lists\n" +
		"  flash:          List files in flash\n" +
		"  flash:themes/   List theme files\n" +
		"  logging         Show event log\n" +
		"  mind            Show Mind Management information\n" +
		"  project         Show project status or details\n" +
		"  running-config  Show the running configuration\n" +
		"  startup-config  Show the startup configuration\n" +
		"  status          Show configuration status\n" +
		"  tag             Show tag summary or details\n" +
		"  task            Show task status or details\n" +
		"  version         Show the application version\n" +
		"  <cr>")
	if command == nil || !reflect.DeepEqual(command(), want()) || m.input.Value() != "show " {
		t.Fatal("context help did not preserve the prompt")
	}

	m.input.SetValue("unknown")
	m.input.CursorEnd()
	updated, command = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if command == nil || m.input.Value() != "" {
		t.Fatal("invalid command did not clear the input")
	}

	m.input.SetValue("configure terminal")
	m.input.CursorEnd()
	updated, command = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if command == nil || m.input.Prompt != "NATT(config)# " || m.input.Value() != "" {
		t.Fatalf("configuration prompt = %q, input = %q", m.input.Prompt, m.input.Value())
	}
	for _, line := range []string{`project "home lab"`, "exit", "end"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	m.input.SetValue("show project ho")
	m.input.CursorEnd()
	updated, command = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(shellModel)
	if command != nil || m.input.Value() != `show project "home lab" ` {
		t.Fatalf("resource completion = %q", m.input.Value())
	}
}

func TestInfobarLeavesPromptAligned(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive}}
	session := interpreter.New(nruntime.New(cfg), "v1")
	session.SetLocalUser("mikael")
	if _, err := session.Execute("use project home"); err != nil {
		t.Fatal(err)
	}
	m := shellModel{session: session, input: newShellInput(session), width: 80}
	m.setSessionPrompt()
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "NATT(project-home)# ") ||
		strings.TrimSpace(lines[1]) != "╰─ mikael (local)" {
		t.Fatalf("unexpected prompt layout: %q", m.View().Content)
	}
	_, printed := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if printed == nil || !reflect.DeepEqual(printed(), tea.Println("NATT(project-home)# ")()) {
		t.Fatal("command history is not aligned with the active prompt")
	}
	if _, err := session.Execute("end"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Execute("conf t"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Execute("infobar top"); err != nil {
		t.Fatal(err)
	}
	m.setSessionPrompt()
	lines = strings.Split(ansi.Strip(m.View().Content), "\n")
	if len(lines) != 2 || strings.TrimSpace(lines[0]) != "╭─ mikael (local)" ||
		!strings.HasPrefix(lines[1], "NATT(config)*# ") {
		t.Fatalf("unexpected top infobar layout: %q", m.View().Content)
	}
}

func TestInfobarInitialPasswordWarning(t *testing.T) {
	hash, err := auth.HashPassword(initialAdminPassword)
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "admin", Privilege: model.PrivilegeAdmin, PasswordHash: hash}}
	state := nruntime.New(cfg)
	session := interpreter.New(state, "v1")
	session.SetLocalUser("mikael")
	session.SetStore(storage.File{Path: filepath.Join(t.TempDir(), "startup.config")})
	guard := &initialPasswordGuard{}
	m := shellModel{
		session: session, input: newShellInput(session), width: 80,
		sshNotice: &sshPasswordNotice{state: state, running: guard, local: true},
	}
	assertNotice := func(want string) {
		t.Helper()
		view := ansi.Strip(m.View().Content)
		if !strings.Contains(view, want) {
			t.Fatalf("infobar missing %q: %q", want, view)
		}
	}
	assertNotice("mikael (local) - SSH disabled: change admin password")
	m.width = 25
	assertNotice("SSH disabled:")
	m.width = 80
	for _, line := range []string{"configure terminal", "user admin"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	if err := session.SetPassword("a new admin password"); err != nil {
		t.Fatal(err)
	}
	assertNotice("SSH disabled: save configuration")
	remoteNotice := &sshPasswordNotice{state: state, running: guard}
	if got := remoteNotice.text(); got != "" {
		t.Fatalf("SSH is already enabled for running config: %q", got)
	}
	for _, line := range []string{"end", "write memory"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	if view := ansi.Strip(m.View().Content); strings.Contains(view, "SSH disabled") {
		t.Fatalf("saved password still blocked: %q", view)
	}
	if err := state.Update(func(cfg *model.Config) error { cfg.Users[0].PasswordHash = hash; return nil }); err != nil {
		t.Fatal(err)
	}
	if got := remoteNotice.text(); got != "SSH disabled: change admin password" {
		t.Fatalf("remote infobar did not reflect running configuration: %q", got)
	}
	if err := state.Update(func(cfg *model.Config) error { cfg.Users[0].PasswordHash = "invalid"; return nil }); err != nil {
		t.Fatal(err)
	}
	assertNotice("SSH status unavailable")
}

func TestChatModeInputAndPaste(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "alice", Privilege: model.PrivilegeAdmin}}
	state := nruntime.New(cfg)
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
	for _, line := range []string{"conf t", "user alice"} {
		if _, err := sender.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	m := shellModel{session: sender, input: newShellInput(sender)}
	updated, _ := m.Update(tea.PasteMsg{Content: "chat alice\nunintended\n"})
	m = updated.(shellModel)
	if !sender.InChat() {
		t.Fatal("paste did not enter chat")
	}
	select {
	case message := <-recipient.ChatMessages():
		t.Fatalf("paste sent an unintended message: %+v", message)
	default:
	}
	m.input.SetValue("exit")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	m.input.SetValue("chat alice")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if !sender.InChat() {
		t.Fatal("chat mode not entered")
	}
	m.input.SetValue("password ")
	m.input.CursorEnd()
	updated, _ = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	if m.input.Value() != "password ?" {
		t.Fatalf("question mark intercepted: %q", m.input.Value())
	}
	updated, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if command == nil || !reflect.DeepEqual(command(), tea.Println("NATT(chat-alice)# password ?")()) ||
		len(m.history) == 0 || m.history[len(m.history)-1] != "password ?" {
		t.Fatal("chat message was treated as a password command")
	}
	select {
	case message := <-recipient.ChatMessages():
		if message.Text != "password ?" {
			t.Fatalf("literal message: %+v", message)
		}
	default:
		t.Fatal("literal message was not delivered")
	}
	recipient.Close()
	m.input.SetValue("please retry?")
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if !m.commandFailed || m.input.Value() != "please retry?" {
		t.Fatalf("failed delivery lost input: %q", m.input.Value())
	}
	m.input.SetValue("")
	updated, _ = m.Update(tea.PasteMsg{Content: "exit\nend\n"})
	m = updated.(shellModel)
	if sender.InChat() || !strings.Contains(m.input.Prompt, "(config-user)") {
		t.Fatalf("paste executed commands after leaving chat: %q", m.input.Prompt)
	}
}

func TestChatPreservesDraftAndDefersDuringPaging(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "v1")
	m := shellModel{session: session, input: newShellInput(session), paging: true}
	m.input.SetValue("show task")
	m.input.SetCursor(4)
	message := nruntime.ChatMessage{
		From: nruntime.ResourceVisitor{Name: "anna", Label: "SSH-02"}, Text: "Hello",
		SentAt: time.Date(2026, 12, 30, 16, 42, 0, 0, time.UTC),
	}

	updated, command := m.Update(chatReceivedMsg{message})
	m = updated.(shellModel)
	if command != nil || m.pendingChat == nil || m.input.Value() != "show task" || m.input.Position() != 4 {
		t.Fatal("incoming chat interrupted paging or the draft")
	}
	updated, command = m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	m = updated.(shellModel)
	if command == nil || !reflect.DeepEqual(command(), tea.Println("[16:42] anna# Hello")()) ||
		m.pendingChat != nil || m.input.Value() != "show task" || m.input.Position() != 4 {
		t.Fatal("deferred chat was not displayed with the draft preserved")
	}
	m.clearing = true
	updated, command = m.Update(chatReceivedMsg{message})
	m = updated.(shellModel)
	if command != nil || m.pendingChat == nil {
		t.Fatal("chat was printed while clearing")
	}
	updated, command = m.Update(screenClearedMsg{})
	m = updated.(shellModel)
	if command == nil || !reflect.DeepEqual(command(), tea.Println("[16:42] anna# Hello")()) ||
		m.pendingChat != nil || m.input.Value() != "show task" {
		t.Fatal("chat was not displayed after clearing")
	}
}

func TestSharedProjectPromptRefreshPreservesInput(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive}}
	state := nruntime.New(cfg)
	first, second := interpreter.New(state, "v1"), interpreter.New(state, "v1")
	defer first.Close()
	defer second.Close()
	if _, err := first.Execute("use project home"); err != nil {
		t.Fatal(err)
	}
	m := shellModel{session: first, input: newShellInput(first)}
	m.setSessionPrompt()
	m.input.SetValue("show task")
	m.input.CursorEnd()
	if _, err := second.Execute("use project home"); err != nil {
		t.Fatal(err)
	}
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updated.(shellModel)
	if m.input.Prompt != "NATT(project-home)# " || m.input.Value() != "show task" ||
		!strings.Contains(ansi.Strip(m.View().Content), "console (local) - with console") {
		t.Fatalf("shared prompt or draft changed unexpectedly: %q, %q", m.input.Prompt, m.input.Value())
	}
	m.confirm = true
	m.input.Prompt = "Confirm? [y/N] "
	second.Close()
	updated, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updated.(shellModel)
	if m.input.Prompt != "Confirm? [y/N] " {
		t.Fatalf("confirmation prompt overwritten: %q", m.input.Prompt)
	}
	m.confirm = false
	m.input.Prompt = m.promptText
	updated, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updated.(shellModel)
	if m.input.Prompt != "NATT(project-home)# " || m.input.Value() != "show task" ||
		strings.Contains(ansi.Strip(m.View().Content), "with console") {
		t.Fatalf("prompt after departure: %q, draft %q", m.input.Prompt, m.input.Value())
	}
}

func TestStatusBarKeepsLockVisibleOnNarrowTerminal(t *testing.T) {
	cfg := model.Default()
	hash, err := auth.HashPassword(initialAdminPassword)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Users = []model.User{{Name: "anna", Privilege: model.PrivilegeAdmin}, {Name: "mikael", Privilege: model.PrivilegeAdmin}, {Name: "admin", Privilege: model.PrivilegeAdmin, PasswordHash: hash}}
	cfg.Tasks = []model.Task{{ID: 42, Title: "example", Status: model.TaskPending}}
	state := nruntime.New(cfg)
	editor, viewer := interpreter.New(state, "v1"), interpreter.New(state, "v1")
	defer editor.Close()
	defer viewer.Close()
	for _, entry := range []struct {
		session *interpreter.Session
		user    string
		label   string
	}{{editor, "anna", "SSH-02"}, {viewer, "mikael", "SSH-01"}} {
		if err := entry.session.SetRemoteUser(entry.user); err != nil {
			t.Fatal(err)
		}
		entry.session.SetSessionLabel(entry.label)
		if _, err := entry.session.Execute("conf t"); err != nil {
			t.Fatal(err)
		}
		if _, err := entry.session.Execute("task 42"); err != nil {
			t.Fatal(err)
		}
	}
	m := shellModel{
		session: viewer, input: newShellInput(viewer), width: 30,
		sshNotice: &sshPasswordNotice{state: state, running: &initialPasswordGuard{}},
	}
	m.setSessionPrompt()
	m.input.SetValue("show")
	for _, width := range []int{30, 12} {
		m.width = width
		m.syncInputWidth()
		lines := strings.Split(ansi.Strip(m.View().Content), "\n")
		if len(lines) != 2 || ansi.StringWidth(lines[0]) > width || ansi.StringWidth(lines[1]) > width || !strings.Contains(lines[1], "locked") ||
			strings.Contains(lines[0], "[locked]") || m.input.Value() != "show" {
			t.Fatalf("width %d: view %q, input %q", width, m.View().Content, m.input.Value())
		}
	}
}

func TestMultilinePaste(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	m := shellModel{session: session, input: newShellInput(session)}
	updated, command := m.Update(tea.PasteMsg{Content: "conf t\r\nhostname ROUTER\r\nend"})
	m = updated.(shellModel)
	if command == nil || m.input.Prompt != "ROUTER(config)*# " || m.input.Value() != "end" {
		t.Fatalf("pasted configuration or final line: prompt %q, input %q", m.input.Prompt, m.input.Value())
	}
	if !reflect.DeepEqual(m.history, []string{"conf t", "hostname ROUTER"}) {
		t.Fatalf("paste history: %v", m.history)
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if m.input.Prompt != "ROUTER*# " {
		t.Fatalf("final pasted command did not run: %q", m.input.Prompt)
	}
}

func TestDoShowShellCompletion(t *testing.T) {
	cfg := model.Default()
	cfg.Tasks = []model.Task{{ID: 9, Title: "example", Status: model.TaskPending, Priority: model.PriorityNormal}}
	session := interpreter.New(nruntime.New(cfg), "dev")
	if _, err := session.Execute("conf t"); err != nil {
		t.Fatal(err)
	}
	m := shellModel{session: session, input: newShellInput(session)}
	for _, tc := range []struct{ input, want string }{
		{"do sh", "do show "},
		{"do show run task ", "do show run task 9 "},
	} {
		m.input.SetValue(tc.input)
		m.input.CursorEnd()
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		m = updated.(shellModel)
		if m.input.Value() != tc.want {
			t.Errorf("completion %q = %q, want %q", tc.input, m.input.Value(), tc.want)
		}
	}
	updated, output := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	want := tea.Println("NATT(config)# do show run task 9 \ntask 9\n title \"example\"\n status pending\n priority normal\n!")
	if m.commandFailed || m.input.Prompt != "NATT(config)# " || output == nil || !reflect.DeepEqual(output(), want()) {
		t.Fatalf("do show did not display the task in configuration mode: prompt %q", m.input.Prompt)
	}
}

func TestMultilinePasteCompletedTask(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "networking", Status: model.ProjectActive}}
	cfg.Tags = []model.Tag{{Name: "automation"}, {Name: "networking"}}
	cfg.Tasks = []model.Task{{ID: 9, Title: "original", Status: model.TaskPending, Priority: model.PriorityNormal}}
	r := nruntime.New(cfg)
	session := interpreter.New(r, "dev")
	m := shellModel{session: session, input: newShellInput(session)}
	paste := "conf t\ntask 9\n title \"Configure CloudNS DDNS\"\n status completed\n priority normal\n project networking\n tag automation networking\n due 2026-12-20\n completed-date 2026-12-29\nend\n"
	updated, _ := m.Update(tea.PasteMsg{Content: paste})
	m = updated.(shellModel)
	task := r.Running().Tasks[0]
	if m.commandFailed || m.input.Prompt != "NATT*# " || task.Status != model.TaskCompleted ||
		task.Title != "Configure CloudNS DDNS" || task.Project != "networking" ||
		!reflect.DeepEqual(task.Tags, []string{"automation", "networking"}) ||
		task.Due != "2026-12-20" || task.CompletedDate != "2026-12-29" {
		t.Fatalf("pasted task configuration failed: %+v, prompt %q", task, m.input.Prompt)
	}
}

func TestEditNotesAndSafePaste(t *testing.T) {
	cfg := model.Default()
	cfg.Tasks = []model.Task{{ID: 1, Title: "example", Status: model.TaskPending, Priority: model.PriorityNormal, Notes: []string{"original"}}}
	r := nruntime.New(cfg)
	session := interpreter.New(r, "dev")
	for _, line := range []string{"conf t", "task 1"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	m := shellModel{session: session, input: newShellInput(session)}
	enter := func(line string) {
		t.Helper()
		m.input.SetValue(line)
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
	}
	enter("notes edit")
	if !m.notesEditing || m.input.Prompt != "> " {
		t.Fatalf("notes mode did not start: %+v", m)
	}
	updated, _ := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	if m.input.Value() != "?" {
		t.Fatalf("question mark was not entered literally: %q", m.input.Value())
	}
	enter("replacement")
	if got := r.Running().Tasks[0].Notes; !reflect.DeepEqual(got, []string{"original"}) {
		t.Fatalf("notes changed before save: %q", got)
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(shellModel)
	if m.notesEditing || !reflect.DeepEqual(r.Running().Tasks[0].Notes, []string{"original"}) {
		t.Fatal("cancelling notes changed the task")
	}
	enter("notes edit")
	paste := "first\n\n\\.\n\\\\.\nend\n.\nstatus completed\n"
	updated, _ = m.Update(tea.PasteMsg{Content: paste})
	m = updated.(shellModel)
	want := []string{"first", "", ".", `\.`, "end"}
	task := r.Running().Tasks[0]
	if m.notesEditing || m.input.Prompt != "NATT(config-task)*# " ||
		!reflect.DeepEqual(task.Notes, want) || task.Status != model.TaskPending {
		t.Fatalf("unsafe or incorrect pasted notes: %+v, prompt %q", task, m.input.Prompt)
	}
	if strings.Contains(strings.Join(m.history, "\n"), "first") {
		t.Fatal("note content was added to command history")
	}
}

func TestEditNotesReportsDeletedTask(t *testing.T) {
	cfg := model.Default()
	cfg.Tasks = []model.Task{{ID: 1, Title: "example", Status: model.TaskPending, Priority: model.PriorityNormal}}
	r := nruntime.New(cfg)
	session := interpreter.New(r, "dev")
	for _, line := range []string{"conf t", "task 1"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	m := shellModel{session: session, input: newShellInput(session)}
	m.input.SetValue("notes edit")
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if err := r.Update(func(cfg *model.Config) error { cfg.Tasks = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	m.input.SetValue(".")
	updated, print := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	want := tea.Println("> .\n% task 1 not found")
	if !m.commandFailed || m.notesEditing || print == nil || !reflect.DeepEqual(print(), want()) {
		t.Fatal("deleted task error was not surfaced")
	}
}

func TestMultilinePastePreservesInputAroundCursor(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	if _, err := session.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}
	m := shellModel{session: session, input: newShellInput(session)}
	m.input.SetValue("hostname tail")
	m.input.SetCursor(len("hostname "))
	updated, _ := m.Update(tea.PasteMsg{Content: "LAB\nend\n"})
	m = updated.(shellModel)
	if session.Prompt() != "LAB*# " || m.input.Value() != "tail" || m.input.Position() != 0 {
		t.Fatalf("paste did not preserve suffix: prompt %q, input %q, cursor %d", session.Prompt(), m.input.Value(), m.input.Position())
	}
}

func TestMultilinePasteStopsOnErrorOrPrompt(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		check       func(*testing.T, shellModel, *nruntime.Runtime)
	}{
		{
			name: "error", input: "conf t\ncolor missing red\nhostname BAD\nend\n",
			check: func(t *testing.T, m shellModel, r *nruntime.Runtime) {
				if !m.commandFailed || m.input.Prompt != "NATT(config)# " || r.Running().Hostname != "NATT" {
					t.Fatal("paste continued after a failed command")
				}
			},
		},
		{
			name: "confirmation", input: "conf t\nhostname LAB\nend\nreload\ny\nconf t\nhostname BAD\n",
			check: func(t *testing.T, m shellModel, r *nruntime.Runtime) {
				if !m.confirm || r.Running().Hostname != "LAB" || m.input.Value() != "" {
					t.Fatal("paste answered a confirmation or ran later commands")
				}
			},
		},
		{
			name: "password", input: "conf t\nuser bob\npassword\nsecret\nsecret\nend\n",
			check: func(t *testing.T, m shellModel, _ *nruntime.Runtime) {
				if m.passwordStage != 1 || m.passwordFirst != "" || m.input.Value() != "" || strings.Contains(strings.Join(m.history, "\n"), "secret") {
					t.Fatal("paste supplied a password or continued past the prompt")
				}
			},
		},
		{
			name: "pager", input: "show version\nconf t\nhostname BAD\n",
			check: func(t *testing.T, m shellModel, r *nruntime.Runtime) {
				if !m.paging || r.Running().Hostname != "NATT" {
					t.Fatal("paste continued while output was paged")
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := nruntime.New(model.Default())
			session := interpreter.New(r, "dev")
			m := shellModel{session: session, input: newShellInput(session), width: 40, height: 3}
			updated, command := m.Update(tea.PasteMsg{Content: tc.input})
			m = updated.(shellModel)
			if command == nil {
				t.Fatal("paste did not produce output")
			}
			tc.check(t, m, r)
		})
	}
}

func TestMultilinePasteRejectedAtInteractivePrompts(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*shellModel)
	}{
		{"confirmation", func(m *shellModel) { m.confirm = true }},
		{"password", func(m *shellModel) { m.passwordStage = 1 }},
		{"pager", func(m *shellModel) { m.paging = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session := interpreter.New(nruntime.New(model.Default()), "dev")
			m := shellModel{session: session, input: newShellInput(session)}
			tc.setup(&m)
			m.input.SetValue("existing")
			updated, command := m.Update(tea.PasteMsg{Content: "yes\nother\n"})
			m = updated.(shellModel)
			want := tea.Println("% Multiline paste is unavailable during confirmation, password entry, or paging.")
			if command == nil || !reflect.DeepEqual(command(), want()) || m.input.Value() != "existing" {
				t.Fatal("multiline paste was not rejected safely")
			}
		})
	}
}

func TestFailedCommandHistory(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	m := shellModel{session: session, input: newShellInput(session)}
	enter := func(line string) tea.Cmd {
		t.Helper()
		m.input.SetValue(line)
		updated, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
		return command
	}
	key := func(code rune) {
		t.Helper()
		updated, _ := m.Update(tea.KeyPressMsg{Code: code})
		m = updated.(shellModel)
	}
	enter("show version")
	output := enter("dir")
	want := tea.Println("NATT# dir\n% usage: dir flash:[<directory>/]")
	if output == nil || !reflect.DeepEqual(output(), want()) || m.input.Value() != "" || m.input.Prompt != "NATT# " {
		t.Fatalf("failed command did not clear prompt or report error: %q", m.input.Value())
	}
	key(tea.KeyUp)
	if m.input.Value() != "dir" {
		t.Fatalf("Up did not recall failed command: %q", m.input.Value())
	}
	key(tea.KeyUp)
	if m.input.Value() != "show version" {
		t.Fatalf("Up did not recall earlier command: %q", m.input.Value())
	}
	key(tea.KeyDown)
	if m.input.Value() != "dir" {
		t.Fatalf("Down did not return to failed command: %q", m.input.Value())
	}
	key(tea.KeyDown)
	if m.input.Value() != "" {
		t.Fatalf("Down did not return to empty prompt: %q", m.input.Value())
	}
	m.input.SetValue("draft")
	key(tea.KeyUp)
	key(tea.KeyDown)
	if m.input.Value() != "draft" {
		t.Fatalf("history navigation did not restore draft: %q", m.input.Value())
	}
	enter(`show "`)
	if m.input.Value() != "" {
		t.Fatal("parse error did not clear the prompt")
	}
	key(tea.KeyUp)
	if m.input.Value() != `show "` {
		t.Fatalf("parse error was not retained in history: %q", m.input.Value())
	}
}

func TestFlashCompletionAndConfirmation(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "test"
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.Save("backup", cfg, false); err != nil {
		t.Fatal(err)
	}
	startup := cfg
	startup.Hostname = "SAVED"
	if err := (storage.FlashStartup{Flash: flash}).Save(startup); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(cfg)
	session := interpreter.New(state, "test")
	session.SetFlashStore(flash)
	m := shellModel{session: session, input: newShellInput(session)}
	for _, tt := range []struct{ input, want string }{
		{"copy fl", "copy flash:"},
		{"delete fl", "delete flash:"},
		{"copy run fl", "copy run flash:"},
		{"dir fl", "dir flash:"},
		{"show fl", "show flash:"},
		{"more fl", "more flash:"},
		{"more flash:st", "more flash:startup-config "},
		{"more flash:ba", "more flash:backup.config "},
		{"copy flash:", "copy flash:"},
		{"copy flash:st", "copy flash:startup-config "},
		{"copy flash:ba", "copy flash:backup.config "},
		{"copy flash:startup-config ru", "copy flash:startup-config running-config "},
		{"copy flash:startup-config fl", "copy flash:startup-config flash:"},
		{"copy flash:startup-config flash:ba", "copy flash:startup-config flash:backup.config "},
		{"delete flash:", "delete flash:backup.config "},
		{"copy run flash:", "copy run flash:backup.config "},
	} {
		m.input.SetValue(tt.input)
		m.input.CursorEnd()
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		m = updated.(shellModel)
		if m.input.Value() != tt.want {
			t.Errorf("Tab after %q = %q, want %q", tt.input, m.input.Value(), tt.want)
		}
	}
	m.input.SetValue("delete flash:")
	m.input.CursorEnd()
	updated, output := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	if output == nil || !reflect.DeepEqual(output(), tea.Println("NATT# delete flash:?\n  flash:backup.config  Configuration backup")()) {
		t.Fatal("context help did not show the flash filename")
	}
	m.input.SetValue("more flash:")
	m.input.CursorEnd()
	updated, output = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expectedMore := tea.Println("NATT# more flash:?\n" +
		"  flash:backup.config   Configuration file\n" +
		"  flash:startup-config  Configuration file")
	if output == nil || !reflect.DeepEqual(output(), expectedMore()) {
		t.Fatal("more context help did not list startup-config and backups")
	}
	m.input.SetValue("more flash:startup-config ")
	m.input.CursorEnd()
	updated, output = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	if output == nil || !reflect.DeepEqual(output(), tea.Println("NATT# more flash:startup-config ?\n  <cr>")()) {
		t.Fatal("more context help did not show the executable hint")
	}
	m.input.SetValue("show flash: ")
	m.input.CursorEnd()
	updated, output = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	if output == nil || !reflect.DeepEqual(output(), tea.Println("NATT# show flash: ?\n  <cr>")()) {
		t.Fatal("show flash: context help did not show the executable hint")
	}
	enter := func(line string) tea.Cmd {
		t.Helper()
		m.input.SetValue(line)
		m.input.CursorEnd()
		updated, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
		return command
	}
	oldBackup, err := flash.Read("backup")
	if err != nil {
		t.Fatal(err)
	}
	enter("copy flash:startup-config flash:backup")
	if !m.confirm || m.input.Prompt != "Overwrite flash:backup.config? [y/N] " {
		t.Fatal("flash-to-flash overwrite did not prompt")
	}
	enter("n")
	if content, err := flash.Read("backup"); err != nil || content != oldBackup || m.confirm {
		t.Fatalf("declining overwrite changed backup: %v", err)
	}
	enter("copy flash:startup-config backup")
	enter("y")
	startupText, startupErr := flash.Read("startup-config")
	backupText, backupErr := flash.Read("backup")
	if startupErr != nil || backupErr != nil || backupText != startupText || m.confirm {
		t.Fatalf("confirmed flash overwrite: %v, %v", startupErr, backupErr)
	}
	enter("copy flash:startup-config running-config")
	if !m.confirm || m.input.Prompt != "Replace running-config with flash:startup-config? [y/N] " {
		t.Fatal("loading running-config did not prompt")
	}
	enter("n")
	if m.confirm || state.Running().Hostname != cfg.Hostname || state.Dirty() {
		t.Fatal("declining load changed running-config")
	}
	enter("copy flash:startup-config running-config")
	enter("y")
	if m.confirm || state.Running().Hostname != startup.Hostname || state.Startup().Hostname != cfg.Hostname ||
		!state.Dirty() || m.input.Prompt != "SAVED*# " {
		t.Fatal("confirmed load did not replace only running-config")
	}
	enter("delete flash:backup")
	if !m.confirm || m.input.Prompt != "Delete flash:backup.config? [y/N] " {
		t.Fatal("delete did not prompt")
	}
	enter("maybe")
	if !m.confirm {
		t.Fatal("invalid confirmation accepted")
	}
	enter("n")
	if m.confirm || m.flashConfirm != nil {
		t.Fatal("declining deletion did not clear confirmation")
	}
	if exists, err := flash.Exists("backup"); err != nil || !exists {
		t.Fatalf("declining deletion changed backup: %v, %v", exists, err)
	}
	enter("delete flash:backup")
	enter("y")
	if exists, err := flash.Exists("backup"); err != nil || exists || m.confirm {
		t.Fatalf("confirming deletion failed: %v, %v", exists, err)
	}
}

func TestWriteEraseCancellation(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "test"
	cfg.Projects = []model.Project{{Name: "old", Status: model.ProjectActive}}
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	store := provisionedStartup{FlashStartup: storage.FlashStartup{Flash: flash}}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(cfg)
	state.SetColorOverride(model.RoleMessageError, "red")
	session := interpreter.New(state, "test")
	session.SetStore(store)
	session.SetFlashStore(flash)
	m := shellModel{session: session, input: newShellInput(session), colorProfile: colorprofile.ANSI}
	m.input.SetValue("write er")
	m.input.CursorEnd()
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(shellModel)
	if got := m.input.Value(); got != "write erase " {
		t.Fatalf("erase completion: %q", got)
	}
	updated, output := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	if output == nil {
		t.Fatal("erase help was not shown")
	}
	help := fmt.Sprint(output())
	for _, want := range []string{"example", "full", "<cr>"} {
		if !strings.Contains(help, want) {
			t.Errorf("erase help %q is missing %q", help, want)
		}
	}
	for _, line := range []string{"write erase", "n"} {
		m.input.SetValue(line)
		m.input.CursorEnd()
		updated, output := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
		if line == "write erase" {
			if output == nil {
				t.Fatal("erase warning was not shown")
			}
			message := fmt.Sprint(output())
			if !strings.Contains(message, "\x1b[31m") || !strings.Contains(message, "WARNING: ALL CURRENT CONFIGURATION") || !strings.Contains(message, "permanent unless you have a backup") {
				t.Fatalf("erase warning was not red or complete: %q", message)
			}
		}
	}
	if m.confirm {
		t.Fatal("declining erase did not clear confirmation")
	}
	if exists, err := flash.Exists("startup-config"); err != nil || !exists {
		t.Fatalf("declining erase removed startup-config: %v, %v", exists, err)
	}
	if len(state.Running().Projects) != 1 {
		t.Fatal("declining erase changed the running configuration")
	}
	for _, line := range []string{"write erase", "y"} {
		m.input.SetValue(line)
		m.input.CursorEnd()
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
	}
	if m.confirm || len(state.Running().Projects) != 0 || state.Dirty() {
		t.Fatal("confirmed erase did not immediately reset both configurations")
	}
}

func TestThemeDeleteCompletionAndCancellation(t *testing.T) {
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	path := "flash:themes/custom.theme"
	if err := os.WriteFile(filepath.Join(flash.Directory, "themes", "custom.theme"), []byte("invalid theme"), 0o600); err != nil {
		t.Fatal(err)
	}
	session := interpreter.New(nruntime.New(model.Default()), "test")
	session.SetFlashStore(flash)
	m := shellModel{session: session, input: newShellInput(session)}
	for _, tt := range []struct{ input, want string }{
		{"delete flash:theme", "delete flash:themes/"},
		{"delete flash:themes/cust", "delete flash:themes/custom.theme "},
	} {
		m.input.SetValue(tt.input)
		m.input.CursorEnd()
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		m = updated.(shellModel)
		if got := m.input.Value(); got != tt.want {
			t.Errorf("Tab after %q = %q, want %q", tt.input, got, tt.want)
		}
	}
	m.input.SetValue("delete flash:theme ")
	m.input.CursorEnd()
	updated, output := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	if output == nil || !strings.Contains(fmt.Sprint(output()), "flash:themes/<name>.theme") {
		t.Fatal("partial theme help did not show the theme path")
	}
	for _, line := range []string{"delete " + path, "n"} {
		m.input.SetValue(line)
		m.input.CursorEnd()
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
	}
	if m.confirm {
		t.Fatal("declining theme deletion did not clear confirmation")
	}
	if exists, err := flash.ThemeExists(path); err != nil || !exists {
		t.Fatalf("declining theme deletion changed the file: %v, %v", exists, err)
	}
}

func TestThemeDirectoryCompletionForMore(t *testing.T) {
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(flash.Directory, "backups", "archive"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "slash/", Status: model.ProjectActive}}
	session := interpreter.New(nruntime.New(cfg), "test")
	session.SetFlashStore(flash)
	m := shellModel{session: session, input: newShellInput(session)}
	for _, tt := range []struct{ input, want string }{
		{"more flash:them", "more flash:themes/"},
		{"more flash:themes/natt.th", "more flash:themes/natt.theme "},
		{"dir flash:them", "dir flash:themes/ "},
		{"show flash:them", "show flash:themes/ "},
		{"show flash:back", "show flash:backups/ "},
		{"show flash:backups/ar", "show flash:backups/archive/ "},
		{"use project slash", "use project slash/ "},
	} {
		m.input.SetValue(tt.input)
		m.input.CursorEnd()
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		m = updated.(shellModel)
		if got := m.input.Value(); got != tt.want {
			t.Errorf("Tab after %q = %q, want %q", tt.input, got, tt.want)
		}
	}
	result, err := session.Execute("more flash:themes/natt.theme")
	if err != nil || !result.PageOutput || !strings.Contains(result.Output, "color prompt-hostname ") {
		t.Fatalf("theme file output: %+v, %v", result, err)
	}
}

func TestMoreFlashPager(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "test"
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := (storage.FlashStartup{Flash: flash}).Save(cfg); err != nil {
		t.Fatal(err)
	}
	session := interpreter.New(nruntime.New(cfg), "test")
	session.SetFlashStore(flash)
	m := shellModel{session: session, input: newShellInput(session), width: 40, height: 3}
	m.input.SetValue("more flash:startup-config")
	updated, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if command == nil || !m.paging || m.page == "" || m.View().Content != "--More--" {
		t.Fatal("more did not start the pager")
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	m = updated.(shellModel)
	updated, _ = m.Update(pagePrintedMsg{})
	m = updated.(shellModel)
	if m.paging || m.page != "" || m.input.Prompt != session.Prompt() {
		t.Fatal("quitting more did not restore the prompt")
	}
}

func TestAmbiguousCompletionExtendsCommonPrefix(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, tt := range []struct {
		name     string
		input    string
		position int
		want     string
		cursor   int
	}{
		{"common prefix", "show t", 6, "show ta", 7},
		{"already complete", "show ta", 7, "show ta", 7},
		{"preserve casing", "show T", 6, "show Ta", 7},
		{"preserve suffix", "show tX", 6, "show taX", 7},
		{"no shared prefix", "show ", 5, "show ", 5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := textinput.New()
			input.Prompt = session.Prompt()
			input.Focus()
			input.SetValue(tt.input)
			input.SetCursor(tt.position)
			model, print := (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: tea.KeyTab})
			got := model.(shellModel).input
			if got.Value() != tt.want || got.Position() != tt.cursor {
				t.Fatalf("completion = %q at %d, want %q at %d", got.Value(), got.Position(), tt.want, tt.cursor)
			}

			if print == nil {
				t.Fatal("ambiguous choices were not printed")
			}
			if tt.name == "common prefix" {
				expected := tea.Println("NATT# show t\n  tag  task")
				if !reflect.DeepEqual(print(), expected()) {
					t.Fatal("completion list did not retain the entered command")
				}
			}
		})
	}
}

func TestPipeTabCompletion(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"show running-config | inc", "show running-config | include "},
		{"show running-config | ex", "show running-config | exclude "},
		{"show running-config | b", "show running-config | begin "},
		{"show running-config|inc", "show running-config|include "},
		{"show running-config |inc", "show running-config |include "},
	} {
		input := textinput.New()
		input.Focus()
		input.SetValue(tc.input)
		input.CursorEnd()
		updated, _ := (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: tea.KeyTab})
		if got := updated.(shellModel).input.Value(); got != tc.want {
			t.Errorf("Tab after %q = %q, want %q", tc.input, got, tc.want)
		}
	}
	input := textinput.New()
	input.Focus()
	input.SetValue("show running-config|inc port")
	input.SetCursor(len([]rune("show running-config|inc")))
	updated, _ := (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if got := updated.(shellModel).input.Value(); got != "show running-config|include port" {
		t.Fatalf("Tab with trailing expression = %q", got)
	}
}

func TestClearScreenPreservesInput(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, confirm := range []bool{false, true} {
		input := textinput.New()
		input.Prompt = session.Prompt()
		if confirm {
			input.Prompt = "Delete task 1? [y/N] "
		}
		input.Focus()
		input.SetValue("answer")
		input.SetCursor(3)
		output, _ := newShellOutput(io.Discard)
		m := shellModel{session: session, input: input, output: output, confirm: confirm, deleteTask: 1, history: []string{"show version"}, pos: 1, draft: "draft"}
		updated, command := m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
		got := updated.(shellModel)
		if command == nil ||
			got.input.Value() != "answer" || got.input.Position() != 3 || got.input.Prompt != input.Prompt ||
			got.confirm != confirm || got.deleteTask != 1 || got.pos != 1 || got.draft != "draft" ||
			!reflect.DeepEqual(got.history, m.history) {
			t.Fatalf("Ctrl+L changed shell state (confirmation=%v)", confirm)
		}
		updated, _ = got.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
		got = updated.(shellModel)
		if got.input.Value() != "answer" {
			t.Fatal("input was processed before the screen was cleared")
		}
		updated, _ = got.Update(screenClearedMsg{})
		got = updated.(shellModel)
		if got.input.Value() != "ansxwer" {
			t.Fatalf("queued input was not restored: %q", got.input.Value())
		}
	}
}

func TestPasswordEntryIsHidden(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, line := range []string{"configure terminal", "user admin", "privilege admin"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	m := shellModel{session: session, input: input}
	enter := func(value string) {
		t.Helper()
		m.input.SetValue(value)
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
	}
	enter("password")
	if m.passwordStage != 1 || m.input.EchoMode != textinput.EchoNone {
		t.Fatal("password prompt is not hidden")
	}
	m.input.SetValue("sensitive-password")
	if strings.Contains(m.View().Content, "sensitive-password") {
		t.Fatal("password visible in the prompt")
	}
	enter("sensitive-password")
	enter("sensitive-password")
	if m.passwordStage != 0 || m.passwordFirst != "" || m.input.EchoMode != textinput.EchoNormal ||
		strings.Contains(strings.Join(m.history, " "), "sensitive-password") {
		t.Fatal("password remained in shell state or history")
	}
	enter("password plaintext-is-invalid")
	if m.input.Value() != "" || strings.Contains(strings.Join(m.history, " "), "plaintext-is-invalid") {
		t.Fatal("invalid inline password remained in input or history")
	}
}

func TestSplitPage(t *testing.T) {
	for _, tt := range []struct {
		text      string
		width     int
		rows      int
		page      string
		remaining string
	}{
		{"one\ntwo\nthree", 10, 2, "one\ntwo\n", "three"},
		{"123456789", 4, 2, "12345678", "9"},
		{"1234\nnext", 4, 1, "1234\n", "next"},
		{"ab界cd", 4, 1, "ab界", "cd"},
		{"e\u0301x\nend", 2, 1, "e\u0301x\n", "end"},
		{"only", 4, 1, "only", ""},
	} {
		page, remaining := splitPage(tt.text, tt.width, tt.rows)
		if page != tt.page || remaining != tt.remaining {
			t.Errorf("splitPage(%q, %d, %d) = %q, %q; want %q, %q",
				tt.text, tt.width, tt.rows, page, remaining, tt.page, tt.remaining)
		}
	}
}

func TestShowPager(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	m := shellModel{session: session, input: input, width: 40, height: 4}
	enter := func(line string) tea.Cmd {
		t.Helper()
		m.input.SetValue(line)
		updated, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
		return command
	}
	first := enter("sh run")
	if first == nil || m.page == "" || m.View().Content != "--More--" {
		t.Fatal("abbreviated show did not start the pager")
	}
	remaining := m.page
	updated, command := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	m = updated.(shellModel)
	if command != nil || m.page != remaining || m.input.Value() != "" {
		t.Fatal("unrecognized pager key changed state")
	}
	updated, command = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m = updated.(shellModel)
	if command != nil || m.page != remaining || len(m.pageQueue) != 1 {
		t.Fatal("space was not queued while the previous page was printing")
	}
	updated, command = m.Update(pagePrintedMsg{})
	m = updated.(shellModel)
	if command == nil || len(m.page) >= len(remaining) || len(m.pageQueue) != 0 {
		t.Fatal("queued space did not advance the pager")
	}
	updated, _ = m.Update(pagePrintedMsg{})
	m = updated.(shellModel)
	updated, _ = m.Update(tea.WindowSizeMsg{Width: 20, Height: 2})
	m = updated.(shellModel)
	remaining = m.page
	updated, command = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m = updated.(shellModel)
	if command == nil || m.page == remaining {
		t.Fatal("pager did not advance after resizing")
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m = updated.(shellModel)
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	m = updated.(shellModel)
	if !m.pageQuit || len(m.pageQueue) != 0 {
		t.Fatal("quit did not cancel queued pages")
	}
	updated, _ = m.Update(pagePrintedMsg{})
	m = updated.(shellModel)
	if m.page != "" || !strings.Contains(m.View().Content, "NATT#") || m.input.Value() != "" {
		t.Fatal("quitting the pager did not restore the prompt")
	}
	m.height = 24
	enter("show version")
	if m.page != "" {
		t.Fatal("short output unexpectedly started the pager")
	}
	m.height = 3
	enter("show task status")
	if m.page == "" {
		t.Fatal("non-configuration show output did not start the pager")
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	m = updated.(shellModel)
	updated, _ = m.Update(pagePrintedMsg{})
	m = updated.(shellModel)
	enter("use project default")
	enter("sh task status")
	if m.page == "" {
		t.Fatal("project-mode show output did not start the pager")
	}
}

func TestPagerLineAdvance(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	input := newShellInput(session)
	m := shellModel{
		session: session, input: input, width: 4, height: 4,
		page: "abcdefgh\n\nxyz\nlonger\nend\nlast", paging: true, pageBusy: true,
	}
	send := func(msg tea.Msg) tea.Cmd {
		t.Helper()
		updated, command := m.Update(msg)
		m = updated.(shellModel)
		return command
	}
	for _, key := range []tea.KeyPressMsg{
		{Code: tea.KeyEnter},
		{Code: tea.KeySpace, Text: " "},
		{Code: tea.KeyEnter},
	} {
		if command := send(key); command != nil {
			t.Fatal("input was not queued while output was printing")
		}
	}
	for _, remaining := range []string{
		"efgh\n\nxyz\nlonger\nend\nlast",
		"longer\nend\nlast",
		"er\nend\nlast",
	} {
		if command := send(pagePrintedMsg{}); command == nil || m.page != remaining {
			t.Fatalf("queued pager advance left %q, want %q", m.page, remaining)
		}
	}
	send(pagePrintedMsg{})
	if command := send(tea.KeyPressMsg{Code: tea.KeyEnter}); command == nil || m.page != "end\nlast" {
		t.Fatalf("Enter did not advance one remaining display line: %q", m.page)
	}
	send(tea.KeyPressMsg{Code: tea.KeyEnter})
	send(tea.KeyPressMsg{Code: 'q', Text: "q"})
	send(pagePrintedMsg{})
	if m.paging || m.page != "" || len(m.pageQueue) != 0 || m.input.Prompt != "NATT# " || strings.Contains(m.View().Content, "--More--") {
		t.Fatal("quit did not discard queued line advances and restore the prompt")
	}

	m.page, m.paging = "last", true
	if command := send(tea.KeyPressMsg{Code: tea.KeyEnter}); command == nil || m.page != "" {
		t.Fatal("Enter did not print the final line")
	}
	send(pagePrintedMsg{})
	if m.paging || m.input.Prompt != "NATT# " || strings.Contains(m.View().Content, "--More--") {
		t.Fatal("final line did not restore the prompt")
	}
}

func TestTaskDeletionConfirmation(t *testing.T) {
	r := nruntime.New(model.Default())
	session := interpreter.New(r, "v1")
	for _, line := range []string{"configure terminal", "task new example", "exit"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	m := shellModel{session: session, input: input}
	enter := func(line string) tea.Cmd {
		m.input.SetValue(line)
		m.input.CursorEnd()
		updated, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
		return command
	}
	enter("no task 1")
	if !m.confirm || m.input.Prompt != "Delete task 1? [y/N] " || len(r.Running().Tasks) != 1 {
		t.Fatal("task deletion did not request confirmation")
	}
	enter("maybe")
	if !m.confirm || len(r.Running().Tasks) != 1 {
		t.Fatal("invalid confirmation changed the task")
	}
	enter("n")
	if m.confirm || len(r.Running().Tasks) != 1 || m.input.Prompt != session.Prompt() {
		t.Fatal("declining deletion changed the task or prompt")
	}
	enter("no task 1")
	updated, _ := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(shellModel)
	if m.confirm || len(r.Running().Tasks) != 1 {
		t.Fatal("cancelling deletion changed the task")
	}
	enter("no task 1")
	enter("y")
	if m.confirm || len(r.Running().Tasks) != 0 || m.input.Prompt != session.Prompt() {
		t.Fatal("confirming deletion did not remove the task")
	}
}

func TestProjectDeletionConfirmation(t *testing.T) {
	r := nruntime.New(model.Default())
	session := interpreter.New(r, "v1")
	for _, line := range []string{
		"configure terminal", "project home", "exit",
		"task new one", "project home", "exit",
		"task new two", "project home", "exit",
		"task new other", "exit",
	} {
		if _, err := session.Execute(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	m := shellModel{session: session, input: newShellInput(session)}
	enter := func(line string) tea.Cmd {
		t.Helper()
		m.input.SetValue(line)
		m.input.CursorEnd()
		updated, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
		return command
	}
	before := r.Running()
	output := enter("no project HOME")
	expected := tea.Println("NATT(config)*# no project HOME\n% project \"home\" is referenced by tasks 1, 2")
	if output == nil || !reflect.DeepEqual(output(), expected()) || !m.confirm ||
		m.input.Prompt != "Delete project \"home\" and 2 associated tasks? [y/N] " || !reflect.DeepEqual(before, r.Running()) {
		t.Fatal("project deletion did not list tasks and request confirmation")
	}
	enter("maybe")
	if !m.confirm || !reflect.DeepEqual(before, r.Running()) {
		t.Fatal("invalid confirmation changed the project")
	}
	enter("")
	if m.confirm || m.deleteProject != nil || !reflect.DeepEqual(before, r.Running()) || m.input.Prompt != session.Prompt() {
		t.Fatal("declining deletion changed the project or prompt")
	}
	enter("no project home")
	updated, _ := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = updated.(shellModel)
	if m.confirm || m.deleteProject != nil || !reflect.DeepEqual(before, r.Running()) {
		t.Fatal("cancelling deletion changed the project")
	}
	enter("no project home")
	enter("yes")
	after := r.Running()
	if m.confirm || m.deleteProject != nil || len(after.Projects) != 0 || len(after.Tasks) != 1 ||
		after.Tasks[0].ID != 3 || m.input.Prompt != session.Prompt() {
		t.Fatal("confirming deletion did not remove the project and its tasks")
	}
}
