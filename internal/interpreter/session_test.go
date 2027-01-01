package interpreter

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func execute(t *testing.T, s *Session, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if _, err := s.Execute(line); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
	}
}

func TestProjectsTagsAndModes(t *testing.T) {
	r := nruntime.New(model.Default())
	s := New(r, "v1")
	execute(t, s, "CONFIGURE TERMINAL", "hostname LAB", "project HomeLab", "description My home network", "status ACTIVE", "color Blue")
	if s.Prompt() != "LAB(config-project)*# " {
		t.Fatalf("prompt: %q", s.Prompt())
	}
	before := r.Running()
	if _, err := s.Execute("status unknown"); err == nil || !reflect.DeepEqual(before, r.Running()) {
		t.Fatal("invalid status changed configuration")
	}
	execute(t, s, "no color", "exit", "project homelab", "no description", "description My Home Lab", "exit", "tag Network", `description "Network infrastructure"`, "no description", `description "Network infrastructure"`, "exit", "tag network", "exit", "end")
	if len(r.Running().Projects) != 1 || len(r.Running().Tags) != 1 {
		t.Fatal("existing resources were duplicated")
	}
	for _, tc := range []struct {
		command string
		want    string
	}{
		{"show project status", "HomeLab"},
		{"show project status active", "My Home Lab"},
		{"show project HOMELAB", "Status:      active"},
		{"show tag summary", "Network infrastructure"},
		{"show tag network", "Network infrastructure"},
		{"show version", "NATT Software, Version v1"},
		{"show status", "unsaved changes"},
	} {
		result, err := s.Execute(tc.command)
		if err != nil || !strings.Contains(result.Output, tc.want) {
			t.Errorf("%s: %q, %v", tc.command, result.Output, err)
		}
	}
	if result, err := s.Execute("show project status completed"); err != nil || strings.Contains(result.Output, "HomeLab") {
		t.Fatalf("status filter: %q, %v", result.Output, err)
	}
	if _, err := s.Execute("show project missing"); err == nil {
		t.Fatal("missing project accepted")
	}
	execute(t, s, "configure terminal", "no project homelab", "no tag NETWORK", "end")
	if len(r.Running().Projects) != 0 || len(r.Running().Tags) != 0 {
		t.Fatal("resources not deleted")
	}
}

func TestShowVersion(t *testing.T) {
	s := New(nruntime.New(model.Default()), "v1.2.3")
	s.SetBuildNumber("1234")
	s.started = time.Now().Add(-(26*time.Hour + 30*time.Minute + 10*time.Second))
	execute(t, s, "configure terminal", "hostname LAB", "project homelab", "exit", "tag home", "exit", "task new example", "end")
	result, err := s.Execute("sh ver")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"NATT - Not Another Task Tool\n",
		"NATT Software, Version v1.2.3 (build 1234)\n",
		"License: MIT\n",
		"LAB session uptime is 1d 2h 30m ",
		"Session started at " + s.started.Format(time.RFC3339),
		"Process runtime: " + runtime.Version(),
		"Process platform: " + runtime.GOOS + "/" + runtime.GOARCH,
		"Mode: local\n",
		"Projects: 1  Tasks: 1  Tags: 1\n",
	} {
		if !strings.Contains(result.Output, want) {
			t.Errorf("show version missing %q:\n%s", want, result.Output)
		}
	}
	if !result.PageOutput {
		t.Fatal("show version output must remain pageable")
	}
	if _, err := s.Execute("version"); err == nil {
		t.Fatal("standalone version command was accepted")
	}
	if choices := s.Complete("ver"); len(choices) != 0 {
		t.Fatal("removed version command is still advertised")
	}

	started := time.Now().Add(-time.Hour)
	s.SetServerStatus(func() ServerStatus {
		return ServerStatus{
			Started: started, ListenAddress: "0.0.0.0:2222", LocalAddress: "192.0.2.1:2222",
			Clients: []ServerClient{
				{User: "admin", Address: "192.0.2.2:40000", Current: true},
				{User: "reader", Address: "[2001:db8::1]:40001"},
			},
			ActiveSessions: 1, SessionLimit: 1,
		}
	})
	result, err = s.Execute("show version")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Mode: SSH server\n", "Server uptime: 0d 1h ", "Server started at " + started.Format(time.RFC3339),
		"SSH listen address: 0.0.0.0:2222", "Server connection address: 192.0.2.1:2222",
		"Authenticated SSH clients: 2", "admin  192.0.2.2:40000 (current)",
		"reader  [2001:db8::1]:40001", "Interactive sessions: 1 / 1",
	} {
		if !strings.Contains(result.Output, want) {
			t.Errorf("server version missing %q:\n%s", want, result.Output)
		}
	}
}

