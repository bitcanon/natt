package interpreter

import (
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func TestCommandAvailability(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{
		{Name: "user", Privilege: model.PrivilegeUser},
		{Name: "viewer", Privilege: model.PrivilegeReadOnly},
	}
	r := nruntime.New(cfg)
	for _, tc := range []struct {
		name, user, selected string
		mode                 mode
		loading              bool
		want                 string
	}{
		{"admin exec", "", "", execMode, false, "chat configure copy delete dir end exit export import mind more notify quit reload show use write"},
		{"admin mind", "", "", mindMode, false, "capture chat checkin defer do done dump end exit focus inbox next process recovery today worries"},
		{"admin config", "", "", configMode, false, "access-list chat color do end exit hostname infobar logging no notify project rename ssh tag task theme user"},
		{"admin project", "", "", projectMode, false, "chat color description do due end exit no owner priority show status url"},
		{"admin tag", "", "", tagMode, false, "chat description do end exit no show"},
		{"admin user-mode", "", "", userMode, false, "access-group chat do email end exit infobar no notify password privilege show ssh-key theme"},
		{"admin acl", "", "", aclMode, false, "chat deny do end exit no permit remark show"},
		{"admin notify", "", "", notifyMode, false, "chat do enable end exit no smtp time timezone"},
		{"admin smtp", "", "", smtpMode, false, "chat do enable end exit from from-name host no port security username"},
		{"admin task", "", "", taskMode, false, "assign chat completed-date do due end exit no notes owner priority project show status tag ticket-id title url"},
		{"admin work project", "", "home", workProjectMode, false, "chat color description do due end exit no owner priority show status task url"},
		{"admin work task", "", "", workTaskMode, false, "assign chat completed-date do due end exit no notes owner priority project show status tag ticket-id title url"},
		{"admin loading config", "", "", configMode, true, "access-list end exit hostname infobar logging no notify project rename ssh tag task theme user"},
		{"admin loading project", "", "", projectMode, true, "color description due end exit no owner priority status url"},
		{"admin loading acl", "", "", aclMode, true, "deny end exit no permit remark"},
		{"admin loading notify", "", "", notifyMode, true, "enable end exit no smtp time timezone"},
		{"admin loading smtp", "", "", smtpMode, true, "enable end exit from from-name host no port security username"},
		{"admin default project", "", "default", workProjectMode, false, "chat do end exit show task"},
		{"user exec", "user", "", execMode, false, "chat configure end exit mind notify quit show use"},
		{"user config", "user", "", configMode, false, "chat do end exit infobar no task user"},
		{"user task", "user", "", taskMode, false, "assign chat completed-date do due end exit no notes priority project show status tag ticket-id title url"},
		{"user user-mode", "user", "", userMode, false, "chat do end exit no show theme"},
		{"viewer exec", "viewer", "", execMode, false, "chat exit mind notify quit show"},
		{"viewer config", "viewer", "", configMode, false, "chat exit quit show"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New(r, "v1")
			s.mode, s.name, s.loading = tc.mode, tc.selected, tc.loading
			if tc.user != "" {
				if err := s.SetRemoteUser(tc.user); err != nil {
					t.Fatal(err)
				}
			}
			got := s.keywords()
			sort.Strings(got)
			if want := strings.Fields(tc.want); !reflect.DeepEqual(got, want) {
				t.Fatalf("commands = %v, want %v", got, want)
			}
		})
	}
}

