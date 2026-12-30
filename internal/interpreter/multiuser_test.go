package interpreter

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

type recordingStore struct {
	mu    sync.Mutex
	saved []model.Config
}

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
		"user admin", "privilege admin", "exit",
		"user alice", "privilege user", "exit",
		"user bob", "privilege user", "exit",
		"user carol", "privilege read-only", "exit",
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
	for _, line := range []string{"write memory", "reload", "copy running-config startup-config", "dir flash:"} {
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

	execute(t, alice, "exit")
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
}

type themeFlash struct{ FlashStore }

func (themeFlash) LoadTheme(path string) (map[string]string, error) {
	if path != "flash:themes/mine.theme" {
		return nil, fmt.Errorf("no such theme")
	}
	return map[string]string{"prompt": "#123456"}, nil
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
	if got := alice.Colors().Palette["prompt"]; got != "#123456" || got == before.Palette["prompt"] {
		t.Fatalf("prompt color = %q (before %q)", got, before.Palette["prompt"])
	}
	if got := remoteSession(t, r, "bob").Colors().Palette["prompt"]; got != before.Palette["prompt"] {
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
	if got := alice.Colors().Palette["prompt"]; got != before.Palette["prompt"] {
		t.Fatalf("prompt after no theme = %q", got)
	}
}