func TestHelpCommandRemoved(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "reader", Privilege: model.PrivilegeReadOnly}}
	for _, tc := range []struct {
		name     string
		mode     mode
		readOnly bool
		want     string
	}{
		{"exec", execMode, false, "show"},
		{"config", configMode, false, "project"},
		{"project", projectMode, false, "description"},
		{"tag", tagMode, false, "description"},
		{"task", taskMode, false, "title"},
		{"user", userMode, false, "privilege"},
		{"use project", workProjectMode, false, "show"},
		{"work task", workTaskMode, false, "title"},
		{"read-only", execMode, true, "show"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New(nruntime.New(cfg), "v1")
			s.mode = tc.mode
			if tc.readOnly {
				if err := s.SetRemoteUser("reader"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.Execute("help"); err == nil || !strings.Contains(err.Error(), `unknown command "help"`) {
				t.Fatalf("help command: %v", err)
			}
			found := false
			for _, choice := range s.CompletionHelp("") {
				if choice.Value == "help" {
					t.Fatal("help is still offered as a command")
				}
				if choice.Value == tc.want {
					found = true
				}
			}
			if !found {
				t.Fatalf("context help no longer offers %q", tc.want)
			}
		})
	}
}

func TestShowCurrentItem(t *testing.T) {
	cfg := model.Default()
	cfg.Projects = []model.Project{{Name: "Home Lab", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{{ID: 1, Title: "Original", Project: "Home Lab", Status: model.TaskPending, Priority: model.PriorityNormal}}
	cfg.NextTaskID = 2
	r := nruntime.New(cfg)
	s := New(r, "v1")
	execute(t, s, "configure terminal", `project "home lab"`, "description Updated project")
	check := func(want, description string) {
		t.Helper()
		before, startup, prompt := r.Running(), r.Startup(), s.Prompt()
		result, err := s.Execute("show")
		if err != nil || result.Output != want || !result.PageOutput ||
			!reflect.DeepEqual(r.Running(), before) || !reflect.DeepEqual(r.Startup(), startup) || s.Prompt() != prompt {
			t.Fatalf("show current item: %+v, %v", result, err)
		}
		if !s.CanExecute("show ") || s.CanExecute("show extra ") || len(s.CompletionHelp("show ")) != 0 {
			t.Fatal("show argument help does not match its syntax")
		}
		found := false
		for _, choice := range s.CompletionHelp("") {
			if choice.Value == "show" && choice.Description == description {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing show help %q", description)
		}
		if _, err := s.Execute("show extra"); err == nil {
			t.Fatal("show accepted extra arguments")
		}
	}
	check("Project: Home Lab\n\nDescription: Updated project\nStatus:      active\nColor:       \nOwner:       -\nPriority:    normal\nDue:         -\nURL:         -\n"+
		"Progress:    ░░░░░░░░░░░░░░░░░░░░  0%\n             0 completed · 1 remaining\nUsers:       -\n\n"+
		"Tasks:\nID  STATUS      PRIORITY DUE        ASSIGNEE TITLE\n--- ----------- -------- ---------- -------- --------------------------\n"+
		"1   pending     normal   -          -        Original\n\nTotal: 1 tasks\n", "Show the current project")
	execute(t, s, "exit", "task 1", "title Updated task", "priority high")
	taskOutput := "Task: 1\n\nTitle:     Updated task\nStatus:    pending\nPriority:  high\nProject:   Home Lab\nDue:       -\nCompleted: -\nURL:       -\nTicket ID: -\nTags:      -\nNotes:     -\n"
	check(taskOutput, "Show the current task")
	if result, err := s.Execute("sh"); err != nil || result.Output != taskOutput {
		t.Fatalf("abbreviated show: %+v, %v", result, err)
	}
	if _, err := s.Execute("s pending"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous status abbreviation: %v", err)
	}
	execute(t, s, "st pending")
	execute(t, s, "end", `use project "Home Lab"`, "task 1")
	check(taskOutput, "Show the current task")
	if err := r.Update(func(cfg *model.Config) error {
		cfg.Tasks = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Execute("show"); err == nil || !strings.Contains(err.Error(), "task 1 not found") {
		t.Fatalf("show removed task: %v", err)
	}
	execute(t, s, "end", "configure terminal", `project "Home Lab"`)
	if err := r.Update(func(cfg *model.Config) error {
		cfg.Projects = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Execute("show"); err == nil || !strings.Contains(err.Error(), `project "Home Lab" not found`) {
		t.Fatalf("show removed project: %v", err)
	}
}

func TestFormatUptime(t *testing.T) {
	for _, tc := range []struct {
		elapsed time.Duration
		want    string
	}{
		{0, "0d 0h 0m 0s"},
		{61 * time.Second, "0d 0h 1m 1s"},
		{49*time.Hour + 2*time.Minute + 3*time.Second, "2d 1h 2m 3s"},
	} {
		if got := formatUptime(tc.elapsed); got != tc.want {
			t.Errorf("formatUptime(%s) = %q, want %q", tc.elapsed, got, tc.want)
		}
	}
}

func TestConfigurationRoundTripAndValidation(t *testing.T) {
	input := "! config\nversion v1\nhostname Lab\n!\nproject \"home lab\"\n description \"Network \\\"ops\\\"\"\n status completed\n color blue\n!\ntag Network\n description Network infrastructure\n!\nend\n"
	cfg, err := ParseConfig(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	text := Format(cfg)
	got, err := ParseConfig(strings.NewReader(text))
	if err != nil || !reflect.DeepEqual(got, cfg) || Format(got) != text {
		t.Fatalf("round trip: %#v, %v\n%s", got, err, text)
	}
	for _, invalid := range []string{
		"version v1\nproject home\n!\nproject HOME\n!\nend\n",
		"version v1\ntag network\n!\ntag NETWORK\n!\nend\n",
		"version v1\nproject home\nstatus unknown\n!\nend\n",
		"version v1\nproject \"unfinished\nend\n",
		"version v1\ntask foo\nend\n",
		"version v1\nproject home\n!\n",
		"version v1\nshow running-config\nend\n",
		"version v1\nproject home\nshow\n!\nend\n",
		"version v1\nnext-task-id 2\ntask 1\n title test\n show\n!\nend\n",
		"configure terminal\nproject home\nexit\nend\n",
		"project home\n!\nend\n",
		"version v1\nend\nproject extra\n",
	} {
		if _, err := ParseConfig(strings.NewReader(invalid)); err == nil {
			t.Errorf("accepted invalid configuration: %q", invalid)
		}
	}
}

func TestConfigurationStatusAbbreviationRemainsValid(t *testing.T) {
	input := "version v1\nnext-task-id 2\nproject home\n s active\n!\ntask 1\n title test\n s pending\n!\nend\n"
	if _, err := ParseConfig(strings.NewReader(input)); err != nil {
		t.Fatalf("legacy status abbreviations no longer load: %v", err)
	}
}

func TestUndoResourceCreationClearsDirtyState(t *testing.T) {
	r := nruntime.New(model.Default())
	s := New(r, "dev")
	execute(t, s, "configure terminal", "project temporary", "exit", "no project temporary", "tag temporary", "exit", "no tag temporary", "end")
	if r.Dirty() {
		t.Fatal("undoing changes should restore the clean state")
	}
}

func TestConfigurationOrderIsDeterministic(t *testing.T) {
	cfg := model.Config{
		Version:  "v1",
		Hostname: "NATT",
		Projects: []model.Project{{Name: "zulu", Status: model.ProjectActive}, {Name: "alpha", Status: model.ProjectCompleted}},
		Tags:     []model.Tag{{Name: "zebra"}, {Name: "apple"}},
	}
	text := Format(cfg)
	reversed := cfg.Clone()
	reversed.Projects[0], reversed.Projects[1] = reversed.Projects[1], reversed.Projects[0]
	reversed.Tags[0], reversed.Tags[1] = reversed.Tags[1], reversed.Tags[0]
	alpha, zulu := strings.Index(text, "project alpha"), strings.Index(text, "project zulu")
	apple, zebra := strings.Index(text, "tag apple"), strings.Index(text, "tag zebra")
	if text != Format(reversed) || alpha < 0 || zulu < 0 || apple < 0 || zebra < 0 || alpha >= zulu || apple >= zebra {
		t.Fatalf("configuration is not consistently sorted:\n%s", text)
	}
}

func TestConfigurationDisplayAndByteCount(t *testing.T) {
	cfg := model.Config{
		Version:  "v1",
		Hostname: "NATT",
		Projects: []model.Project{
			{Name: "homelab", Description: "This is a home lab project", Status: model.ProjectActive},
			{Name: "test", Description: "This is a test project", Status: model.ProjectActive, Color: "red"},
		},
		Tags: []model.Tag{{Name: "networking", Description: "Networking Stuff"}},
	}
	cfg.Normalize()
	body := "!\nversion v1\nhostname NATT\nssh max-sessions 4\nlogging on\nlogging buffered informational\nlogging buffered size 1048576\n!\n" +
		"project homelab\n description \"This is a home lab project\"\n status active\n!\n" +
		"project test\n description \"This is a test project\"\n status active\n color red\n!\n" +
		"tag networking\n description \"Networking Stuff\"\n!\nend\n"
	s := New(nruntime.New(cfg), "v2")
	want := fmt.Sprintf("Building configuration...\nCurrent configuration : %d bytes\n%s", len(body), body)
	for _, command := range []string{"show running-config", "show startup-config"} {
		result, err := s.Execute(command)
		if err != nil || result.Output != want {
			t.Errorf("%s: %v\n%q\nwant:\n%q", command, err, result.Output, want)
		}
	}

	cfg.Tags[0].Description = "Nätverk"
	s = New(nruntime.New(cfg), "v2")
	result, err := s.Execute("show running-config")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseConfig(strings.NewReader(result.Output))
	if err != nil || !reflect.DeepEqual(parsed, cfg) {
		t.Fatalf("displayed Unicode configuration did not round-trip: %#v, %v", parsed, err)
	}
	parts := strings.SplitN(result.Output, "\n", 3)
	if len(parts) != 3 || parts[1] != fmt.Sprintf("Current configuration : %d bytes", len(parts[2])) {
		t.Fatalf("incorrect byte count: %q", result.Output)
	}
	for _, bad := range []string{
		strings.Replace(result.Output, parts[1], "Current configuration : 0 bytes", 1),
		strings.Replace(result.Output, parts[1], "Current configuration : invalid bytes", 1),
		strings.Replace(result.Output, parts[1], "Current configuration: 1 byte", 1),
	} {
		if _, err := ParseConfig(strings.NewReader(bad)); err == nil {
			t.Errorf("accepted invalid display header: %q", bad)
		}
	}
}

func TestShowRunningConfigSections(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "v1"
	cfg.NextTaskID = 3
	cfg.Logging.Disabled = true
	cfg.Theme = "flash:themes/natt.theme"
	cfg.Projects = []model.Project{{Name: "Home Lab", Status: model.ProjectActive}, {Name: "other", Status: model.ProjectArchived}}
	cfg.Tags = []model.Tag{{Name: "network", Description: "Network"}, {Name: "other"}}
	cfg.Tasks = []model.Task{
		{ID: 1, Title: "first", Status: model.TaskPending, Priority: model.PriorityNormal, Project: "Home Lab", Notes: []string{"note", ""}},
		{ID: 2, Title: "second", Status: model.TaskCompleted, Priority: model.PriorityHigh},
	}
	cfg.Users = []model.User{{Name: "admin", Privilege: model.PrivilegeAdmin}, {Name: "reader", Privilege: model.PrivilegeReadOnly}}
	r := nruntime.New(cfg)
	s := New(r, "v2")
	for _, tc := range []struct {
		command string
		want    string
	}{
		{"show run task 01", "task 1\n title \"first\"\n status pending\n priority normal\n project \"Home Lab\"\n notes 1 \"note\"\n notes 2 \"\"\n!\n"},
		{"show run task", "task 1\n title \"first\"\n status pending\n priority normal\n project \"Home Lab\"\n notes 1 \"note\"\n notes 2 \"\"\n!\ntask 2\n title \"second\"\n status completed\n priority high\n!\n"},
		{`show run pro "home lab"`, "project \"Home Lab\"\n status active\n!\n"},
		{"show run tag NETWORK", "tag network\n description \"Network\"\n!\n"},
		{"show run user admin", "user admin\n privilege admin\n!\n"},
		{"show run hostname", "hostname NATT\n"},
		{"show run version", "version v1\n"},
		{"show run next-task-id", "next-task-id 3\n"},
		{"show run logging", "no logging on\nlogging buffered informational\nlogging buffered size 1048576\n"},
		{"show run ssh", "ssh max-sessions 4\n"},
		{"show run theme", "theme flash:themes/natt.theme\n"},
	} {
		result, err := s.Execute(tc.command)
		if err != nil || result.Output != tc.want || !result.PageOutput {
			t.Errorf("%s: %q, %v; want %q", tc.command, result.Output, err, tc.want)
		}
	}
	for _, line := range []string{
		"show run task 0", "show run task nope", "show run task 3",
		"show run project missing", `show run tag ""`, "show run user missing",
		"show run t", "show run unknown", "show run hostname extra", "show run task 1 extra",
	} {
		if _, err := s.Execute(line); err == nil {
			t.Errorf("%q unexpectedly succeeded", line)
		}
	}
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{"show run ", []string{"access-list", "hostname", "infobar", "logging", "next-task-id", "notify", "project", "ssh", "tag", "task", "theme", "user", "version"}},
		{"show run ta", []string{"tag", "task"}},
		{"show run task ", []string{"1", "2"}},
		{"show run proj ", []string{"Home Lab", "other"}},
		{"show run tag ", []string{"network", "other"}},
		{"show run user ", []string{"admin", "reader"}},
	} {
		if got := s.Complete(tc.input); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("completion for %q = %v, want %v", tc.input, got, tc.want)
		}
	}
	before := r.Running()
	if !s.CanExecute("show run task 1 ") || s.CanExecute("show run task 3 ") || !reflect.DeepEqual(before, r.Running()) {
		t.Fatal("section command preview was incorrect or changed configuration")
	}
	execute(t, s, "conf t", "task 1", "title changed", "end")
	result, err := s.Execute("show run task 1")
	if err != nil || !strings.Contains(result.Output, " title \"changed\"\n") {
		t.Fatalf("section did not show unsaved changes: %q, %v", result.Output, err)
	}
}

func TestConfigurationVersionTracksLastSuccessfulSave(t *testing.T) {
	cfg := model.Default()
	cfg.Version = "v1"
	r := nruntime.New(cfg)
	s := New(r, "v2")
	s.SetBuildNumber("1234")
	store := &testStore{cfg: cfg}
	s.SetStore(store)
	execute(t, s, "configure terminal", "project test", "end")
	store.saveErr = errors.New("write failed")
	if _, err := s.Execute("write memory"); err == nil || r.Running().Version != "v1" || r.Startup().Version != "v1" || store.cfg.Version != "v1" || !r.Dirty() {
		t.Fatal("failed save changed the saved version or dirty state")
	}
	store.saveErr = nil
	execute(t, s, "write memory")
	if store.cfg.Version != "v2" || r.Running().Version != "v2" || r.Startup().Version != "v2" || r.Dirty() {
		t.Fatal("successful save did not update both snapshots")
	}
	upgraded := New(nruntime.New(store.cfg), "v3")
	result, err := upgraded.Execute("show startup-config")
	if err != nil || !strings.Contains(result.Output, "\nversion v2\n") {
		t.Fatalf("upgrade changed saved version: %q, %v", result.Output, err)
	}
}

type testStore struct {
	cfg     model.Config
	saveErr error
	loadErr error
}

func (s *testStore) Save(cfg model.Config) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	s.cfg = cfg.Clone()
	return nil
}
func (s *testStore) Load() (model.Config, error) { return s.cfg.Clone(), s.loadErr }

func TestSaveReloadAndFailures(t *testing.T) {
	r := nruntime.New(model.Default())
	s := New(r, "dev")
	store := &testStore{cfg: model.Default()}
	s.SetStore(store)
	execute(t, s, "configure terminal", "project test", "exit", "end")
	store.saveErr = errors.New("write failed")
	if _, err := s.Execute("write memory"); err == nil || !r.Dirty() || len(r.Startup().Projects) != 0 {
		t.Fatal("failed save changed startup or dirty state")
	}
	store.saveErr = nil
	execute(t, s, "write memory")
	if store.cfg.Version != "dev" || r.Running().Version != "dev" || r.Dirty() {
		t.Fatal("save did not record the current application version")
	}
	execute(t, s, "configure terminal", "tag new", "exit", "end")
	if !r.Dirty() || len(r.Startup().Tags) != 0 {
		t.Fatal("unsaved changes not isolated")
	}
	if result, err := s.Execute("reload"); err != nil || !result.ConfirmReload || !r.Dirty() {
		t.Fatal("dirty reload did not request confirmation")
	}
	store.loadErr = errors.New("load failed")
	if _, err := s.ConfirmReload(); err == nil || !r.Dirty() || len(r.Running().Tags) != 1 {
		t.Fatal("failed reload changed running state")
	}
	store.loadErr = nil
	if _, err := s.ConfirmReload(); err != nil || r.Dirty() || len(r.Running().Tags) != 0 {
		t.Fatal("confirmed reload did not restore startup")
	}
}

func TestAccessListCompletionAndPreview(t *testing.T) {
	r := nruntime.New(model.Default())
	s := New(r, "dev")
	execute(t, s, "conf t", "project home", "exit", "user alice", "exit",
		"access-list TEAM", "10 permit project home", "exit")
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"access-list ", []string{"TEAM"}},
		{"no access-list ", []string{"TEAM"}},
		{"do show access-list ", []string{"TEAM", "check"}},
		{"do show access-list check ", []string{"alice"}},
		{"do show access-list check alice ", []string{"project"}},
		{"do show access-list check alice project ", []string{"default", "home"}},
		{"do show running-config access-list ", []string{"TEAM"}},
	} {
		if got := s.Complete(tc.line); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %v, want %v", tc.line, got, tc.want)
		}
	}
	execute(t, s, "access-list TEAM")
	before, prompt := r.Running(), s.Prompt()
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"no ", []string{"10", "remark"}},
		{"20 ", []string{"deny", "permit"}},
		{"20 permit ", []string{"project"}},
		{"20 deny project ", []string{"any", "home"}},
		{"20 permit project home ", []string{"read-only"}},
	} {
		if got := s.Complete(tc.line); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %v, want %v", tc.line, got, tc.want)
		}
		s.ContextHelp(tc.line)
		s.CanExecute(tc.line)
	}
	if !reflect.DeepEqual(before, r.Running()) || prompt != s.Prompt() {
		t.Fatal("ACL help changed the configuration or session")
	}
}

