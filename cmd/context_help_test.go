package cmd

import (
	"reflect"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func TestProjectStatusContextHelp(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	input.SetValue("show project status")
	input.CursorEnd()
	m := shellModel{session: session, input: input}

	updated, print := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(shellModel)
	expectedTab := tea.Println("NATT# show project status\n  active  archived  completed")
	if print == nil || !reflect.DeepEqual(print(), expectedTab()) || m.input.Value() != "show project status " {
		t.Fatal("Tab did not retain the compact status list")
	}

	updated, print = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(shellModel)
	expectedTab = tea.Println("NATT# show project status \n  active  archived  completed")
	if print == nil || !reflect.DeepEqual(print(), expectedTab()) || m.input.Value() != "show project status " {
		t.Fatal("Tab after a space did not retain the compact status list")
	}

	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expectedHelp := tea.Println("NATT# show project status ?\n" +
		"  active     show active projects\n" +
		"  archived   show archived projects\n" +
		"  completed  show completed projects\n" +
		"  <cr>")
	if print == nil || !reflect.DeepEqual(print(), expectedHelp()) || m.input.Value() != "show project status " {
		t.Fatal("context help did not show descriptions or retain the input")
	}

	m.input.SetValue("show project status aTAIL")
	m.input.SetCursor(len("show project status a"))
	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expectedPartial := tea.Println("NATT# show project status a?TAIL\n" +
		"  active    show active projects\n" +
		"  archived  show archived projects")
	if print == nil || !reflect.DeepEqual(print(), expectedPartial()) || m.input.Value() != "show project status aTAIL" || m.input.Position() != len("show project status a") {
		t.Fatal("partial context help did not filter choices or retain the cursor")
	}

	for _, line := range []string{"configure terminal", "project demo"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	m.input.Prompt = session.Prompt()
	m.input.SetValue("status ")
	m.input.CursorEnd()
	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expectedConfig := tea.Println("NATT(config-project)*# status ?\n" +
		"  active     Set the project status to active\n" +
		"  archived   Set the project status to archived\n" +
		"  completed  Set the project status to completed")
	if print == nil || !reflect.DeepEqual(print(), expectedConfig()) || m.input.Value() != "status " {
		t.Fatal("configuration status help used the wrong context")
	}

	for _, line := range []string{"exit", "project 中", "exit", "project ab", "exit", "end"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	m.input.Prompt = session.Prompt()
	m.input.SetValue("show project ")
	m.input.CursorEnd()
	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expectedNames := tea.Println("NATT*# show project ?\n" +
		"  status  Show projects by status\n" +
		"  <name>  Show project details")
	if print == nil || !reflect.DeepEqual(print(), expectedNames()) || m.input.Value() != "show project " {
		t.Fatal("project syntax help was not concise")
	}
	if got := session.Complete("show project "); !reflect.DeepEqual(got, []string{"ab", "demo", "status", "中"}) {
		t.Fatalf("project Tab completion did not retain resource names: %v", got)
	}
}

func TestTagSummaryContextHelp(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, tt := range []struct {
		line string
		want string
	}{
		{"show tag ", "NATT# show tag ?\n" +
			"  summary  Show all tags\n" +
			"  <name>   Show tag details"},
		{"show tag summary ", "NATT# show tag summary ?\n  <cr>"},
	} {
		input := textinput.New()
		input.Prompt = session.Prompt()
		input.SetValue(tt.line)
		input.CursorEnd()
		updated, print := (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: '?', Text: "?"})
		if print == nil || !reflect.DeepEqual(print(), tea.Println(tt.want)()) || updated.(shellModel).input.Value() != tt.line {
			t.Errorf("context help for %q did not show the expected choices", tt.line)
		}
	}
}

func TestNoMatchingCompletionIsSilent(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, key := range []tea.KeyPressMsg{
		{Code: tea.KeyTab},
		{Code: '?', Text: "?"},
	} {
		input := textinput.New()
		input.Prompt = session.Prompt()
		input.Focus()
		input.SetValue("show project status zTAIL")
		input.SetCursor(len("show project status z"))
		updated, command := (shellModel{session: session, input: input}).Update(key)
		got := updated.(shellModel).input
		if command != nil || got.Value() != "show project status zTAIL" || got.Position() != len("show project status z") {
			t.Errorf("%s changed input or printed output", key.String())
		}
	}
}

func TestShowAccessListContextHelp(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, tc := range []struct {
		line, want string
	}{
		{"show access-list ", "NATT# show access-list ?\n" +
			"  check   Check project access\n" +
			"  <name>  Show an access list\n" +
			"  <cr>"},
		{"show access-list check ", "NATT# show access-list check ?\n" +
			"  <cr>"},
	} {
		input := textinput.New()
		input.Prompt = session.Prompt()
		input.SetValue(tc.line)
		input.CursorEnd()
		updated, print := (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: '?', Text: "?"})
		if print == nil || !reflect.DeepEqual(print(), tea.Println(tc.want)()) || updated.(shellModel).input.Value() != tc.line {
			t.Errorf("missing help for %q", tc.line)
		}
	}
}

func TestProjectAccessSummaryHelp(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "alice", Privilege: model.PrivilegeUser}, {Name: "bob", Privilege: model.PrivilegeUser}}
	session := interpreter.New(nruntime.New(cfg), "dev")
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	m := shellModel{session: session, input: input}
	for _, tc := range []struct {
		line, want string
	}{
		{"show access-list check ", "NATT# show access-list check ?\n" +
			"  alice  Check this user's access\n" +
			"  bob    Check this user's access\n" +
			"  <cr>"},
		{"show access-list check alice ", "NATT# show access-list check alice ?\n" +
			"  project  Check project access\n" +
			"  <cr>"},
	} {
		m.input.SetValue(tc.line)
		m.input.CursorEnd()
		updated, print := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
		m = updated.(shellModel)
		if print == nil || !reflect.DeepEqual(print(), tea.Println(tc.want)()) || m.input.Value() != tc.line {
			t.Errorf("summary help for %q was incorrect", tc.line)
		}
	}
	m.input.SetValue("show access-list check ")
	m.input.CursorEnd()
	updated, print := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(shellModel)
	want := tea.Println("NATT# show access-list check \n  alice  bob")
	if print == nil || !reflect.DeepEqual(print(), want()) || m.input.Value() != "show access-list check " {
		t.Fatal("Tab did not list matching users")
	}
}

