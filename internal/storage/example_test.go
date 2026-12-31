package storage

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/model"
)

func TestExamplePreservedAndLoaded(t *testing.T) {
	flash := Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	cfg := model.Default()
	cfg.Version = "test"
	cfg.Hostname = "EXAMPLE"
	if err := flash.EnsureExample(cfg); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(flash.Directory, "example", "startup.config")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), "hostname EXAMPLE", "hostname EDITED", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := flash.EnsureExample(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := flash.LoadExample()
	if err != nil || loaded.Hostname != "EDITED" {
		t.Fatalf("edited example = %+v, %v", loaded, err)
	}
}

func TestClearManagedDoesNotFollowDirectoryLinks(t *testing.T) {
	flash := Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.Ensure(); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	sentinel := filepath.Join(outside, "keep")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"themes", "example"} {
		if err := os.Symlink(outside, filepath.Join(flash.Directory, name)); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlink unavailable: %v", err)
			}
			t.Fatal(err)
		}
	}
	cfg := model.Default()
	cfg.Version = "test"
	if err := flash.EnsureExample(cfg); err == nil {
		t.Fatal("accepted symlinked example directory")
	}
	if err := flash.ClearManaged(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "keep" {
		t.Fatalf("outside file changed: %q, %v", data, err)
	}
}