func TestACLGrammarPreviewMatchesExecution(t *testing.T) {
	for _, tc := range []struct {
		setup []string
		line  string
		valid bool
	}{
		{[]string{"conf t"}, "access-list NEW", true},
		{[]string{"conf t"}, `access-list "bad name"`, false},
		{[]string{"conf t", "user bob"}, "access-group TEAM", true},
		{[]string{"conf t", "user bob"}, "access-group missing", false},
		{[]string{"conf t", "access-list TEAM"}, "remark example", true},
		{[]string{"conf t", "access-list TEAM"}, "remark", false},
		{[]string{"conf t", "access-list TEAM"}, "permit project web", true},
		{[]string{"conf t", "access-list TEAM"}, "10 permit project web", false},
		{[]string{"conf t", "access-list TEAM"}, "15 deny project web read-only", false},
		{[]string{"conf t", "access-list TEAM"}, "15 permit project default", false},
		{[]string{"conf t", "access-list TEAM"}, "15 permit project web read-only", true},
	} {
		t.Run(tc.line, func(t *testing.T) {
			r := accessRuntime(t)
			s := New(r, "v1")
			execute(t, s, tc.setup...)
			before, prompt := r.Running(), s.Prompt()
			if got := s.CanExecute(tc.line); got != tc.valid {
				t.Fatalf("preview = %v, want %v", got, tc.valid)
			}
			if !reflect.DeepEqual(before, r.Running()) || prompt != s.Prompt() {
				t.Fatal("preview changed the configuration or session")
			}
			_, err := s.Execute(tc.line)
			if (err == nil) != tc.valid {
				t.Fatalf("execution: %v, want success %v", err, tc.valid)
			}
		})
	}
}

func TestConfiguredGrammarPreviewMatchesExecution(t *testing.T) {
	for _, tc := range []struct {
		setup []string
		line  string
		valid bool
	}{
		{[]string{"conf t"}, `project "home lab"`, true},
		{[]string{"conf t"}, "project default", false},
		{[]string{"conf t"}, "hostname invalid!", false},
		{[]string{"conf t", "project web"}, "status archived", true},
		{[]string{"conf t", "project web"}, "status unknown", false},
		{[]string{"conf t", "project web"}, "priority high", true},
		{[]string{"conf t", "project web"}, "priority urgent", false},
		{[]string{"conf t", "project web"}, "due 2025-02-29", false},
		{[]string{"conf t", "project web"}, "url https://example.com", true},
		{[]string{"conf t", "project web"}, "owner missing", false},
		{[]string{"conf t", "task new example"}, `title "new title"`, true},
		{[]string{"conf t", "task new example"}, `title "unterminated`, false},
		{[]string{"conf t", "task new example"}, "due 2025-02-29", false},
		{[]string{"conf t", "task new example"}, "priority high", true},
		{[]string{"conf t", "task new example"}, "assign missing", false},
		{[]string{"conf t", "user bob"}, "privilege user", true},
		{[]string{"conf t", "user bob"}, "ssh-key invalid", false},
	} {
		t.Run(tc.line, func(t *testing.T) {
			r := nruntime.New(model.Default())
			s := New(r, "v1")
			execute(t, s, tc.setup...)
			before, prompt := r.Running(), s.Prompt()
			if got := s.CanExecute(tc.line); got != tc.valid {
				t.Fatalf("preview = %v, want %v", got, tc.valid)
			}
			if !reflect.DeepEqual(before, r.Running()) || prompt != s.Prompt() {
				t.Fatal("preview changed the configuration or session")
			}
			_, err := s.Execute(tc.line)
			if (err == nil) != tc.valid {
				t.Fatalf("execution: %v, want success %v", err, tc.valid)
			}
		})
	}
}

func TestConfiguredGrammarCompletionByMode(t *testing.T) {
	s := New(nruntime.New(model.Default()), "v1")
	execute(t, s, "conf t", "project home", "exit", "tag urgent", "exit")
	if got := s.CompletionHelp("project "); !reflect.DeepEqual(got, []Completion{{"home", "Edit the home project"}}) {
		t.Fatalf("configuration project completion = %v", got)
	}
	execute(t, s, "task new example")
	if got := s.CompletionHelp("project "); !reflect.DeepEqual(got, []Completion{
		{"default", taskDefaultProjectDescription}, {"home", taskProjectDescription},
	}) {
		t.Fatalf("task project completion = %v", got)
	}
	if got := s.Complete("tag urgent "); !reflect.DeepEqual(got, []string{"urgent"}) {
		t.Fatalf("repeated tag completion = %v", got)
	}
	if got := s.CompletionUsage("tag "); got != usageTaskTags {
		t.Fatalf("tag usage = %q", got)
	}
	if got := s.CompletionUsage("title "); got != "" {
		t.Fatalf("title usage changed: %q", got)
	}
}

