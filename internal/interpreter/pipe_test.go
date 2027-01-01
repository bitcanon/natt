package interpreter

import (
	"reflect"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func TestShowOutputFilters(t *testing.T) {
	s := New(nruntime.New(model.Default()), "v1")
	execute(t, s, "configure terminal", "project Alpha", "exit", "project Beta", "exit", "end")
	for _, tc := range []struct {
		command, has, lacks string
	}{
		{"show project status | include alpha", "Alpha", "Beta"},
		{"show project status | exclude alpha", "Beta", "Alpha"},
		{"show project status | begin beta", "Beta", "Alpha"},
		{"show project status | i alpha", "Alpha", "Beta"},
	} {
		result, err := s.Execute(tc.command)
		if err != nil {
			t.Fatalf("%q: %v", tc.command, err)
		}
		if !strings.Contains(result.Output, tc.has) || strings.Contains(result.Output, tc.lacks) {
			t.Fatalf("%q: %q", tc.command, result.Output)
		}
	}
	if _, err := s.Execute("show status |"); err == nil {
		t.Fatal("expected usage error")
	}
	for _, line := range []string{"show status | find beta", "show status | f beta"} {
		if _, err := s.Execute(line); err == nil {
			t.Errorf("%q accepted removed find alias", line)
		}
	}
}

func TestPipeCompletion(t *testing.T) {
	s := New(nruntime.New(model.Default()), "v1")
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"show running-config |", []string{"begin", "exclude", "include"}},
		{"show running-config | ", []string{"begin", "exclude", "include"}},
		{"show running-config|inc", []string{"include"}},
		{"show running-config | e", []string{"exclude"}},
		{"show running-config | B", []string{"begin"}},
		{`show project "Alpha|Beta" | inc`, []string{"include"}},
		{"show running-config | find", nil},
		{"show running-config | include ", nil},
		{"show running-config | include e", nil},
		{"show running-config | include one|two", nil},
		{"| inc", nil},
	} {
		if got := s.Complete(tc.line); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %v, want %v", tc.line, got, tc.want)
		}
	}
	if got := pipeIndex(`show project "Alpha|Beta"`); got != -1 {
		t.Fatalf("quoted pipe recognized as filter: %d", got)
	}
	if got := s.ContextHelp("show running-config | inc"); !reflect.DeepEqual(got, []Completion{{"include", "Include matching lines"}}) {
		t.Fatalf("filter help = %v", got)
	}
	execute(t, s, "configure terminal")
	if got := s.Complete("do show running-config | inc"); !reflect.DeepEqual(got, []string{"include"}) {
		t.Fatalf("do show completion = %v", got)
	}
	execute(t, s, "notify", "smtp", "port 465", "end")
	result, err := s.Execute("show running-config | inc port")
	if err != nil || !strings.Contains(result.Output, "port 465") || strings.Contains(result.Output, "hostname") {
		t.Fatalf("running-config filter = %q, %v", result.Output, err)
	}
}
