package interpreter

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

type recordingStore struct {
	mu    sync.Mutex
	saved []model.Config
}

type recordingLogger struct {
	mu       sync.Mutex
	messages []string
}

func (l *recordingLogger) Record(_ model.Logging, _ int, _, _ string, message string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.messages = append(l.messages, message)
	return nil
}

func (l *recordingLogger) Read() ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.messages...), nil
}

func (*recordingLogger) Resize(int) error { return nil }

func (s *recordingStore) Load() (model.Config, error) { return model.Default(), nil }

func (s *recordingStore) Save(cfg model.Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = append(s.saved, cfg.Clone())
	return nil
}

func (s *recordingStore) last() model.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saved[len(s.saved)-1]
}

func multiUserRuntime(t *testing.T) *nruntime.Runtime {
	t.Helper()
	r := nruntime.New(model.Default())
	console := New(r, "v1")
	execute(t, console, "configure terminal",
		"access-list ALL", "permit project any", "exit",
		"user admin", "privilege admin", "exit",
		"user alice", "privilege user", "access-group ALL", "exit",
		"user bob", "privilege user", "access-group ALL", "exit",
		"user carol", "privilege read-only", "access-group ALL", "exit",
		"project home", "exit", "end")
	return r
}

func remoteSession(t *testing.T, r *nruntime.Runtime, user string) *Session {
	t.Helper()
	s := New(r, "v1")
	if err := s.SetRemoteUser(user); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTaskOwnershipAndPermissions(t *testing.T) {
	r := multiUserRuntime(t)
	alice, bob := remoteSession(t, r, "alice"), remoteSession(t, r, "bob")
	execute(t, alice, "configure terminal", "task new Write report")
	if got := r.Running().Tasks[0].Owner; got != "alice" {
		t.Fatalf("owner = %q, want alice", got)
	}
	execute(t, alice, "priority high", "end")

	execute(t, bob, "configure terminal", "task 1")
	if _, err := bob.Execute("priority low"); !errors.Is(err, errPermission) {
		t.Fatalf("bob edited alice's task: %v", err)
	}
	if err := bob.SetTaskNotes([]string{"x"}); !errors.Is(err, errPermission) {
		t.Fatalf("bob edited notes of alice's task: %v", err)
	}
	if _, err := bob.Execute("owner bob"); err == nil {
		t.Fatal("a user could take ownership")
	}
	execute(t, bob, "exit")
	if _, err := bob.Execute("no task 1"); !errors.Is(err, errPermission) {
		t.Fatalf("bob deleted alice's task: %v", err)
	}
	for _, line := range []string{"no project home", "project x", "user x", "hostname x", "no user alice"} {
		if _, err := bob.Execute(line); err == nil {
			t.Errorf("user could execute %q", line)
		}
	}
	if _, err := bob.Execute("end"); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"write memory", "write erase", "reload", "copy running-config startup-config", "dir flash:"} {
		if _, err := bob.Execute(line); err == nil {
			t.Errorf("user could execute %q", line)
		}
	}

	execute(t, alice, "configure terminal", "task 1")
	if _, err := alice.Execute("assign carol"); err == nil {
		t.Fatal("task assigned to a read-only user")
	}
	if _, err := alice.Execute("assign nobody"); err == nil {
		t.Fatal("task assigned to an unknown user")
	}
	execute(t, alice, "assign BOB")
	if got := r.Running().Tasks[0].Assignee; got != "bob" {
		t.Fatalf("assignee = %q, want canonical bob", got)
	}
	execute(t, alice, "exit")
	execute(t, bob, "configure terminal", "task 1", "status in-progress")
	execute(t, bob, "exit")
	if _, err := bob.Execute("no task 1"); !errors.Is(err, errPermission) {
		t.Fatalf("assignee deleted the task: %v", err)
	}
	cfg := r.Running()
	if _, err := remoteSession(t, r, "carol").Execute("configure terminal"); err == nil {
		t.Fatal("read-only user entered configuration mode")
	}
	cfg.Version = "v1"
	loaded, err := ParseConfig(strings.NewReader(Format(cfg)))
	if err != nil || !reflect.DeepEqual(cfg, loaded) {
		t.Fatalf("owner and assignee did not round trip: %v", err)
	}
	if _, err := ParseConfig(strings.NewReader(strings.Replace(Format(cfg), "assign bob", "assign ghost", 1))); err == nil {
		t.Fatal("task assigned to an unknown user was loaded")
	}

	console := New(r, "v1")
	execute(t, console, "configure terminal")
	if _, err := console.Execute("no user alice"); err == nil {
		t.Fatal("user who owns tasks was deleted")
	}
	result, err := remoteSession(t, r, "bob").Execute("show task status mine")
	if err != nil || !strings.Contains(result.Output, "Write report") || !strings.Contains(result.Output, "ASSIGNEE") {
		t.Fatalf("show task status mine: %v\n%s", err, result.Output)
	}
	if result, err = remoteSession(t, r, "alice").Execute("show task status user carol"); err != nil || strings.Contains(result.Output, "Write report") {
		t.Fatalf("show task status user carol: %v\n%s", err, result.Output)
	}

	if _, err := bob.ConfirmDeleteTask(1); !errors.Is(err, errPermission) {
		t.Fatalf("confirmation bypassed ownership: %v", err)
	}
	pending, err := alice.Execute("no task 1")
	if err != nil || pending.ConfirmDeleteTask != 1 {
		t.Fatalf("owner delete request: %v", err)
	}
	if _, err := alice.ConfirmDeleteTask(1); err != nil {
		t.Fatal(err)
	}
	if len(r.Running().Tasks) != 0 {
		t.Fatal("owner could not delete the task")
	}
}

