package storage

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/model"
)

func TestFlashCopyPreservesFiles(t *testing.T) {
	flash := Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.Ensure(); err != nil {
		t.Fatal(err)
	}
	source := []byte("! original comment\r\nnot a configuration\x00\n")
	if err := os.WriteFile(filepath.Join(flash.Directory, "source.config"), source, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := flash.Copy("source", "destination", false); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(flash.Directory, "destination.config")
	if got, err := os.ReadFile(target); err != nil || string(got) != string(source) {
		t.Fatalf("copied contents: %q, %v", got, err)
	}
	if info, err := os.Stat(target); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("copied file permissions: %v, %v", info, err)
	}
	if err := os.WriteFile(filepath.Join(flash.Directory, "source.config"), []byte("updated\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := flash.Copy("source", "destination", false); err == nil {
		t.Fatal("unconfirmed overwrite succeeded")
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != string(source) {
		t.Fatalf("unconfirmed overwrite changed target: %q, %v", got, err)
	}
	if err := flash.Copy("source", "destination", true); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "updated\n" {
		t.Fatalf("confirmed overwrite: %q, %v", got, err)
	}
	for _, tt := range []struct{ source, destination string }{
		{"source", "source.config"}, {"../outside", "new"}, {"/etc/passwd", "new"},
		{"source", "../outside"}, {"source", "/etc/passwd"}, {"source", "startup-config"},
	} {
		if err := flash.Copy(tt.source, tt.destination, true); err == nil {
			t.Errorf("accepted copy %q to %q", tt.source, tt.destination)
		}
	}
}

func TestFlashBackupLifecycle(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "flash")
	flash := Flash{Directory: dir}
	cfg := model.Config{Version: "v1", Hostname: "LAB"}
	cfg.Normalize()
	if entries, err := flash.List(); err != nil || len(entries) != 0 {
		t.Fatalf("empty flash: %v, %v", entries, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("listing created the flash directory: %v", err)
	}
	if err := flash.Save("backup", cfg, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "backup.config")
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("backup permissions: %v, %v", info, err)
	}
	if got, err := flash.Load("backup"); err != nil || !reflect.DeepEqual(got, cfg) {
		t.Fatalf("load backup: %+v, %v", got, err)
	}
	changed := cfg
	changed.Hostname = "OTHER"
	if err := flash.Save("backup.config", changed, false); err == nil {
		t.Fatal("unconfirmed overwrite succeeded")
	}
	if got, err := flash.Load("backup"); err != nil || got.Hostname != "LAB" {
		t.Fatalf("failed overwrite changed backup: %+v, %v", got, err)
	}
	if err := flash.Save("backup.config", changed, true); err != nil {
		t.Fatal(err)
	}
	entries, err := flash.List()
	if err != nil || len(entries) != 1 || entries[0].Name != "backup.config" || entries[0].Size == 0 {
		t.Fatalf("flash listing: %+v, %v", entries, err)
	}
	if err := flash.Delete("backup.config"); err != nil {
		t.Fatal(err)
	}
	if exists, err := flash.Exists("backup"); err != nil || exists {
		t.Fatalf("deleted backup: %v, %v", exists, err)
	}
}

func TestFlashListsDirectories(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "flash")
	flash := Flash{Directory: dir}
	if err := flash.Ensure(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"themes", "custom folder"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "backup.config"), []byte("backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ignored.txt"), []byte("ignored"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "themes"), filepath.Join(dir, "link")); err != nil && runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	entries, err := flash.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 || entries[0].Name != "backup.config" || entries[0].IsDir || entries[0].Size != 6 ||
		entries[1].Name != "custom folder" || !entries[1].IsDir ||
		entries[2].Name != "themes" || !entries[2].IsDir {
		t.Fatalf("flash listing = %+v", entries)
	}
}

