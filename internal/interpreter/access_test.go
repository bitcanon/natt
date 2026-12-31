package interpreter

import (
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func accessRuntime(t *testing.T) *nruntime.Runtime {
	t.Helper()
	r := nruntime.New(model.Default())
	execute(t, New(r, "v1"), "configure terminal",
		"project web", "exit", "project homelab", "exit", "project secret", "exit",
		"access-list TEAM", "remark Web team",
		"permit project web", "20 permit project homelab read-only", "30 deny project secret", "40 permit project any read-only", "exit",
		"user admin", "privilege admin", "exit",
		"user anna", "privilege user", "access-group TEAM", "exit",
		"user bob", "privilege user", "exit", "end")
	return r
}

func TestAccessListDecisions(t *testing.T) {
	r := accessRuntime(t)
	anna := remoteSession(t, r, "anna")
	execute(t, anna, "use project web", "task add A", "end")
	if _, err := anna.Execute("use project secret"); err == nil {
		t.Fatal("denied project was accessible")
	}
	execute(t, anna, "use project homelab")
	if _, err := anna.Execute("task add B"); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("expected read-only error, got %v", err)
	}
	out, err := remoteSession(t, r, "anna").Execute("show project status")
	if err != nil || strings.Contains(out.Output, "secret") || !strings.Contains(out.Output, "homelab") {
		t.Fatalf("unexpected visibility: %q, %v", out.Output, err)
	}
}

func TestAccessDefaultDenyAndDefaultProject(t *testing.T) {
	r := accessRuntime(t)
	bob := remoteSession(t, r, "bob")
	if _, err := bob.Execute("use project web"); err == nil {
		t.Fatal("user without access-group reached a project")
	}
	execute(t, bob, "use project default", "task add C")
}

func TestAccessListConfigRules(t *testing.T) {
	r := accessRuntime(t)
	admin := New(r, "v1")
	execute(t, admin, "configure terminal")
	if _, err := admin.Execute("no access-list TEAM"); err == nil || !strings.Contains(err.Error(), "anna") {
		t.Fatalf("expected in-use error, got %v", err)
	}
	execute(t, admin, "user anna")
	if _, err := admin.Execute("access-group MISSING"); err == nil {
		t.Fatal("unknown access list accepted")
	}
	execute(t, admin, "exit", "rename project web site")
	if got := r.Running().AccessLists[0].Entries[0].Project; got != "site" {
		t.Fatalf("rename did not update entry: %q", got)
	}
	running := r.Running()
	running.Version = "v1"
	cfg, err := ParseConfig(strings.NewReader(Format(running)))
	if err != nil || len(cfg.AccessLists) != 1 || len(cfg.Users[0].AccessGroups)+len(cfg.Users[1].AccessGroups) != 1 {
		t.Fatalf("round trip failed: %+v, %v", cfg, err)
	}
}