func TestShowAdditionalCurrentItems(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{
		{Name: "status", Status: model.ProjectActive},
		{Name: "networking", Status: model.ProjectActive},
	}
	cfg.Tags = []model.Tag{{Name: "summary", Description: "selected tag"}}
	cfg.Users = []model.User{{Name: "alice", Privilege: model.PrivilegeUser, PasswordHash: "example-hash", SSHKeys: []string{"example-key"}}}
	for _, tc := range []struct {
		name        string
		setup       []string
		want        string
		description string
	}{
		{"project named status", []string{"conf t", "project status"}, "Project: status\n", "Show the current project"},
		{"tag named summary", []string{"conf t", "tag summary"}, "Tag: summary\n\nDescription: selected tag\n", "Show the current tag"},
		{"user", []string{"conf t", "user alice"}, "user alice\n", "Show the current user"},
		{"access list named check", []string{"conf t", "access-list check", "remark selected list", "permit project networking"}, "Access list check\n    remark selected list\n    10 permit project networking\n    implicit deny project any\n", "Show the current access list"},
		{"work project", []string{"use project status"}, "Project: status\n", "Show the current project or its tasks"},
		{"default work project", []string{"use project default"}, "Project: default\n", "Show the current project or its tasks"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := nruntime.New(cfg)
			s := New(r, "v1")
			execute(t, s, tc.setup...)
			before, startup, prompt := r.Running(), r.Startup(), s.Prompt()
			result, err := s.Execute("show")
			if err != nil || !strings.Contains(result.Output, tc.want) || !result.PageOutput {
				t.Fatalf("show = %q, %v", result.Output, err)
			}
			if !s.CanExecute("show ") {
				t.Fatal("show was not offered as executable")
			}
			if s.mode != workProjectMode && (s.CanExecute("show extra ") || len(s.Complete("show ")) != 0) {
				t.Fatal("current-item show accepted arguments or offered completions")
			}
			found := false
			for _, choice := range s.CompletionHelp("") {
				if choice.Value == "show" && choice.Description == tc.description {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing show description %q", tc.description)
			}
			if !reflect.DeepEqual(before, r.Running()) || !reflect.DeepEqual(startup, r.Startup()) || s.Prompt() != prompt {
				t.Fatal("show or its preview changed state")
			}
		})
	}
}

func TestShowCurrentUserRedactsCredentials(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "alice", Privilege: model.PrivilegeUser, PasswordHash: "example-hash", SSHKeys: []string{"example-key"}}}
	r := nruntime.New(cfg)
	s := New(r, "v1")
	if err := s.SetRemoteUser("alice"); err != nil {
		t.Fatal(err)
	}
	execute(t, s, "conf t", "user alice")
	before := r.Running()
	result, err := s.Execute("show")
	if err != nil || !strings.Contains(result.Output, "password encrypted <redacted>") ||
		!strings.Contains(result.Output, `ssh-key "<redacted>"`) ||
		strings.Contains(result.Output, "example-hash") || strings.Contains(result.Output, "example-key") {
		t.Fatalf("show user exposed credentials or lost redaction: %q, %v", result.Output, err)
	}
	if !reflect.DeepEqual(before, r.Running()) {
		t.Fatal("show user changed credentials")
	}
}

