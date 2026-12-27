package cmd

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func TestRunInputConfiguration(t *testing.T) {
	body := "!\nversion imported\nhostname LAB\n!\nproject home\n description \"Nätverk\"\n status active\n!\nend\n"
	crlfBody := strings.ReplaceAll(body, "\n", "\r\n")
	for _, tc := range []struct {
		name  string
		input string
	}{
		{"saved body", body},
		{"displayed output", fmt.Sprintf("Building configuration...\nCurrent configuration : %d bytes\n%s", len(body), body)},
		{"CRLF displayed output", fmt.Sprintf("Building configuration...\r\nCurrent configuration : %d bytes\r\n%s", len(crlfBody), crlfBody)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			startup := model.Default()
			startup.Version = "last-saved"
			r := nruntime.New(startup)
			s := interpreter.New(r, "current")
			var output, errors bytes.Buffer
			if err := runInput(s, strings.NewReader(tc.input), &output, &errors); err != nil {
				t.Fatal(err)
			}
			cfg := r.Running()
			if cfg.Hostname != "LAB" || cfg.Version != "last-saved" || len(cfg.Projects) != 1 || cfg.Projects[0].Description != "Nätverk" || !r.Dirty() {
				t.Fatalf("configuration not applied correctly: %#v", cfg)
			}
			if !reflect.DeepEqual(r.Startup(), startup) || output.Len() != 0 || errors.Len() != 0 {
				t.Fatalf("import altered startup or produced output: %q %q", output.String(), errors.String())
			}
		})
	}
}

func TestRunInputRejectsInvalidConfigurationWithoutChanges(t *testing.T) {
	for _, input := range []string{
		"version v1\nhostname CHANGED\nproject home\nstatus invalid\n!\nend\n",
		"Building configuration...\nCurrent configuration : 1 bytes\n!\nversion v1\nhostname CHANGED\n!\nend\n",
		"version v1\nhostname CHANGED\nnext-task-id 2\n!\ntask 1 example\n priority invalid\n!\nend\n",
	} {
		startup := model.Default()
		r := nruntime.New(startup)
		s := interpreter.New(r, "v1")
		var output, errors bytes.Buffer
		if err := runInput(s, strings.NewReader(input), &output, &errors); err == nil || !reflect.DeepEqual(r.Running(), startup) || r.Dirty() {
			t.Fatalf("invalid input changed running configuration: %q, %v", input, err)
		}
	}
}

func TestRunInputCommandScript(t *testing.T) {
	r := nruntime.New(model.Default())
	s := interpreter.New(r, "v1")
	var output, errors bytes.Buffer
	script := "! comment\nshow version\nconfigure terminal\nproject home\nend\nshow projects\n"
	if err := runInput(s, strings.NewReader(script), &output, &errors); err != nil || !strings.Contains(output.String(), "NATT Software, Version v1\n") || !strings.Contains(output.String(), "home") || errors.Len() != 0 {
		t.Fatalf("command script: %v, output %q, errors %q", err, output.String(), errors.String())
	}
}

func TestRunInputRejectsTaskDeletionWithoutConfirmation(t *testing.T) {
	r := nruntime.New(model.Default())
	s := interpreter.New(r, "v1")
	var output, errors bytes.Buffer
	script := "configure terminal\ntask new example\nexit\nno task 1\nend\n"
	err := runInput(s, strings.NewReader(script), &output, &errors)
	if err == nil || !strings.Contains(errors.String(), "task deletion requires interactive confirmation") || len(r.Running().Tasks) != 1 {
		t.Fatalf("noninteractive deletion was not safely rejected: %v, %q, %#v", err, errors.String(), r.Running().Tasks)
	}
}

func TestImportedConfigurationPreservesSavedTaskIDCounter(t *testing.T) {
	startup := model.Default()
	startup.Version = "v1"
	startup.NextTaskID = 8
	r := nruntime.New(startup)
	s := interpreter.New(r, "v2")
	var output, errors bytes.Buffer
	body := "version old\nhostname NATT\nnext-task-id 3\n!\ntask 1 \"Imported\"\n status pending\n priority normal\n!\nend\n"
	if err := runInput(s, strings.NewReader(body), &output, &errors); err != nil {
		t.Fatal(err)
	}
	if r.Running().NextTaskID != 8 {
		t.Fatalf("import lowered the saved task ID counter: %d", r.Running().NextTaskID)
	}
	if _, err := s.Execute("configure terminal"); err != nil {
		t.Fatal(err)
	}
	result, err := s.Execute("task new next")
	if err != nil || result.Output != "Created task 8.\n" {
		t.Fatalf("task ID after import: %#v, %v", result, err)
	}
}
