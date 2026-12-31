package interpreter

import (
	"reflect"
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

func TestProjectAccessSummaries(t *testing.T) {
	r := accessRuntime(t)
	setup := New(r, "v1")
	execute(t, setup, "conf t", "project garden", "exit", "access-list BACKUP", "deny project web", "exit",
		"user anna", "access-group BACKUP", "exit",
		"user viewer", "privilege read-only", "access-group TEAM", "exit",
		"user all", "privilege user", "end")
	s := New(r, "v1")
	before, prompt := r.Running(), s.Prompt()

	bob, err := s.Execute("show access-list check BOB")
	wantBob := "User: bob\n" +
		"PROJECT ACCESS     SOURCE\n" +
		"------- ---------- ---------------\n" +
		"default read/write default project\n" +
		"\nTotal: 1 projects\n"
	if err != nil || bob.Output != wantBob || !bob.PageOutput {
		t.Fatalf("bob summary = %q, %v", bob.Output, err)
	}

	anna, err := s.Execute("show access-list check anna")
	if err != nil || !strings.Contains(anna.Output, "default read/write default project") ||
		!strings.Contains(anna.Output, "garden  read-only  TEAM, sequence 40") ||
		!strings.Contains(anna.Output, "homelab read-only  TEAM, sequence 20") ||
		!strings.Contains(anna.Output, "web     read/write TEAM, sequence 10") ||
		strings.Contains(anna.Output, "secret") || strings.Contains(anna.Output, "BACKUP") {
		t.Fatalf("anna summary = %q, %v", anna.Output, err)
	}

	viewer, err := s.Execute("show access-list check viewer")
	if err != nil || !strings.Contains(viewer.Output, "default read-only  default project (account read-only)") ||
		!strings.Contains(viewer.Output, "garden  read-only  TEAM, sequence 40") ||
		!strings.Contains(viewer.Output, "homelab read-only  TEAM, sequence 20") ||
		!strings.Contains(viewer.Output, "web     read-only  TEAM, sequence 10 (account read-only)") ||
		strings.Contains(viewer.Output, "read/write") || strings.Contains(viewer.Output, "secret") {
		t.Fatalf("viewer summary = %q, %v", viewer.Output, err)
	}

	admin, err := s.Execute("show access-list check admin")
	if err != nil || !strings.Contains(admin.Output, "secret  read/write administrator") ||
		!strings.Contains(admin.Output, "default read/write administrator") {
		t.Fatalf("admin summary = %q, %v", admin.Output, err)
	}
	all, err := s.Execute("show access-list check")
	if err != nil || !all.PageOutput || strings.Count(all.Output, "User: ") != 5 {
		t.Fatalf("all users summary = %q, %v", all.Output, err)
	}
	for _, name := range []string{"admin", "all", "anna", "bob", "viewer"} {
		if !strings.Contains(all.Output, "User: "+name+"\n") {
			t.Errorf("all-user summary missing %s", name)
		}
	}
	namedAll, err := s.Execute("show access-list check all")
	if err != nil || !strings.HasPrefix(namedAll.Output, "User: all\n") || strings.Count(namedAll.Output, "User: ") != 1 {
		t.Fatalf("user named all = %q, %v", namedAll.Output, err)
	}
	for _, line := range []string{"show access-list check ", "show access-list check anna "} {
		if !s.CanExecute(line) {
			t.Errorf("%q should be executable", line)
		}
	}
	execute(t, s, "conf t")
	if got, err := s.Execute("do show access-list check anna"); err != nil || got.Output != anna.Output || !got.PageOutput {
		t.Fatalf("do show summary = %q, %v", got.Output, err)
	}
	execute(t, s, "end")
	if !reflect.DeepEqual(before, r.Running()) || prompt != s.Prompt() {
		t.Fatal("access summaries or previews changed state")
	}
}

func TestProjectAccessSummaryErrorsAndPermissions(t *testing.T) {
	empty := New(nruntime.New(model.Default()), "v1")
	if result, err := empty.Execute("show access-list check"); err != nil || result.Output != "No users configured.\n" {
		t.Fatalf("empty summary = %q, %v", result.Output, err)
	}
	r := accessRuntime(t)
	admin := New(r, "v1")
	for _, line := range []string{
		"show access-list check missing",
		"show access-list check anna project",
		"show access-list check anna invalid web",
		"show access-list check anna project web extra",
		`show access-list check "unterminated`,
	} {
		if _, err := admin.Execute(line); err == nil || admin.CanExecute(line+" ") {
			t.Errorf("%q was accepted", line)
		}
	}

	detail, err := admin.Execute("show access-list check anna project secret")
	if err != nil || detail.Output != "deny (access list TEAM, sequence 30)\n" {
		t.Fatalf("single-project check changed: %q, %v", detail.Output, err)
	}
	for _, name := range []string{"anna", "bob"} {
		user := remoteSession(t, r, name)
		for _, line := range []string{"show access-list check", "show access-list check anna", "do show access-list check"} {
			if _, err := user.Execute(line); err == nil || user.CanExecute(line+" ") {
				t.Errorf("%s could use %q", name, line)
			}
		}
	}
}

func TestProjectAccessSummaryColorSpans(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "café space", Status: model.ProjectActive}}
	cfg.Users = []model.User{
		{Name: "alice", Privilege: model.PrivilegeUser, AccessGroups: []string{"TEAM"}},
		{Name: "admin", Privilege: model.PrivilegeAdmin},
	}
	cfg.AccessLists = []model.AccessList{{
		Name: "TEAM", Entries: []model.AccessEntry{{Seq: 10, Permit: true, Project: model.AnyProject}},
	}}
	s := New(nruntime.New(cfg), "v1")
	result, err := s.Execute("show access-list check")
	if err != nil {
		t.Fatal(err)
	}
	found, previous := 0, 0
	for _, span := range result.Spans {
		if span.Start < previous || span.Start >= span.End || span.End > len(result.Output) {
			t.Fatalf("invalid or overlapping span: %+v", span)
		}
		if span.Role == model.RoleProjectName && result.Output[span.Start:span.End] == "café space" {
			found++
		}
		previous = span.End
	}
	if found != 2 || strings.Contains(result.Output, "\x1b") {
		t.Fatalf("summary spans did not cover both Unicode project names: %+v", result.Spans)
	}
}