func TestEveryCommandHasContextHelp(t *testing.T) {
	r := nruntime.New(model.Default())
	s := New(r, "dev")
	for _, setup := range [][]string{
		nil,
		{"configure terminal"},
		{"project home"},
		{"exit", "tag example"},
		{"exit", "task new example", "project home"},
		{"exit", "user example"},
		{"exit", "access-list example"},
		{"end", "use project home"},
		{"task 1"},
	} {
		execute(t, s, setup...)
		for _, command := range s.keywords() {
			line := command + " "
			if len(s.ContextHelp(line)) == 0 && s.CompletionUsage(line) == "" &&
				!s.CanExecute(line) && s.FallbackCompletionUsage(line) == "" {
				t.Errorf("%s: no help for %q", s.Prompt(), line)
			}
		}
	}
}

func TestCompletionAndQuoting(t *testing.T) {
	s := New(nruntime.New(model.Default()), "dev")
	if got := s.Complete("show r"); !reflect.DeepEqual(got, []string{"running-config"}) {
		t.Fatalf("completion: %v", got)
	}

	execute(t, s, "configure terminal", `project "home lab"`, "exit", "end")
	if got := s.Complete("show project ho"); !reflect.DeepEqual(got, []string{"home lab"}) {
		t.Fatalf("resource completion: %v", got)
	}
	for _, line := range []string{`project "Jane Doe"`, `project 'Jane Doe'`, `project Jane\ Doe`} {
		result, err := tokenize(line)
		if err != nil || !reflect.DeepEqual(result, []string{"project", "Jane Doe"}) {
			t.Errorf("%q: %v, %v", line, result, err)
		}
	}
}