func TestFlashDirectoryConfinement(t *testing.T) {
	base := t.TempDir()
	flash := Flash{Directory: filepath.Join(base, "flash")}
	if err := flash.Ensure(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(flash.Directory, "a", "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside")
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(flash.Directory, "a", "link")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
	for _, path := range []string{"flash:../outside/", "flash:a/../../outside/", "flash:a/link/", "flash:a/link/nested/", "flash:/a/"} {
		if _, err := flash.ListDirectory(path); err == nil {
			t.Errorf("listed invalid or linked directory %q", path)
		}
	}
	entries, err := flash.ListDirectory("flash:a/")
	if err != nil || len(entries) != 1 || entries[0].Name != "nested" || !entries[0].IsDir {
		t.Fatalf("directory contents = %+v, %v", entries, err)
	}
}

func TestFlashRejectsExternalPathsAndLinks(t *testing.T) {
	dir := t.TempDir()
	flash := Flash{Directory: filepath.Join(dir, "flash")}
	cfg := model.Config{Version: "v1", Hostname: "LAB"}
	for _, name := range []string{"", "../outside", "/etc/passwd", `..\outside`, `C:\Windows\file`, "bad.txt", ".hidden", "flash:backup"} {
		if err := flash.Save(name, cfg, false); err == nil {
			t.Errorf("saved invalid name %q", name)
		}
		if _, err := flash.Load(name); err == nil {
			t.Errorf("loaded invalid name %q", name)
		}
		if _, err := flash.Read(name); err == nil {
			t.Errorf("read invalid name %q", name)
		}
		if err := flash.Delete(name); err == nil {
			t.Errorf("deleted invalid name %q", name)
		}
	}
	if err := os.Mkdir(flash.Directory, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dir, "outside.config")
	original := []byte("version v1\nhostname OUTSIDE\nend\n")
	if err := os.WriteFile(outside, original, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(flash.Directory, "link.config")
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink unavailable: %v", err)
		}
		t.Fatal(err)
	}
	if _, err := flash.Load("link.config"); err == nil {
		t.Fatal("loaded an external symlink")
	}
	if _, err := flash.Read("link.config"); err == nil {
		t.Fatal("read an external symlink")
	}
	if err := flash.Save("link.config", cfg, true); err == nil {
		t.Fatal("overwrote an external symlink")
	}
	if err := flash.Delete("link.config"); err == nil {
		t.Fatal("deleted an external symlink")
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != string(original) {
		t.Fatalf("external file changed: %q, %v", data, err)
	}
	if entries, err := flash.List(); err != nil || len(entries) != 0 {
		t.Fatalf("symlink was listed: %+v, %v", entries, err)
	}
	if err := flash.Save("safe", cfg, false); err != nil {
		t.Fatal(err)
	}
	if err := flash.Copy("link", "copy", false); err == nil {
		t.Fatal("copied an external symlink")
	}
	if err := flash.Copy("safe", "link", true); err == nil {
		t.Fatal("copied onto an external symlink")
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != string(original) {
		t.Fatalf("copy changed external file: %q, %v", data, err)
	}
}

func TestFlashRejectsInsecureDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits are not available")
	}

	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (Flash{Directory: dir}).List(); err == nil || !strings.Contains(err.Error(), "group or others") {
		t.Fatalf("insecure directory accepted: %v", err)
	}
}

func TestFlashRejectsInvalidBackups(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "flash")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	flash := Flash{Directory: dir}
	if err := os.Mkdir(filepath.Join(dir, "folder.config"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "invalid.config"), []byte("not a configuration\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := flash.Load("invalid"); err == nil {
		t.Fatal("invalid configuration accepted")
	}
	if content, err := flash.Read("invalid"); err != nil || content != "not a configuration\n" {
		t.Fatalf("reading invalid configuration: %q, %v", content, err)
	}
	if _, err := flash.Exists("folder"); err == nil {
		t.Fatal("directory accepted as a backup")
	}
	if err := flash.Delete("folder"); err == nil {
		t.Fatal("directory deleted as a backup")
	}
	if _, err := flash.Read("folder"); err == nil {
		t.Fatal("directory read as a backup")
	}
}

func TestFlashStartupIsProtected(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "flash")
	flash := Flash{Directory: dir}
	startup := FlashStartup{Flash: flash}
	cfg := model.Config{Version: "v1", Hostname: "FIRST"}
	if err := startup.Initialize(cfg); err != nil {
		t.Fatal(err)
	}
	changed := cfg
	changed.Hostname = "SECOND"
	if err := startup.Initialize(changed); err == nil {
		t.Fatal("initialization overwrote startup")
	}
	if err := flash.Delete("startup-config"); err == nil {
		t.Fatal("startup deleted as a backup")
	}
	if err := flash.Save("startup-config", changed, true); err == nil {
		t.Fatal("startup overwritten as a backup")
	}
	if err := startup.Save(changed); err != nil {
		t.Fatal(err)
	}
	if got, err := startup.Load(); err != nil || got.Hostname != "SECOND" {
		t.Fatalf("startup update: %+v, %v", got, err)
	}
	entries, err := flash.List()
	if err != nil || len(entries) != 1 || entries[0].Name != "startup-config" {
		t.Fatalf("startup listing: %+v, %v", entries, err)
	}
}

func TestFlashStartupRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside")
	original := []byte("version v1\nhostname OUTSIDE\nend\n")
	if err := os.WriteFile(outside, original, 0o600); err != nil {
		t.Fatal(err)
	}
	flashDir := filepath.Join(dir, "flash")
	if err := os.Mkdir(flashDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(flashDir, "startup-config")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink unavailable: %v", err)
		}
		t.Fatal(err)
	}
	startup := FlashStartup{Flash: Flash{Directory: flashDir}}
	if _, err := startup.Load(); err == nil {
		t.Fatal("loaded a symlink as startup")
	}
	if _, err := (Flash{Directory: flashDir}).Read("startup-config"); err == nil {
		t.Fatal("read a symlink as startup")
	}
	if err := startup.Save(model.Config{Version: "v1", Hostname: "OTHER"}); err == nil {
		t.Fatal("overwrote a symlink as startup")
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != string(original) {
		t.Fatalf("external file changed: %q, %v", data, err)
	}
}