func TestAccessListAndFreeFormArgumentHelp(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	if _, err := session.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		line, body string
	}{
		{"access-list ", "% usage: access-list <name>\n  access-list  Create or edit a project access list"},
		{"hostname ", "% usage: hostname <name>\n  hostname  Set the hostname"},
		{"rename project ", "% usage: rename project <old-name> <new-name>"},
	} {
		for _, key := range []tea.KeyPressMsg{{Code: '?', Text: "?"}, {Code: tea.KeyTab}} {
			input := textinput.New()
			input.Prompt = session.Prompt()
			input.Focus()
			input.SetValue(tc.line)
			input.CursorEnd()
			updated, print := (shellModel{session: session, input: input}).Update(key)
			if key.Code == '?' {
				want := tea.Println(session.Prompt() + tc.line + "?\n" + tc.body)
				if print == nil || !reflect.DeepEqual(print(), want()) {
					t.Errorf("? on %q did not show help", tc.line)
				}
			} else if print != nil {
				t.Errorf("Tab on %q printed output without completions", tc.line)
			}
			got := updated.(shellModel).input
			if got.Value() != tc.line || got.Position() != len(tc.line) {
				t.Errorf("%s on %q changed input or cursor", key.String(), tc.line)
			}
		}
	}
	if _, err := session.Execute("access-list TEAM"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"10 ", []string{"deny", "permit"}},
		{"10 permit ", []string{"project"}},
		{"10 permit project ", []string{"any"}},
	} {
		if got := session.Complete(tc.line); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("completion %q = %v, want %v", tc.line, got, tc.want)
		}
	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	input.SetValue("remark ")
	input.CursorEnd()
	_, print := (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	want := tea.Println("NATT(config-acl)*# remark ?\n% usage: remark <text>\n  remark  Set the access list remark")
	if print == nil || !reflect.DeepEqual(print(), want()) {
		t.Fatal("ACL remark ? did not show help")
	}
	updated, print := (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if print != nil || updated.(shellModel).input.Value() != "remark " {
		t.Fatal("ACL remark Tab changed input or printed output")
	}
}

func TestAccessListTabCompletesExistingNames(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, line := range []string{"configure terminal", "access-list ALPHA", "exit", "access-list BETA", "exit"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	input.SetValue("access-list ")
	input.CursorEnd()
	m := shellModel{session: session, input: input}

	updated, print := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(shellModel)
	expected := tea.Println("NATT(config)*# access-list \n  ALPHA  BETA")
	if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != "access-list " {
		t.Fatal("Tab did not list existing access lists")
	}

	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected = tea.Println("NATT(config)*# access-list ?\n" +
		"% usage: access-list <name>\n" +
		"  access-list  Create or edit a project access list\n" +
		"  ALPHA        Edit this access list\n" +
		"  BETA         Edit this access list")
	if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != "access-list " {
		t.Fatal("? did not show access-list help and existing names")
	}

	m.input.SetValue("access-list a")
	m.input.CursorEnd()
	updated, print = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(shellModel)
	if print != nil || m.input.Value() != "access-list ALPHA " {
		t.Fatal("Tab did not complete the matching access list")
	}
}

func TestAccessListShowContextHelp(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, line := range []string{"configure terminal", "access-list TEAM", "permit project networking"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	input.SetValue("show ")
	input.CursorEnd()
	m := shellModel{session: session, input: input}

	updated, print := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected := tea.Println("NATT(config-acl)*# show ?\n  <cr>")
	if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != "show " {
		t.Fatal("ACL show help did not indicate that show is executable")
	}
	updated, print = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if print != nil || updated.(shellModel).input.Value() != "show " {
		t.Fatal("Tab showed help or changed input after ACL show")
	}
}

func TestProjectArgumentContextHelp(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	if _, err := session.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}

	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	input.SetValue("project ")
	input.CursorEnd()
	m := shellModel{session: session, input: input}

	updated, print := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected := tea.Println("NATT(config)# project ?\n% usage: project <name>\n  project  Create or edit a project")
	if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != "project " || m.input.Position() != len("project ") {
		t.Fatal("project usage help was not printed or input was changed")
	}
	updated, print = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(shellModel)
	if print != nil || m.input.Value() != "project " {
		t.Fatal("Tab showed argument help or changed input without completions")
	}

	for _, line := range []string{"project demo", "exit"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	m.input.Prompt = session.Prompt()
	m.input.SetValue("proj ")
	m.input.CursorEnd()
	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected = tea.Println("NATT(config)*# proj ?\n% usage: project <name>\n  project  Create or edit a project\n  demo     Edit the demo project")
	if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != "proj " {
		t.Fatal("abbreviated project help did not include usage and existing names")
	}

	m.input.SetValue("project TAIL")
	m.input.SetCursor(len("project "))
	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected = tea.Println("NATT(config)*# project ?TAIL\n% usage: project <name>\n  project  Create or edit a project\n  demo     Edit the demo project")
	if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != "project TAIL" || m.input.Position() != len("project ") {
		t.Fatal("usage help did not preserve the suffix and cursor")
	}

	m.input.SetValue("project missing")
	m.input.CursorEnd()
	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	if print != nil || m.input.Value() != "project missing" {
		t.Fatal("unmatched partial project name did not remain silent")
	}
	if _, err := session.Execute("end"); err != nil {
		t.Fatal(err)
	}
	m.input.SetValue("project ")
	m.input.CursorEnd()
	_, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	if print != nil {
		t.Fatal("project usage was shown outside configuration mode")
	}
}

func TestExecutableCommandContextHelp(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	if _, err := session.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	input.SetValue("project new ")
	input.CursorEnd()
	m := shellModel{session: session, input: input}

	updated, print := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(shellModel)
	if print != nil || m.input.Value() != "project new " || session.Prompt() != "NATT(config)# " {
		t.Fatal("Tab showed help or executed the project command")
	}
	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected := tea.Println("NATT(config)# project new ?\n  <cr>")
	if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != "project new " || session.Prompt() != "NATT(config)# " {
		t.Fatal("executable project help did not show <cr> without creating the project")
	}

	input.SetValue("project ")
	input.CursorEnd()
	_, print = (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	expected = tea.Println("NATT(config)# project ?\n% usage: project <name>\n  project  Create or edit a project")
	if print == nil || !reflect.DeepEqual(print(), expected()) {
		t.Fatal("incomplete project command showed <cr>")
	}
}

func TestDescriptionArgumentContextHelp(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, line := range []string{"configure terminal", "project demo"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	input.SetValue("description ")
	input.CursorEnd()
	m := shellModel{session: session, input: input}

	updated, print := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected := tea.Println("NATT(config-project)*# description ?\n  description  Set the description")
	if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != "description " {
		t.Fatal("description help was not shown or input changed")
	}
	updated, print = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(shellModel)
	if print != nil || m.input.Value() != "description " {
		t.Fatal("Tab showed description argument help or changed input")
	}

	m.input.SetValue("desc ")
	m.input.CursorEnd()
	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected = tea.Println("NATT(config-project)*# desc ?\n  description  Set the description")
	if print == nil || !reflect.DeepEqual(print(), expected()) {
		t.Fatal("abbreviated description command did not show help")
	}

	m.input.SetValue("description text ")
	m.input.CursorEnd()
	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected = tea.Println("NATT(config-project)*# description text ?\n  <cr>")
	if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != "description text " {
		t.Fatal("completed description did not show <cr>")
	}

	for _, line := range []string{"exit", "tag demo"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	m.input.Prompt = session.Prompt()
	m.input.SetValue("description ")
	m.input.CursorEnd()
	_, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	expected = tea.Println("NATT(config-tag)*# description ?\n  description  Set the description")
	if print == nil || !reflect.DeepEqual(print(), expected()) {
		t.Fatal("tag description help was not shown")
	}
}

func TestTagContextHelp(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	if _, err := session.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	m := shellModel{session: session, input: input}

	for _, line := range []string{"tag", "tag ", "TAG "} {
		m.input.SetValue(line)
		m.input.CursorEnd()
		updated, print := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
		m = updated.(shellModel)
		usage := ""
		if strings.HasSuffix(line, " ") {
			usage = "\n% usage: tag <name>"
		}
		expected := tea.Println("NATT(config)# " + line + "?" + usage + "\n  tag  Create or edit a tag")
		if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != line || m.input.Position() != len(line) {
			t.Errorf("%q did not show tag help or preserve input", line)
		}
	}

	for _, line := range []string{"tag alpha", "exit"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	m.input.Prompt = session.Prompt()
	m.input.SetValue("tag ")
	m.input.CursorEnd()
	updated, print := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected := tea.Println("NATT(config)*# tag ?\n% usage: tag <name>\n  tag    Create or edit a tag\n  alpha  Edit this tag")
	if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != "tag " {
		t.Fatal("tag help did not include existing tag names")
	}

	updated, print = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(shellModel)
	if print != nil || m.input.Value() != "tag alpha " {
		t.Fatal("tag help changed Tab completion")
	}

	m.input.SetValue("tag new ")
	m.input.CursorEnd()
	_, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	expected = tea.Println("NATT(config)*# tag new ?\n  <cr>")
	if print == nil || !reflect.DeepEqual(print(), expected()) {
		t.Fatal("complete tag command did not show <cr>")
	}
}

func TestProjectAndTagHelpUseSameFormat(t *testing.T) {
	cfg := model.Config{
		Hostname: "NATT",
		Projects: []model.Project{
			{Name: "home", Status: model.ProjectActive},
			{Name: "homelab", Status: model.ProjectActive},
			{Name: "management", Status: model.ProjectActive},
		},
		Tags: []model.Tag{{Name: "household"}, {Name: "networking"}},
	}

	session := interpreter.New(nruntime.New(cfg), "dev")
	if _, err := session.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	m := shellModel{session: session, input: input}
	for _, tc := range []struct {
		line string
		want string
	}{
		{"project ", "NATT(config)# project ?\n% usage: project <name>\n" +
			"  project     Create or edit a project\n" +
			"  home        Edit the home project\n" +
			"  homelab     Edit the homelab project\n" +
			"  management  Edit the management project"},
		{"tag ", "NATT(config)# tag ?\n% usage: tag <name>\n" +
			"  tag         Create or edit a tag\n" +
			"  household   Edit this tag\n" +
			"  networking  Edit this tag"},
	} {
		m.input.SetValue(tc.line)
		m.input.CursorEnd()
		updated, print := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
		m = updated.(shellModel)
		expected := tea.Println(tc.want)
		if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != tc.line {
			t.Errorf("%q did not show the expected help", tc.line)
		}
	}
}

func TestProjectHelpUsesFullNames(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{
		{Name: "home lab", Status: model.ProjectActive},
		{Name: "homelab", Status: model.ProjectActive},
		{Name: "中", Status: model.ProjectActive},
	}
	session := interpreter.New(nruntime.New(cfg), "dev")
	if _, err := session.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}
	want := []interpreter.Completion{
		{Value: "home lab", Description: "Edit the home lab project"},
		{Value: "homelab", Description: "Edit the homelab project"},
	}
	if got := session.CompletionHelp("project ho"); !reflect.DeepEqual(got, want) {
		t.Fatalf("filtered project help = %+v, want %+v", got, want)
	}
	want = []interpreter.Completion{{Value: "中", Description: "Edit the 中 project"}}
	if got := session.CompletionHelp("project 中"); !reflect.DeepEqual(got, want) {
		t.Fatalf("Unicode project help = %+v, want %+v", got, want)
	}
}

func TestCurrentItemShowContextHelp(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, line := range []string{"configure terminal", "project home"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	m := shellModel{session: session, input: input}
	for _, tc := range []struct {
		line, want string
	}{
		{"sh", "NATT(config-project)*# sh?\n  show  Show the current project"},
		{"show ", "NATT(config-project)*# show ?\n  <cr>"},
	} {
		m.input.SetValue(tc.line)
		m.input.CursorEnd()
		updated, print := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
		m = updated.(shellModel)
		if print == nil || !reflect.DeepEqual(print(), tea.Println(tc.want)()) || m.input.Value() != tc.line {
			t.Errorf("context help for %q did not show current-project syntax", tc.line)
		}
	}
}

func TestTaskContextHelpAndCompletion(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, line := range []string{"configure terminal", "project home", "exit", "tag network", "exit", "task new example", "tag network", "exit"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}

	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	input.SetValue("task ")
	input.CursorEnd()
	m := shellModel{session: session, input: input}
	updated, print := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected := tea.Println("NATT(config)*# task ?\n% usage: task <id> | task new <title>\n" +
		"  task  Create or edit a task\n  1     Edit this task\n  new   Create a task")
	if print == nil || !reflect.DeepEqual(print(), expected()) || m.input.Value() != "task " {
		t.Fatal("task help did not show usage and choices")
	}
	if got := session.Complete("task "); !reflect.DeepEqual(got, []string{"1", "new"}) {
		t.Fatalf("task completion: %v", got)
	}
	if got := session.Complete("no task "); !reflect.DeepEqual(got, []string{"1"}) {
		t.Fatalf("task deletion completion: %v", got)
	}
	if _, err := session.Execute("task 1"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"status ", []string{"completed", "in-progress", "pending"}},
		{"priority ", []string{"high", "low", "normal"}},
		{"project ", []string{"default", "home"}},
		{"tag ", []string{"network"}},
		{"no tag ", []string{"network"}},
	} {
		if got := session.Complete(tc.line); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: %v, want %v", tc.line, got, tc.want)
		}
	}
	m.input.Prompt = session.Prompt()
	m.input.SetValue("due ")
	m.input.CursorEnd()
	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected = tea.Println("NATT(config-task)*# due ?\n% usage: due <YYYY-MM-DD>\n  due  Set the due date")
	if print == nil || !reflect.DeepEqual(print(), expected()) {
		t.Fatal("due-date contextual help was not shown")
	}
	m.input.SetValue("completed-date ")
	m.input.CursorEnd()
	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	expected = tea.Println("NATT(config-task)*# completed-date ?\n% usage: completed-date <YYYY-MM-DD>\n  completed-date  Set the completion date")
	if print == nil || !reflect.DeepEqual(print(), expected()) {
		t.Fatal("completion-date contextual help was not shown")
	}
	for _, tc := range []struct {
		input, output string
	}{
		{"url ", "NATT(config-task)*# url ?\n% usage: url <value>\n  url  Set the task URL"},
		{"ticket-id ", "NATT(config-task)*# ticket-id ?\n% usage: ticket-id <value>\n  ticket-id  Set the ticket ID"},
	} {
		m.input.SetValue(tc.input)
		m.input.CursorEnd()
		updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
		m = updated.(shellModel)
		if print == nil || !reflect.DeepEqual(print(), tea.Println(tc.output)()) {
			t.Errorf("context help for %q was not shown", tc.input)
		}
	}
	m.input.SetValue(`url "https://example.com/search`)
	m.input.CursorEnd()
	updated, _ = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = updated.(shellModel)
	if got := m.input.Value(); got != `url "https://example.com/search?` {
		t.Fatalf("question mark not inserted into quoted URL: %q", got)
	}
	if _, err := session.Execute("end"); err != nil {
		t.Fatal(err)
	}
	if got := session.Complete("show task "); !reflect.DeepEqual(got, []string{"1", "status"}) {
		t.Fatalf("show task completion: %v", got)
	}
	if got := session.Complete("show task status "); !reflect.DeepEqual(got, []string{"all", "completed", "in-progress", "mine", "overdue", "pending", "project", "tag", "today", "user", "week"}) {
		t.Fatalf("show task filter choices: %v", got)
	}
	if got := session.Complete("show task status project "); !reflect.DeepEqual(got, []string{"default", "home"}) {
		t.Fatalf("task filter completion: %v", got)
	}
	if got := session.Complete("show task status tag "); !reflect.DeepEqual(got, []string{"network"}) {
		t.Fatalf("tag filter completion: %v", got)
	}
}

func TestWorkModeContextHelpAndCompletion(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, line := range []string{"configure terminal", "project home", "exit", "project other", "exit", "task new first", "project home", "exit", "task new second", "project other", "end"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}

	}
	if got := session.Complete("use project "); !reflect.DeepEqual(got, []string{"default", "home", "other"}) {
		t.Fatalf("use project choices: %v", got)
	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	input.SetValue("use project ")
	input.CursorEnd()
	updated, print := (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	expected := tea.Println("NATT*# use project ?\n" +
		"% usage: use project <name>\n" +
		"  default  Work on unassigned tasks\n" +
		"  <name>   Select a project by name")
	if print == nil || !reflect.DeepEqual(print(), expected()) || updated.(shellModel).input.Value() != "use project " {
		t.Fatal("use-project help did not show concise choices or retain the input")
	}
	if _, err := session.Execute("use project home"); err != nil {
		t.Fatal(err)
	}
	input = textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	input.SetValue("show task ")
	input.CursorEnd()
	updated, print = (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	expected = tea.Println("NATT(project-home)*# show task ?\n" +
		"  status  Show tasks by status\n" +
		"  <id>    Show task details by ID")
	if print == nil || !reflect.DeepEqual(print(), expected()) || updated.(shellModel).input.Value() != "show task " {
		t.Fatal("work-mode show task help did not list the current project's tasks")
	}
	input.SetValue("show ")
	input.CursorEnd()
	updated, print = (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	expected = tea.Println("NATT(project-home)*# show ?\n" +
		"  task  Show task status or details in this project\n" +
		"  <cr>")
	if print == nil || !reflect.DeepEqual(print(), expected()) || updated.(shellModel).input.Value() != "show " {
		t.Fatal("work-mode show help did not show the task command")
	}
	input.SetValue("show task status ")
	input.CursorEnd()
	updated, print = (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	expected = tea.Println("NATT(project-home)*# show task status ?\n" +
		"  all          Show all tasks\n" +
		"  completed    Show completed tasks\n" +
		"  in-progress  Show tasks in progress\n" +
		"  mine         Show tasks you own or are assigned\n" +
		"  overdue      Show open tasks past their due date\n" +
		"  pending      Show pending tasks\n" +
		"  project      Filter tasks by project\n" +
		"  tag          Filter tasks by tag\n" +
		"  today        Show open tasks due today\n" +
		"  user         Filter tasks by owner or assignee\n" +
		"  week         Show open tasks due in the next 7 days\n" +
		"  <cr>")
	if print == nil || !reflect.DeepEqual(print(), expected()) || updated.(shellModel).input.Value() != "show task status " {
		t.Fatal("work-mode show task status help did not show filters and <cr>")
	}
	input.SetValue("task ")
	input.CursorEnd()
	updated, print = (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	expected = tea.Println("NATT(project-home)*# task ?\n% usage: task <id> | task add <title>\n" +
		"  task  Create or edit a task in this project\n  1     Edit this task\n  add   Create a task in this project")
	if print == nil || !reflect.DeepEqual(print(), expected()) || updated.(shellModel).input.Value() != "task " {
		t.Fatal("work-mode task help did not restrict choices to the selected project")
	}
	input.SetValue("task add ")
	input.CursorEnd()
	updated, print = (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	expected = tea.Println("NATT(project-home)*# task add ?\n% usage: task add <title>")
	if print == nil || !reflect.DeepEqual(print(), expected()) || updated.(shellModel).input.Value() != "task add " {
		t.Fatal("work-mode task add help did not show title usage")
	}
}

func TestInlineTaskTagContextHelp(t *testing.T) {
	session := interpreter.New(nruntime.New(model.Default()), "dev")
	for _, line := range []string{"configure terminal", "tag alpha", "exit", "tag beta", "exit", "task new example"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatal(err)
		}
	}
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	input.SetValue("tag alpha b")
	input.CursorEnd()
	updated, print := (shellModel{session: session, input: input}).Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m := updated.(shellModel)
	if print != nil || m.input.Value() != "tag alpha beta " {
		t.Fatalf("inline completion = %q", m.input.Value())
	}
	updated, print = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	expected := tea.Println("NATT(config-task)*# tag alpha beta ?\n" +
		"  alpha  Add this tag\n" +
		"  beta   Add this tag\n" +
		"  <cr>")
	if print == nil || !reflect.DeepEqual(print(), expected()) || updated.(shellModel).input.Value() != "tag alpha beta " {
		t.Fatal("inline tag help did not show choices and <cr>")
	}
}