func TestUnauthorizedViewerDoesNotBlockTaskOwner(t *testing.T) {
	r := multiUserRuntime(t)
	alice, bob := remoteSession(t, r, "alice"), remoteSession(t, r, "bob")
	defer alice.Close()
	defer bob.Close()
	execute(t, alice, "conf t", "task new Owned", "end")
	execute(t, bob, "conf t", "task 1")
	if got := bob.Status().Text; got != "bob (SSH) - read-only" {
		t.Fatalf("unauthorized viewer status: %q", got)
	}
	execute(t, alice, "conf t", "task 1", "priority high")
	if _, err := bob.Execute("priority low"); !errors.Is(err, errPermission) {
		t.Fatalf("unauthorized task edit: %v", err)
	}
	if got := r.Running().Tasks[0].Priority; got != model.PriorityHigh {
		t.Fatalf("owner could not edit task: %q", got)
	}
}

func TestUnownedTasksStayOpenToUsers(t *testing.T) {
	r := multiUserRuntime(t)
	console := New(r, "v1")
	execute(t, console, "configure terminal", "task new Legacy", "end")
	if r.Running().Tasks[0].Owner != "" {
		t.Fatal("console task unexpectedly has an owner")
	}
	execute(t, remoteSession(t, r, "bob"), "configure terminal", "task 1", "priority high")
}

func TestUserTaskChangesAreAutosaved(t *testing.T) {
	r := multiUserRuntime(t)
	store := &recordingStore{}
	admin := remoteSession(t, r, "admin")
	admin.SetStore(store)
	execute(t, admin, "configure terminal", "hostname pending-change", "user dave", "end")
	if _, err := admin.Execute("write memory"); err != nil {
		t.Fatal(err)
	}
	execute(t, admin, "configure terminal", "hostname unsaved", "end")

	alice := remoteSession(t, r, "alice")
	alice.SetStore(store)
	execute(t, alice, "configure terminal", "task new Saved automatically", "end")
	saved := store.last()
	if saved.Hostname != "pending-change" || len(saved.Tasks) != 1 || saved.Tasks[0].Owner != "alice" {
		t.Fatalf("autosave stored %+v", saved)
	}
	if !r.Dirty() || r.Startup().Hostname != "pending-change" {
		t.Fatal("autosave must leave other running changes unsaved")
	}
}

func TestAutosaveRefusesUnsavedReferences(t *testing.T) {
	r := multiUserRuntime(t)
	store := &recordingStore{}
	admin := remoteSession(t, r, "admin")
	admin.SetStore(store)
	if _, err := admin.Execute("write memory"); err != nil {
		t.Fatal(err)
	}
	execute(t, admin, "configure terminal", "project fresh", "end")
	alice := remoteSession(t, r, "alice")
	alice.SetStore(store)
	execute(t, alice, "configure terminal", "task new A")
	if _, err := alice.Execute("project fresh"); err == nil || !strings.Contains(err.Error(), "not saved") {
		t.Fatalf("expected unsaved reference error, got %v", err)
	}
}

