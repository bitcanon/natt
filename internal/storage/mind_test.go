package storage

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/mind"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func capture(t *testing.T, s *MindStore, user, text string) {
	t.Helper()
	err := s.UpdateMind(user, func(d *model.MindData) error {
		_, err := mind.Capture(d, text, "", time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMindStorePersistsPerUser(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mind")
	store := &MindStore{Directory: dir}
	if d, err := store.ReadMind("alice"); err != nil || len(d.Entries) != 0 || d.NextID != 1 {
		t.Fatalf("empty store: %+v, %v", d, err)
	}
	capture(t, store, "alice", "call the electrician")
	capture(t, store, "alice", "plan holiday")
	capture(t, store, "Bob", "secret")
	capture(t, store, "", "console note")

	reopened := &MindStore{Directory: dir}
	alice, err := reopened.ReadMind("ALICE")
	if err != nil || len(alice.Entries) != 2 || alice.Entries[1].ID != 2 {
		t.Fatalf("alice: %+v, %v", alice, err)
	}
	if bob, _ := reopened.ReadMind("bob"); len(bob.Entries) != 1 || bob.Entries[0].Title != "secret" {
		t.Fatalf("bob: %+v", bob)
	}
	if console, _ := reopened.ReadMind(""); len(console.Entries) != 1 {
		t.Fatalf("console: %+v", console)
	}
	if _, err := os.Stat(filepath.Join(dir, "user-alice.conf.bak")); err != nil {
		t.Fatalf("no backup of previous version: %v", err)
	}
}

func TestMindStorePrivatePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions")
	}
	dir := filepath.Join(t.TempDir(), "mind")
	store := &MindStore{Directory: dir}
	capture(t, store, "alice", "private")
	capture(t, store, "alice", "still private")
	check := func(path string, want os.FileMode) {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s: mode %v, want %v", path, info.Mode().Perm(), want)
		}
	}
	file := filepath.Join(dir, "user-alice.conf")
	check(dir, 0o700)
	check(file, 0o600)
	check(file+".bak", 0o600)

	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadMind("alice"); err != nil {
		t.Fatal(err)
	}
	check(file, 0o600)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".mind-") {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}
}

func TestMindStoreFailureKeepsData(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mind")
	store := &MindStore{Directory: dir}
	capture(t, store, "alice", "keep me")
	if err := store.UpdateMind("alice", func(d *model.MindData) error {
		d.Entries = nil
		return os.ErrInvalid
	}); err == nil {
		t.Fatal("update error was swallowed")
	}
	if d, _ := store.ReadMind("alice"); len(d.Entries) != 1 {
		t.Fatalf("failed update changed data: %+v", d)
	}
	path := filepath.Join(dir, "user-alice.conf")
	if err := os.WriteFile(path, []byte("garbage\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadMind("alice"); err == nil {
		t.Fatal("corrupt file was accepted")
	}
	if err := store.UpdateMind("alice", func(*model.MindData) error { return nil }); err == nil {
		t.Fatal("corrupt file would be overwritten")
	}
	if got, _ := os.ReadFile(path); string(got) != "garbage\n" {
		t.Fatalf("corrupt file was modified: %q", got)
	}
}

func TestMindFileNameCannotEscape(t *testing.T) {
	seen := map[string]string{}
	for _, user := range []string{"", "alice", "a.b", "a_b", "../x", "a/b", `a\b`, "Ünï", ".."} {
		name := mindFileName(user)
		if name != filepath.Base(name) || strings.HasPrefix(name, ".") {
			t.Errorf("%q maps to unsafe %q", user, name)
		}
		if other, dup := seen[name]; dup {
			t.Errorf("%q and %q share %q", user, other, name)
		}
		seen[name] = user
	}
}

func TestMindSessionSurvivesRestart(t *testing.T) {
	store := &MindStore{Directory: filepath.Join(t.TempDir(), "mind")}
	newSession := func() *interpreter.Session {
		s := interpreter.New(nruntime.New(model.Default()), "v1")
		s.SetMindStore(store)
		return s
	}
	first := newSession()
	for _, line := range []string{"mind", "capture Call the electrician", "capture", "Will it cost too much?", "2"} {
		if _, err := first.Execute(line); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
	}
	second := newSession()
	if _, err := second.Execute("mind"); err != nil {
		t.Fatal(err)
	}
	result, err := second.Execute("inbox")
	if err != nil || !strings.Contains(result.Output, "Call the electrician") || !strings.Contains(result.Output, "worry") {
		t.Fatalf("inbox after restart: %q, %v", result.Output, err)
	}
}
