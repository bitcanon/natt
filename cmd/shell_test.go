package cmd

import (
	"reflect"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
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
		"  project         Show project details\n" +
		"  projects        Show projects\n" +
		"  running-config  Show the running configuration\n" +
		"  startup-config  Show the startup configuration\n" +
		"  status          Show configuration status\n" +
		"  tag             Show tags or tag details\n" +
		"  task            Show a task\n" +
		"  tasks           Show tasks\n" +
		"  version         Show the application version\n" +
		"  <cr>")
	if command == nil || !reflect.DeepEqual(command(), want()) || m.input.Value() != "show " {
		t.Fatal("context help did not preserve the prompt")
	}

	m.input.SetValue("unknown")
	m.input.CursorEnd()
	updated, command = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(shellModel)
	if command == nil || m.input.Value() != "unknown" {
		t.Fatal("invalid command was not preserved for correction")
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
				expected := tea.Println("NATT# show t\n  tag  task  tasks")
				if !reflect.DeepEqual(print(), expected()) {
					t.Fatal("completion list did not retain the entered command")
				}
			}
		})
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
		m := shellModel{session: session, input: input, confirm: confirm, deleteTask: 1, history: []string{"version"}, pos: 1, draft: "draft"}
		updated, command := m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
		got := updated.(shellModel)
		if command == nil ||
			got.input.Value() != "answer" || got.input.Position() != 3 || got.input.Prompt != input.Prompt ||
			got.confirm != confirm || got.deleteTask != 1 || got.pos != 1 || got.draft != "draft" ||
			!reflect.DeepEqual(got.history, m.history) {
			t.Fatalf("Ctrl+L changed shell state (confirmation=%v)", confirm)
		}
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