func TestShowProjectStatusAndTagSummary(t *testing.T) {
	cfg := model.Config{
		Hostname: "NATT",
		Projects: []model.Project{
			{Name: "brief", Status: model.ProjectActive, Description: "brief project"},
			{Name: "b", Status: model.ProjectArchived, Description: "short project"},
		},
		Tags: []model.Tag{
			{Name: "summary", Description: "reserved tag"},
			{Name: "b", Description: "short tag"},
		},
	}
	s := New(nruntime.New(cfg), "v1")
	for _, tc := range []struct {
		command string
		want    string
	}{
		{"show project status", "Total: 2 projects"},
		{"show PROJECT status arch", "Total: 1 projects"},
		{"show project status aC", "brief project"},
		{"show project brief", "Project: brief\n"},
		{"show project b", "Project: b\n"},
		{"show tag summary", "Total: 2 tags"},
		{"show tag sum", "Total: 2 tags"},
		{"show tag b", "Tag: b\n"},
	} {
		result, err := s.Execute(tc.command)
		if err != nil || !strings.Contains(result.Output, tc.want) {
			t.Errorf("%s: %q, %v", tc.command, result.Output, err)
		}
	}
	for _, command := range []string{
		"show proj", "show projects", "show tasks", "show tags", "show project status invalid",
		"show project status active extra", "show tag summary extra",
		"show project brief active", "show tag summaryx", "show tag summary active",
	} {
		if _, err := s.Execute(command); err == nil {
			t.Errorf("%q unexpectedly succeeded", command)
		}
	}
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{"show project ", []string{"b", "brief", "status"}},
		{"show tag ", []string{"b", "summary"}},
		{"show project status ", []string{"active", "archived", "completed"}},
		{"show project bri ", nil},
		{"show project b ", nil},
		{"show tag summary ", nil},
	} {
		if got := s.Complete(tc.input); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("completion for %q = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestCanExecuteDoesNotModifySessionOrStore(t *testing.T) {
	r := nruntime.New(model.Default())
	s := New(r, "v1")
	store := &testStore{cfg: model.Default(), saveErr: errors.New("unexpected save"), loadErr: errors.New("unexpected load")}
	s.SetStore(store)
	execute(t, s, "configure terminal", "project demo", "end")
	before, startup, prompt := r.Running(), r.Startup(), s.Prompt()
	for _, line := range []string{"write memory ", "reload ", "configure terminal ", "exit ", "show project status "} {
		if !s.CanExecute(line) {
			t.Errorf("%q should be executable", line)
		}
	}
	for _, line := range []string{"", "configure ", "show project ", "unknown "} {
		if s.CanExecute(line) {
			t.Errorf("%q should not be executable", line)
		}
	}
	if !reflect.DeepEqual(before, r.Running()) || !reflect.DeepEqual(startup, r.Startup()) || s.Prompt() != prompt || !reflect.DeepEqual(store.cfg, model.Default()) {
		t.Fatal("checking commands changed the session or store")
	}
	execute(t, s, "configure terminal", "project demo")
	before, prompt = r.Running(), s.Prompt()
	if !s.CanExecute("status completed ") || s.CanExecute("status invalid ") || !reflect.DeepEqual(before, r.Running()) || s.Prompt() != prompt {
		t.Fatal("project-mode check was incorrect or changed the session")
	}
}

func TestShowProjectsTable(t *testing.T) {
	cfg := model.Config{Hostname: "NATT", Projects: []model.Project{
		{Name: "homelab", Status: model.ProjectActive, Description: "The Home Lab project"},
		{Name: "long-archived-project", Status: model.ProjectArchived, Description: "A longer archived description"},
	}}
	want := "NAME      STATUS   DESCRIPTION\n" +
		"--------- -------- --------------------------\n" +
		"homelab   active   The Home Lab project\n" +
		"\nTotal: 1 projects\n"
	single := New(nruntime.New(model.Config{Hostname: "NATT", Projects: cfg.Projects[:1]}), "v1")
	result, err := single.Execute("show project status")
	if err != nil || result.Output != want {
		t.Fatalf("projects: %v\n%q\nwant:\n%q", err, result.Output, want)
	}

	s := New(nruntime.New(cfg), "v1")
	result, err = s.Execute("show project status active")
	if err != nil || result.Output != want {
		t.Fatalf("filtered projects: %v\n%q\nwant:\n%q", err, result.Output, want)
	}

	result, err = s.Execute("show project status completed")
	want = "NAME      STATUS   DESCRIPTION\n" +
		"--------- -------- --------------------------\n" +
		"\nTotal: 0 projects\n"
	if err != nil || result.Output != want {
		t.Fatalf("empty projects: %v\n%q\nwant:\n%q", err, result.Output, want)
	}

	withoutDescription := []model.Project{{Name: "empty", Status: model.ProjectActive}}
	want = "NAME      STATUS   DESCRIPTION\n" +
		"--------- -------- --------------------------\n" +
		"empty     active\n" +
		"\nTotal: 1 projects\n"
	if got := showProjects(withoutDescription, "").Output; got != want {
		t.Fatalf("project without description:\n%q\nwant:\n%q", got, want)
	}

	projects := []model.Project{
		{Name: "網路project", Status: model.ProjectCompleted, Description: "123456789012345678901234567"},
		{Name: "中", Status: model.ProjectActive, Description: "test"},
	}
	want = "NAME        STATUS    DESCRIPTION\n" +
		"----------- --------- ---------------------------\n" +
		"網路project completed 123456789012345678901234567\n" +
		"中          active    test\n" +
		"\nTotal: 2 projects\n"
	if got := showProjects(projects, "").Output; got != want {
		t.Fatalf("wide project table:\n%q\nwant:\n%q", got, want)
	}
}

func TestShowTagsTable(t *testing.T) {
	cfg := model.Config{Hostname: "NATT", Tags: []model.Tag{{Name: "network", Description: "Networking Stuff"}}}
	s := New(nruntime.New(cfg), "v1")
	result, err := s.Execute("show tag summary")
	want := "NAME      DESCRIPTION\n" +
		"--------- --------------------------\n" +
		"network   Networking Stuff\n" +
		"\nTotal: 1 tags\n"
	if err != nil || result.Output != want {
		t.Fatalf("tags: %v\n%q\nwant:\n%q", err, result.Output, want)
	}

	want = "NAME      DESCRIPTION\n" +
		"--------- --------------------------\n" +
		"\nTotal: 0 tags\n"
	if got := showTagSummary(nil).Output; got != want {
		t.Fatalf("empty tags:\n%q\nwant:\n%q", got, want)
	}

	tags := []model.Tag{
		{Name: "網路tagging", Description: "123456789012345678901234567"},
		{Name: "中"},
	}
	want = "NAME        DESCRIPTION\n" +
		"----------- ---------------------------\n" +
		"網路tagging 123456789012345678901234567\n" +
		"中\n" +
		"\nTotal: 2 tags\n"
	if got := showTagSummary(tags).Output; got != want {
		t.Fatalf("wide tag table:\n%q\nwant:\n%q", got, want)
	}
}

func TestProjectPropertiesAndUserDeletion(t *testing.T) {
	cfg := model.Default()
	cfg.Users = []model.User{{Name: "Alice", Privilege: model.PrivilegeUser}, {Name: "viewer", Privilege: model.PrivilegeReadOnly}}
	r := nruntime.New(cfg)
	s := New(r, "v1")
	execute(t, s, "conf t", "project web", "owner ALICE", "priority high", "due 2028-02-29", "url https://example.com/project")

	want := model.Project{Name: "web", Status: model.ProjectActive, Owner: "Alice", Priority: model.PriorityHigh, Due: "2028-02-29", URL: "https://example.com/project"}
	if got := r.Running().Projects[0]; got != want {
		t.Fatalf("project = %+v, want %+v", got, want)
	}
	checkShow := func(line string) {
		t.Helper()
		result, err := s.Execute(line)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		for _, field := range []string{"Owner:       Alice", "Priority:    high", "Due:         2028-02-29", "URL:         https://example.com/project"} {
			if !strings.Contains(result.Output, field) {
				t.Errorf("%s missing %q: %q", line, field, result.Output)
			}
		}
	}
	checkShow("show")
	for _, line := range []string{
		"owner missing", "owner viewer", "priority urgent", "due 2027-02-29",
		"url ftp://example.com", `url "https://example.com/a b"`, "url https://", "due 2028-02-29 extra",
	} {
		before := r.Running()
		if _, err := s.Execute(line); err == nil || !reflect.DeepEqual(before, r.Running()) {
			t.Errorf("%q accepted or changed configuration: %v", line, err)
		}
	}
	execute(t, s, "end")
	checkShow("show project web")
	execute(t, s, "use project web")
	checkShow("show")
	execute(t, s, "end", "conf t")
	if _, err := s.Execute("no user alice"); err == nil || !strings.Contains(err.Error(), "owns project") {
		t.Fatalf("deleting project owner: %v", err)
	}
	execute(t, s, "end", "use project web", "no owner", "no priority", "no due", "no url")
	if got := r.Running().Projects[0]; got.Owner != "" || got.Priority != "" || got.Due != "" || got.URL != "" {
		t.Fatalf("fields were not cleared: %+v", got)
	}
	result, err := s.Execute("show")
	if err != nil || !strings.Contains(result.Output, "Priority:    normal\n") {
		t.Fatalf("default priority: %q, %v", result.Output, err)
	}
	execute(t, s, "owner Alice", "priority low", "due 2028-01-01", "url http://example.com", "no owner", "end", "conf t", "no user alice")
}

func TestProjectPropertiesConfigRoundTrip(t *testing.T) {
	text := "version v1\nproject web\n owner ALICE\n priority high\n due 2028-02-29\n url \"https://example.com/path?q=1\"\n!\nuser Alice\n privilege user\n!\nend\n"
	cfg, err := ParseConfig(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Projects[0]; got.Owner != "Alice" || got.Priority != model.PriorityHigh || got.Due != "2028-02-29" || got.URL != "https://example.com/path?q=1" {
		t.Fatalf("parsed project: %+v", got)
	}
	roundTrip, err := ParseConfig(strings.NewReader(Format(cfg)))
	if err != nil || !reflect.DeepEqual(roundTrip, cfg) {
		t.Fatalf("round trip: %+v, %v", roundTrip, err)
	}
	legacy, err := ParseConfig(strings.NewReader("version v1\nproject legacy\n status active\n!\nend\n"))
	if err != nil || legacy.Projects[0].Priority != "" || legacy.Projects[0].Owner != "" {
		t.Fatalf("legacy project: %+v, %v", legacy, err)
	}
	for _, field := range []string{"owner missing", "priority urgent", "due 2027-02-29", "url ftp://example.com"} {
		if _, err := ParseConfig(strings.NewReader("version v1\nproject web\n " + field + "\n!\nend\n")); err == nil {
			t.Errorf("configuration accepted %q", field)
		}
	}
}