func TestProjectDetailsShowAuthorizedUsers(t *testing.T) {
	r := accessRuntime(t)
	setup := New(r, "v1")
	execute(t, setup, "conf t", "user viewer", "privilege read-only", "access-group TEAM", "exit",
		"access-list BLOCK", "deny project web", "exit",
		"user denied", "privilege user", "access-group BLOCK", "end")
	s := New(r, "v1")
	before := r.Running()
	want := "Users:       admin (read/write), anna (read/write), viewer (read-only)\n"
	result, err := s.Execute("show project web")
	if err != nil || !strings.Contains(result.Output, want) {
		t.Fatalf("project users = %q, %v", result.Output, err)
	}
	if strings.Contains(result.Output, "bob") || strings.Contains(result.Output, "denied") {
		t.Fatalf("project showed users without access: %q", result.Output)
	}
	limited, err := s.Execute("show project homelab")
	if err != nil || !strings.Contains(limited.Output, "anna (read-only)") ||
		!strings.Contains(limited.Output, "viewer (read-only)") {
		t.Fatalf("ACL-limited project users = %q, %v", limited.Output, err)
	}
	denied, err := s.Execute("show project secret")
	if err != nil || !strings.Contains(denied.Output, "Users:       admin (read/write)\n") {
		t.Fatalf("denied project users = %q, %v", denied.Output, err)
	}
	userSpans := map[string]string{}
	userStart := strings.Index(result.Output, "Users:")
	for _, span := range result.Spans {
		if span.Start >= userStart {
			userSpans[result.Output[span.Start:span.End]] = span.Role
		}
	}
	for text, role := range map[string]string{
		"Users:": model.RoleShowFieldName, "admin": model.RoleShowClientUser,
		"read/write": model.RoleMessageSuccess, "read-only": model.RoleMessageWarning,
	} {
		if userSpans[text] != role {
			t.Errorf("user span %q = %q, want %q", text, userSpans[text], role)
		}
	}
	execute(t, s, "conf t", "project web")
	current, err := s.Execute("show")
	if err != nil || !strings.Contains(current.Output, want) {
		t.Fatalf("current project users = %q, %v", current.Output, err)
	}
	execute(t, s, "end", "use project web")
	work, err := s.Execute("show")
	if err != nil || !strings.Contains(work.Output, want) {
		t.Fatalf("work project users = %q, %v", work.Output, err)
	}
	execute(t, s, "end", "use project default")
	def, err := s.Execute("show")
	if err != nil || !strings.Contains(def.Output, "bob (read/write)") ||
		!strings.Contains(def.Output, "denied (read/write)") || !strings.Contains(def.Output, "viewer (read-only)") {
		t.Fatalf("default project users = %q, %v", def.Output, err)
	}
	if !reflect.DeepEqual(before, r.Running()) {
		t.Fatal("showing project users changed configuration")
	}
}

