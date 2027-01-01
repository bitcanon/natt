package interpreter

import (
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
		{"show project status | find beta", "Beta", "Alpha"},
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
}