func TestConcurrentSessionsDoNotLoseTasks(t *testing.T) {
	r := multiUserRuntime(t)
	logger := &recordingLogger{}
	r.SetLogger(logger)
	store := &recordingStore{}
	admin := remoteSession(t, r, "admin")
	admin.SetStore(store)
	if _, err := admin.Execute("write memory"); err != nil {
		t.Fatal(err)
	}
	const perUser = 20
	var wg sync.WaitGroup
	for _, name := range []string{"alice", "bob"} {
		session := remoteSession(t, r, name)
		session.SetStore(store)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range perUser {
				if _, err := session.Execute("configure terminal"); err != nil {
					t.Error(err)
					return
				}
				if _, err := session.Execute(fmt.Sprintf("task new %s %d", name, i)); err != nil {
					t.Error(err)
					return
				}
				if _, err := session.Execute("end"); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	running := r.Running()
	if len(running.Tasks) != 2*perUser {
		t.Fatalf("tasks = %d, want %d", len(running.Tasks), 2*perUser)
	}
	if got := store.last(); len(got.Tasks) != 2*perUser || !reflect.DeepEqual(got.Tasks, r.Startup().Tasks) {
		t.Fatalf("last autosave stored %d tasks", len(got.Tasks))
	}
	if r.Dirty() {
		t.Fatal("running and startup configurations diverged")
	}
	messages, err := logger.Read()
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(messages, "\n")
	for _, task := range running.Tasks {
		want := fmt.Sprintf("Task %d created [user: %q]", task.ID, task.Owner)
		if !strings.Contains(joined, want) {
			t.Errorf("missing correctly attributed audit event %q", want)
		}
	}
}

func TestSessionResourceLocks(t *testing.T) {
	r := multiUserRuntime(t)
	setup := New(r, "v1")
	execute(t, setup, "conf t", "user admin2", "privilege admin", "exit",
		"task new First", "project home", "exit", "task new Second", "project home", "end")
	first, second := remoteSession(t, r, "admin"), remoteSession(t, r, "admin2")
	defer first.Close()
	defer second.Close()

	execute(t, first, "use project home")
	joined, err := second.Execute("use project HOME")
	if err != nil || !strings.Contains(joined.Output, "also open by admin") ||
		second.Prompt() != "NATT(project-home)*# " {
		t.Fatalf("shared project: %+v, %v, prompt %q", joined, err, second.Prompt())
	}
	execute(t, first, "description First")
	if _, err := second.Execute("description Blocked"); err == nil || !strings.Contains(err.Error(), "admin") {
		t.Fatalf("project lock: %v", err)
	}
	if status := second.Status().Text; !strings.Contains(status, "locked by admin") {
		t.Fatalf("project lock status: %q", status)
	}
	admin := remoteSession(t, r, "admin2")
	defer admin.Close()
	execute(t, admin, "conf t")
	for _, command := range []string{"no project home", "rename project home renamed"} {
		if _, err := admin.Execute(command); err == nil || !strings.Contains(err.Error(), "admin") {
			t.Errorf("%s ignored the project lock: %v", command, err)
		}
	}
	execute(t, first, "task 1")
	execute(t, second, "description Second")
	joined, err = second.Execute("task 1")
	if err != nil || !strings.Contains(joined.Output, "being edited by admin") {
		t.Fatalf("shared task: %+v, %v, prompt %q", joined, err, second.Prompt())
	}
	if status := second.Status().Text; !strings.Contains(status, "locked by admin") {
		t.Fatalf("task lock status: %q", status)
	}
	if _, err := second.Execute("title Blocked"); err == nil || !strings.Contains(err.Error(), "admin") {
		t.Fatalf("task edit was not blocked: %v", err)
	}
	if err := second.SetTaskNotes([]string{"blocked"}); err == nil || !strings.Contains(err.Error(), "admin") {
		t.Fatalf("task notes were not blocked: %v", err)
	}
	execute(t, first, "exit")
	if _, err := second.Execute("title Stale"); err == nil || !strings.Contains(err.Error(), "reopen") {
		t.Fatalf("stale task edit was not blocked: %v", err)
	}
	execute(t, second, "exit", "task 1", "title Reopened")
	execute(t, first, "task 2", "title Independent")
	second.Close()
	execute(t, first, "exit", "task 1", "title After-disconnect")
	if got := r.Running().Tasks; got[0].Title != "After-disconnect" || got[1].Title != "Independent" {
		t.Fatalf("unexpected tasks: %+v", got)
	}
}

func TestDeletionAndRenameRespectLocksAfterConfirmation(t *testing.T) {
	r := multiUserRuntime(t)
	setup := New(r, "v1")
	execute(t, setup, "conf t", "task new First", "project home", "end")
	admin, editor := remoteSession(t, r, "admin"), remoteSession(t, r, "alice")
	defer admin.Close()
	defer editor.Close()
	execute(t, admin, "conf t")
	taskDelete, err := admin.Execute("no task 1")
	if err != nil || taskDelete.ConfirmDeleteTask != 1 {
		t.Fatalf("task deletion request: %+v, %v", taskDelete, err)
	}
	projectDelete, err := admin.Execute("no project home")
	if err != nil || projectDelete.ConfirmDeleteProject == nil {
		t.Fatalf("project deletion request: %+v, %v", projectDelete, err)
	}
	execute(t, editor, "use project home", "task 1")
	if _, err := admin.ConfirmDeleteTask(1); err == nil || !strings.Contains(err.Error(), "alice") {
		t.Fatalf("task delete confirmation ignored lock: %v", err)
	}
	if _, err := admin.ConfirmDeleteProject(projectDelete.ConfirmDeleteProject); err == nil || !strings.Contains(err.Error(), "alice") {
		t.Fatalf("project delete confirmation ignored task lock: %v", err)
	}
	if _, err := admin.Execute("no project home"); err == nil || !strings.Contains(err.Error(), "alice") {
		t.Fatalf("project deletion ignored task lock: %v", err)
	}
	if _, err := admin.Execute("rename project HOME renamed"); err == nil || !strings.Contains(err.Error(), "alice") {
		t.Fatalf("project rename ignored task lock: %v", err)
	}
	editor.Close()
	if _, err := admin.ConfirmDeleteProject(projectDelete.ConfirmDeleteProject); err != nil {
		t.Fatalf("delete after disconnect: %v", err)
	}
}

func TestSSHSessionLimitConfiguration(t *testing.T) {
	cfg, err := ParseConfig(strings.NewReader("version v1\nhostname NATT\nend\n"))
	if err != nil || cfg.SSHMaxSessions != 4 {
		t.Fatalf("legacy configuration limit: %d, %v", cfg.SSHMaxSessions, err)
	}
	r := nruntime.New(cfg)
	s := New(r, "v1")
	store := &recordingStore{}
	s.SetStore(store)
	execute(t, s, "conf t", "ssh max-sessions 7")
	for _, line := range []string{"ssh max-sessions 0", "ssh max-sessions 65", "ssh max-sessions x", "no ssh max-sessions 2"} {
		if _, err := s.Execute(line); err == nil || r.Running().SSHMaxSessions != 7 {
			t.Errorf("%q changed or accepted invalid limit: %v", line, err)
		}
	}
	restored, err := ParseConfig(strings.NewReader(Format(r.Running())))
	if err != nil || restored.SSHMaxSessions != 7 {
		t.Fatalf("persisted limit: %d, %v", restored.SSHMaxSessions, err)
	}
	execute(t, s, "end", "write memory", "conf t")
	if got := store.last().SSHMaxSessions; got != 7 {
		t.Fatalf("saved limit = %d, want 7", got)
	}
	execute(t, s, "no ssh max-sessions")
	if got := r.Running().SSHMaxSessions; got != 4 {
		t.Fatalf("reset limit = %d, want 4", got)
	}
}

func TestInteractiveAdmissionRechecksAuthorization(t *testing.T) {
	r := multiUserRuntime(t)
	s := remoteSession(t, r, "admin")
	defer s.Close()
	if err := s.StartInteractiveAuthorized(func() bool { return false }); err == nil || r.InteractiveCount() != 0 {
		t.Fatalf("unauthorized session was admitted: %v", err)
	}
	if err := s.StartInteractiveAuthorized(func() bool { return true }); err != nil || r.InteractiveCount() != 1 {
		t.Fatalf("authorized session was rejected: %v", err)
	}
}

type configFlash struct {
	FlashStore
	cfg model.Config
}

func (f configFlash) Load(string) (model.Config, error) { return f.cfg.Clone(), nil }

func TestConfigurationReplacementRequiresSoleSession(t *testing.T) {
	r := multiUserRuntime(t)
	admin, other := remoteSession(t, r, "admin"), remoteSession(t, r, "bob")
	defer admin.Close()
	defer other.Close()
	admin.SetStore(&recordingStore{})
	admin.SetFlashStore(configFlash{cfg: r.Running()})
	if err := admin.StartInteractive(); err != nil {
		t.Fatal(err)
	}
	execute(t, admin, "conf t", "hostname dirty", "end")
	reload, err := admin.Execute("reload")
	if err != nil || !reload.ConfirmReload {
		t.Fatalf("reload request: %+v, %v", reload, err)
	}
	var pending []*FlashConfirmation
	for _, command := range []string{"copy flash:backup running-config", "copy flash:backup startup-config"} {
		result, err := admin.Execute(command)
		if err != nil || result.ConfirmFlash == nil {
			t.Fatalf("%s: %+v, %v", command, result, err)
		}
		pending = append(pending, result.ConfirmFlash)
	}
	if err := other.StartInteractive(); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"reload", "copy flash:backup running-config", "copy flash:backup startup-config"} {
		if _, err := admin.Execute(command); err == nil || !strings.Contains(err.Error(), "other sessions") {
			t.Errorf("%s was not blocked: %v", command, err)
		}
	}
	if _, err := admin.ConfirmReload(); err == nil || !strings.Contains(err.Error(), "other sessions") {
		t.Fatalf("reload confirmation was not blocked: %v", err)
	}
	for _, confirmation := range pending {
		if _, err := admin.ConfirmFlash(confirmation); err == nil || !strings.Contains(err.Error(), "other sessions") {
			t.Fatalf("flash confirmation was not blocked: %v", err)
		}
	}
	if r.Running().Hostname != "dirty" {
		t.Fatal("blocked operation changed configuration")
	}
	other.Close()
	if _, err := admin.ConfirmReload(); err != nil || r.Running().Hostname == "dirty" {
		t.Fatalf("reload after disconnect: %v", err)
	}
}

type themeFlash struct{ FlashStore }

func (themeFlash) LoadTheme(path string) (map[string]string, error) {
	if path != "flash:themes/mine.theme" {
		return nil, fmt.Errorf("no such theme")
	}
	return map[string]string{"prompt-hostname": "#123456"}, nil
}

func TestUserThemeOverridesAndIsLimitedToSelf(t *testing.T) {
	flash := themeFlash{}
	r := multiUserRuntime(t)
	store := &recordingStore{}
	admin := remoteSession(t, r, "admin")
	admin.SetStore(store)
	execute(t, admin, "write memory")
	alice := remoteSession(t, r, "alice")
	alice.SetFlashStore(flash)
	alice.SetStore(store)
	before := alice.Colors()
	execute(t, alice, "configure terminal", "user alice", "theme flash:themes/mine.theme")
	if got := alice.Colors().Palette["prompt-hostname"]; got != "#123456" || got == before.Palette["prompt-hostname"] {
		t.Fatalf("prompt color = %q (before %q)", got, before.Palette["prompt-hostname"])
	}
	if got := remoteSession(t, r, "bob").Colors().Palette["prompt-hostname"]; got != before.Palette["prompt-hostname"] {
		t.Fatalf("bob's prompt color changed to %q", got)
	}
	if got := auth.FindUser(store.last(), "alice").Theme; got != "flash:themes/mine.theme" {
		t.Fatalf("saved theme = %q", got)
	}
	execute(t, alice, "exit")
	if _, err := alice.Execute("user bob"); !errors.Is(err, errPermission) {
		t.Fatalf("editing another user: %v", err)
	}
	execute(t, alice, "user alice", "no theme")
	if got := alice.Colors().Palette["prompt-hostname"]; got != before.Palette["prompt-hostname"] {
		t.Fatalf("prompt after no theme = %q", got)
	}
}

func TestChatModePreservesTaskContext(t *testing.T) {
	r := multiUserRuntime(t)
	if err := r.Update(func(cfg *model.Config) error {
		cfg.Users = append(cfg.Users, model.User{Name: "users", Privilege: model.PrivilegeReadOnly})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	admin := remoteSession(t, r, "admin")
	alice := remoteSession(t, r, "alice")
	namedUsers := remoteSession(t, r, "users")
	viewer := remoteSession(t, r, "admin")
	for _, s := range []*Session{admin, alice, namedUsers} {
		if err := s.StartInteractive(); err != nil {
			t.Fatal(err)
		}
		defer s.Close()
	}
	defer viewer.Close()
	execute(t, admin, "conf t", "task new Example", "project home", "end", "use project home", "task 1")
	execute(t, viewer, "use project home", "task 1")
	originalPrompt := admin.Prompt()

	if !admin.CanExecute("chat alice ") || admin.InChat() {
		t.Fatal("chat command preview entered chat mode")
	}
	if _, err := admin.Execute("chat bob"); err == nil || admin.InChat() {
		t.Fatalf("offline chat entry: %v", err)
	}
	execute(t, admin, "chat ALICE")
	if !admin.InChat() || !strings.Contains(admin.Prompt(), "(chat-alice)") {
		t.Fatalf("chat prompt: %q", admin.Prompt())
	}
	if status := admin.Status().Text; !strings.Contains(status, "editing task 1") {
		t.Fatalf("task status lost: %q", status)
	}
	if _, err := viewer.Execute("title Changed"); err == nil || !strings.Contains(err.Error(), "being edited") {
		t.Fatalf("task lock lost during chat: %v", err)
	}
	for _, line := range []string{`hello "alice`, "password ? # !", "exit please"} {
		execute(t, admin, line)
		select {
		case message := <-alice.ChatMessages():
			if message.Text != line {
				t.Fatalf("message = %q, want %q", message.Text, line)
			}
		default:
			t.Fatal("chat message was not delivered")
		}
	}
	for _, line := range []string{"hello\x1b", strings.Repeat("x", maxChatMessageBytes+1)} {
		if _, err := admin.Execute(line); err == nil || !admin.InChat() {
			t.Fatalf("invalid chat input accepted or left chat: %v", err)
		}
	}
	alice.Close()
	if _, err := admin.Execute("are you there?"); err == nil || !strings.Contains(err.Error(), "not online") || !admin.InChat() {
		t.Fatalf("offline delivery: %v", err)
	}
	execute(t, admin, "exit")
	if admin.InChat() || admin.Prompt() != originalPrompt {
		t.Fatalf("context not restored: %q, want %q", admin.Prompt(), originalPrompt)
	}
	execute(t, admin, "title Updated")
	if got := r.Running().Tasks[0].Title; got != "Updated" {
		t.Fatalf("task edit after chat: %q", got)
	}

	list, err := admin.Execute("chat users")
	if err != nil || !strings.Contains(list.Output, "Online sessions:") || admin.InChat() {
		t.Fatalf("chat users: %q, %v", list.Output, err)
	}
	execute(t, admin, `  chat "users"`, "hello")
	select {
	case message := <-namedUsers.ChatMessages():
		if message.Text != "hello" {
			t.Fatalf("message to users: %+v", message)
		}
	default:
		t.Fatal("message to users was not delivered")
	}
	execute(t, admin, "exit")
}

func TestChatMuteAcrossSessions(t *testing.T) {
	r := multiUserRuntime(t)
	if err := r.Update(func(cfg *model.Config) error {
		cfg.SSHMaxSessions = 5
		cfg.Users = append(cfg.Users, model.User{Name: "mute", Privilege: model.PrivilegeReadOnly})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	admin := remoteSession(t, r, "admin")
	secondAdmin := remoteSession(t, r, "admin")
	alice := remoteSession(t, r, "alice")
	secondAlice := remoteSession(t, r, "alice")
	bob := remoteSession(t, r, "bob")
	for _, s := range []*Session{admin, secondAdmin, alice, secondAlice, bob} {
		if err := s.StartInteractive(); err != nil {
			t.Fatal(err)
		}
		defer s.Close()
	}
	if !alice.CanExecute("chat mute admin ") || alice.CanExecute("chat mute admin extra ") {
		t.Fatal("mute command preview has incorrect syntax")
	}
	execute(t, admin, "chat alice before mute")
	for _, s := range []*Session{alice, secondAlice} {
		select {
		case <-s.ChatMessages():
		default:
			t.Fatal("command preview changed the mute list")
		}
	}
	if _, err := alice.Execute("chat mute missing"); err == nil {
		t.Fatal("muted a nonexistent user")
	}
	execute(t, alice, "chat mute ADMIN")
	execute(t, secondAlice, "chat mute admin")
	for _, s := range []*Session{admin, secondAdmin} {
		if _, err := s.Execute("chat alice blocked"); !errors.Is(err, nruntime.ErrChatMuted) ||
			!strings.Contains(err.Error(), "alice has muted you") {
			t.Fatalf("sender was not notified of mute: %v", err)
		}
	}
	execute(t, admin, "chat alice")
	if _, err := admin.Execute("blocked in chat mode"); !errors.Is(err, nruntime.ErrChatMuted) || !admin.InChat() {
		t.Fatalf("chat-mode mute: %v", err)
	}
	execute(t, admin, "exit")
	for _, s := range []*Session{alice, secondAlice} {
		select {
		case message := <-s.ChatMessages():
			t.Fatalf("muted message delivered: %+v", message)
		default:
		}
	}
	execute(t, bob, "chat alice not muted")
	for _, s := range []*Session{alice, secondAlice} {
		select {
		case message := <-s.ChatMessages():
			if message.Text != "not muted" {
				t.Fatalf("wrong message: %+v", message)
			}
		default:
			t.Fatal("unmuted sender's message not delivered")
		}
	}
	alice.Close()
	secondAlice.Close()
	alice = remoteSession(t, r, "alice")
	secondAlice = remoteSession(t, r, "alice")
	for _, s := range []*Session{alice, secondAlice} {
		if err := s.StartInteractive(); err != nil {
			t.Fatal(err)
		}
		defer s.Close()
	}
	if _, err := admin.Execute("chat alice still muted"); !errors.Is(err, nruntime.ErrChatMuted) {
		t.Fatalf("mute did not apply to a new session: %v", err)
	}
	execute(t, secondAlice, "chat unmute AdMiN")
	execute(t, admin, "chat alice restored")
	for _, s := range []*Session{alice, secondAlice} {
		select {
		case message := <-s.ChatMessages():
			if message.Text != "restored" {
				t.Fatalf("wrong message after unmute: %+v", message)
			}
		default:
			t.Fatal("message not delivered after unmute")
		}
	}
	if _, err := alice.Execute("chat mute admin extra"); err == nil {
		t.Fatal("mute accepted extra arguments")
	}
	execute(t, alice, "chat mute carol")
	bob.Close()
	carol := remoteSession(t, r, "carol")
	if err := carol.StartInteractive(); err != nil {
		t.Fatal(err)
	}
	if _, err := carol.Execute("chat alice hello"); !errors.Is(err, nruntime.ErrChatMuted) {
		t.Fatalf("mute did not apply to previously offline user: %v", err)
	}
	carol.Close()
	execute(t, alice, "chat unmute carol")
	namedMute := remoteSession(t, r, "mute")
	if err := namedMute.StartInteractive(); err != nil {
		t.Fatal(err)
	}
	defer namedMute.Close()
	execute(t, admin, `chat "mute" hello`)
	select {
	case message := <-namedMute.ChatMessages():
		if message.Text != "hello" {
			t.Fatalf("message to mute: %+v", message)
		}
	default:
		t.Fatal("quoted user mute did not receive message")
	}
}

func TestChatCannotTargetOwnAccount(t *testing.T) {
	r := multiUserRuntime(t)
	if err := r.Update(func(cfg *model.Config) error {
		cfg.SSHMaxSessions = 5
		cfg.Users = append(cfg.Users, model.User{Name: "users", Privilege: model.PrivilegeReadOnly})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	alice := remoteSession(t, r, "alice")
	secondAlice := remoteSession(t, r, "alice")
	local := New(r, "v1")
	local.SetLocalUser("ALICE")
	bob := remoteSession(t, r, "bob")
	namedUsers := remoteSession(t, r, "users")
	for _, s := range []*Session{alice, secondAlice, local, bob, namedUsers} {
		if err := s.StartInteractive(); err != nil {
			t.Fatal(err)
		}
		defer s.Close()
	}
	for _, sender := range []*Session{alice, secondAlice, local} {
		for _, line := range []string{"chat alice", "chat ALICE hello", `chat "Alice" hello`} {
			if sender.CanExecute(line + " ") {
				t.Errorf("preview accepted self-chat %q", line)
			}
			if _, err := sender.Execute(line); !errors.Is(err, nruntime.ErrChatSelf) || sender.InChat() {
				t.Errorf("self-chat %q: %v", line, err)
			}
		}
		for _, choice := range sender.Complete("chat a") {
			if strings.EqualFold(choice, "alice") {
				t.Errorf("self offered as a chat recipient: %q", choice)
			}
		}
	}
	alice.chatRecipient = "ALICE"
	if _, err := alice.Execute("message"); !errors.Is(err, nruntime.ErrChatSelf) || !alice.InChat() {
		t.Fatalf("self-chat message in chat mode: %v", err)
	}
	execute(t, alice, "exit")
	for _, s := range []*Session{alice, secondAlice, local} {
		select {
		case message := <-s.ChatMessages():
			t.Fatalf("self-chat was delivered: %+v", message)
		default:
		}
	}
	execute(t, bob, "chat alice hello")
	for _, s := range []*Session{alice, secondAlice, local} {
		select {
		case message := <-s.ChatMessages():
			if message.Text != "hello" {
				t.Fatalf("unexpected message: %+v", message)
			}
		default:
			t.Fatal("message to another user was not delivered")
		}
	}
	if result, err := namedUsers.Execute("chat users"); err != nil || !strings.Contains(result.Output, "Online sessions:") {
		t.Fatalf("chat users command: %q, %v", result.Output, err)
	}
	for _, line := range []string{`chat "users"`, `chat "USERS" hello`, "chat users hello"} {
		if _, err := namedUsers.Execute(line); !errors.Is(err, nruntime.ErrChatSelf) || namedUsers.InChat() {
			t.Errorf("self-chat to user named users, %q: %v", line, err)
		}
	}
}

func TestChatOnlineSessions(t *testing.T) {
	r := multiUserRuntime(t)
	if err := r.Update(func(cfg *model.Config) error {
		cfg.SSHMaxSessions = 5
		cfg.Users = append(cfg.Users, model.User{Name: "users", Privilege: model.PrivilegeReadOnly})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	admin := remoteSession(t, r, "admin")
	alice := remoteSession(t, r, "alice")
	secondAlice := remoteSession(t, r, "alice")
	carol := remoteSession(t, r, "carol")
	namedUsers := remoteSession(t, r, "users")
	for i, session := range []*Session{admin, alice, secondAlice, carol, namedUsers} {
		session.SetSessionLabel(fmt.Sprintf("SSH-%02d", i+1))
		if err := session.StartInteractive(); err != nil {
			t.Fatal(err)
		}
		defer session.Close()
	}
	list, err := carol.Execute("chat users")
	if err != nil || list.Output != "Online sessions:\n  admin (SSH-01)\n  alice (SSH-02)\n  alice (SSH-03)\n  carol (SSH-04)\n  users (SSH-05)\n" {
		t.Fatalf("online sessions: %q, %v", list.Output, err)
	}
	if got := admin.Complete("chat a"); !reflect.DeepEqual(got, []string{"alice"}) {
		t.Fatalf("online user completions: %v", got)
	}
	if !admin.CanExecute(`chat alice "Hello there" `) {
		t.Fatal("chat command not recognized by contextual help")
	}
	select {
	case message := <-alice.ChatMessages():
		t.Fatalf("command preview sent a message: %+v", message)
	default:
	}
	beforeSend := time.Now()
	result, err := admin.Execute(`chat ALICE "Hello there"`)
	afterSend := time.Now()
	if err != nil || result.Output != "Message sent to ALICE.\n" {
		t.Fatalf("send: %q, %v", result.Output, err)
	}
	for _, session := range []*Session{alice, secondAlice} {
		select {
		case message := <-session.ChatMessages():
			if message.From.Name != "admin" || message.From.Label != "SSH-01" || message.Text != "Hello there" ||
				message.ShowSession || message.SentAt.Before(beforeSend) || message.SentAt.After(afterSend) {
				t.Fatalf("unexpected message: %+v", message)
			}
		default:
			t.Fatal("online session did not receive the message")
		}
	}
	if _, err := alice.Execute("chat admin Multiple sessions"); err != nil {
		t.Fatal(err)
	}
	if message := <-admin.ChatMessages(); !message.ShowSession || message.From.Label != "SSH-02" {
		t.Fatalf("sender session not distinguished: %+v", message)
	}
	if _, err := carol.Execute("chat admin Read-only users can chat"); err != nil {
		t.Fatalf("read-only sender: %v", err)
	}
	<-admin.ChatMessages()
	if _, err := admin.Execute("chat users hello"); err != nil {
		t.Fatalf("send to user named users: %v", err)
	}
	if message := <-namedUsers.ChatMessages(); message.Text != "hello" {
		t.Fatalf("message to user named users: %+v", message)
	}
	for _, line := range []string{
		`chat bob hello`, `chat alice ""`, `chat alice "\x1b[2J"`,
		"chat alice " + strings.Repeat("x", maxChatMessageBytes+1),
	} {
		if _, err := admin.Execute(line); err == nil {
			t.Errorf("invalid or offline chat accepted: %q", line)
		}
	}
	for i := 0; i < 64; i++ {
		if _, err := admin.Execute("chat alice queued"); err != nil {
			t.Fatalf("queue message %d: %v", i, err)
		}
	}
	<-alice.ChatMessages()
	if _, err := admin.Execute("chat alice overflow"); err == nil || !strings.Contains(err.Error(), "full") {
		t.Fatalf("full queue did not reject message: %v", err)
	}
	for i := 0; i < 63; i++ {
		<-alice.ChatMessages()
	}
	select {
	case message := <-alice.ChatMessages():
		t.Fatalf("message partially delivered despite full queue: %+v", message)
	default:
	}
	alice.Close()
	secondAlice.Close()
	if _, err := admin.Execute("chat alice offline"); err == nil || !strings.Contains(err.Error(), "not online") {
		t.Fatalf("offline recipient: %v", err)
	}
}