func TestProjectDetailsShowMembersToAllUsers(t *testing.T) {
	r := accessRuntime(t)
	execute(t, New(r, "v1"), "conf t", "user viewer", "privilege read-only", "access-group TEAM", "end")
	for _, name := range []string{"anna", "viewer", "admin"} {
		s := remoteSession(t, r, name)
		result, err := s.Execute("show project web")
		want := "Users:       admin, anna, viewer\n"
		if name == "admin" {
			want = "Users:       admin (read/write), anna (read/write), viewer (read-only)\n"
		}
		if err != nil || !strings.Contains(result.Output, want) ||
			strings.Contains(result.Output, "bob") ||
			name != "admin" && (strings.Contains(result.Output, "read-only") || strings.Contains(result.Output, "read/write")) {
			t.Fatalf("%s project details = %q, %v", name, result.Output, err)
		}
		if name == "anna" {
			execute(t, s, "use project web")
			result, err = s.Execute("show")
			if err != nil || !strings.Contains(result.Output, want) {
				t.Fatalf("non-admin work project details = %q, %v", result.Output, err)
			}
			execute(t, s, "end", "use project default")
			result, err = s.Execute("show")
			if err != nil || !strings.Contains(result.Output, "Users:       admin, anna, bob, viewer\n") {
				t.Fatalf("default project members = %q, %v", result.Output, err)
			}
		}
	}
}

func TestProjectPropertiesRespectAccess(t *testing.T) {
	r := accessRuntime(t)
	if err := r.Update(func(cfg *model.Config) error {
		cfg.Tasks = []model.Task{
			{ID: 1, Title: "web task", Project: "web", Status: model.TaskCompleted, Priority: model.PriorityNormal},
			{ID: 2, Title: "secret task", Project: "secret", Status: model.TaskPending, Priority: model.PriorityNormal},
		}
		cfg.NextTaskID = 3
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s := remoteSession(t, r, "anna")
	result, err := s.Execute("show project web")
	if err != nil || !strings.Contains(result.Output, "100%") || !strings.Contains(result.Output, "web task") ||
		strings.Contains(result.Output, "secret task") || !strings.Contains(result.Output, "Users:       admin, anna\n") {
		t.Fatalf("accessible project: %q, %v", result.Output, err)
	}
	if _, err := s.Execute("show project secret"); err == nil {
		t.Fatal("inaccessible project details were visible")
	}
	execute(t, s, "use project web")
	for _, line := range []string{"owner anna", "priority high", "due 2028-01-01", "url https://example.com", "no owner"} {
		if _, err := s.Execute(line); err == nil {
			t.Errorf("non-admin could execute %q", line)
		}
	}
}
