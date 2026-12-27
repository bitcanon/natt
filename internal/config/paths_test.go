package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUserPaths(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("APPDATA", filepath.Join(dir, "config"))
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	paths, err := UserPaths()
	if err != nil {
		t.Fatal(err)
	}
	wantDir := filepath.Join(base, "natt")
	if paths.Directory != wantDir ||
		paths.LegacyStartupConfig != filepath.Join(wantDir, "startup.config") ||
		paths.Backups != filepath.Join(wantDir, "backups") ||
		paths.Saved != filepath.Join(wantDir, "saved") {
		t.Fatalf("unexpected paths: %#v", paths)
	}
	if _, err := os.Stat(wantDir); !os.IsNotExist(err) {
		t.Fatalf("path resolution should not create files: %v", err)
	}
}