func TestShowCurrentACLAfterPrivilegeRevocation(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "admin", Privilege: model.PrivilegeAdmin}}
	r := nruntime.New(cfg)
	s := New(r, "v1")
	if err := s.SetRemoteUser("admin"); err != nil {
		t.Fatal(err)
	}
	execute(t, s, "conf t", "access-list TEAM")
	if err := r.Update(func(cfg *model.Config) error {
		cfg.Users[0].Privilege = model.PrivilegeReadOnly
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Execute("show"); err == nil || s.CanExecute("show ") {
		t.Fatal("show exposed the access list after privilege revocation")
	}
}

func TestShowWorkProjectAfterAccessRevocation(t *testing.T) {
	r := accessRuntime(t)
	s := remoteSession(t, r, "anna")
	execute(t, s, "use project web")
	if err := r.Update(func(cfg *model.Config) error {
		for i := range cfg.Users {
			if cfg.Users[i].Name == "anna" {
				cfg.Users[i].AccessGroups = nil
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Execute("show"); err == nil || s.CanExecute("show ") {
		t.Fatal("show exposed a project after access was revoked")
	}
}

func TestShowCurrentItemAfterRemoval(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup []string
		drop  func(*model.Config)
	}{
		{"tag", []string{"conf t", "tag example"}, func(cfg *model.Config) { cfg.Tags = nil }},
		{"user", []string{"conf t", "user example"}, func(cfg *model.Config) { cfg.Users = nil }},
		{"access list", []string{"conf t", "access-list example"}, func(cfg *model.Config) { cfg.AccessLists = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := nruntime.New(model.Default())
			s := New(r, "v1")
			execute(t, s, tc.setup...)
			if err := r.Update(func(cfg *model.Config) error { tc.drop(cfg); return nil }); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Execute("show"); err == nil || s.CanExecute("show ") {
				t.Fatal("show succeeded after the current item was removed")
			}
		})
	}
}

func TestShowCurrentItemsUnavailableDuringConfigLoad(t *testing.T) {
	for _, text := range []string{
		"tag demo\n",
		"user demo\n",
		"access-list demo\n",
	} {
		if _, err := ParseConfig(strings.NewReader("version v1\n" + text + "!\nend\n")); err != nil {
			t.Fatalf("valid configuration was rejected: %q: %v", text, err)
		}
		if _, err := ParseConfig(strings.NewReader("version v1\n" + text + "show\n!\nend\n")); err == nil {
			t.Errorf("configuration accepted interactive show: %q", text)
		}
	}
}

func TestProjectPropertyCompletionAndHelp(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "Alice", Privilege: model.PrivilegeUser}}
	s := New(nruntime.New(cfg), "v1")
	execute(t, s, "conf t", "project web")
	if got := s.CompletionHelp("priority "); !reflect.DeepEqual(got, []Completion{
		{"high", "Set the project priority to high"},
		{"low", "Set the project priority to low"},
		{"normal", "Set the project priority to normal"},
	}) {
		t.Fatalf("priority choices: %v", got)
	}
	if got := s.Complete("owner "); !reflect.DeepEqual(got, []string{"Alice"}) {
		t.Fatalf("owner choices: %v", got)
	}
	for _, field := range []string{"owner", "priority", "due", "url"} {
		if got := s.Complete("no " + field); !reflect.DeepEqual(got, []string{field}) {
			t.Errorf("no %s choices: %v", field, got)
		}
	}
	if got := s.CompletionUsage("due "); got != usageDue {
		t.Fatalf("due usage: %q", got)
	}
	if got := s.ArgumentHelp("url "); !reflect.DeepEqual(got, []Completion{{"url", "Set the project URL"}}) {
		t.Fatalf("url help: %v", got)
	}
}

func TestRelativeDueDate(t *testing.T) {
	now := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	for in, want := range map[string]string{
		"today": "2027-01-31", "tomorrow": "2027-02-01", "in 1 day": "2027-02-01",
		"in 5 days": "2027-02-05", "in 1 week": "2027-02-07", "in 2 weeks": "2027-02-14",
		"in 1 month": "2027-03-03", "on monday": "2027-02-01", "on sunday": "2027-02-07", "on friday": "2027-02-05", "in 1 year": "2028-01-31", "2025-01-02": "2025-01-02",
	} {
		if got, err := relativeDueDate(in, now); err != nil || got != want {
			t.Fatalf("%q = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"in x days", "in 1 fortnight", "in -1 day", "on someday"} {
		if _, err := relativeDueDate(in, now); err == nil {
			t.Fatalf("%q accepted", in)
		}
	}
	s := New(nruntime.New(model.Default()), "v1")
	execute(t, s, "conf t", "project web", "due in 2 weeks", "exit", "task new example", "due tomorrow")
}

func TestDueWeekdayCompletion(t *testing.T) {
	s := New(nruntime.New(model.Default()), "v1")
	execute(t, s, "conf t", "task new example")
	if got := s.Complete("due on mon"); !reflect.DeepEqual(got, []string{"monday"}) {
		t.Fatalf("completion = %v", got)
	}
}
