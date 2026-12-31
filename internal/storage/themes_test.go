package storage

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/model"
	themefiles "github.com/bitcanon/natt/themes"
)

func TestThemeSeedingAndUserFiles(t *testing.T) {
	flash := Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	dir := filepath.Join(flash.Directory, "themes")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	custom := "color prompt-hostname #123456\n"
	if err := os.WriteFile(filepath.Join(dir, "natt.theme"), []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "natt.theme")); err != nil || string(got) != custom {
		t.Fatalf("seeding overwrote user theme: %q, %v", got, err)
	}
	source, err := themefiles.Files.ReadFile("natt-dark.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "natt-dark.theme")); err != nil || string(got) != string(source) {
		t.Fatalf("natt-dark seed differs from the embedded file: %v", err)
	}
	for _, name := range []string{"aurora", "catppuccin-mocha", "dracula", "gruvbox", "mandalorian", "natt-dark", "nord", "professional"} {
		palette, err := flash.LoadTheme("flash:themes/" + name + ".theme")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, role := range model.ColorRoles() {
			if palette[role] == "" {
				t.Errorf("%s is missing %s", name, role)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "mine.theme"), []byte("color message-error bright-red\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	palette, err := flash.LoadTheme("flash:themes/mine.theme")
	if err != nil || !reflect.DeepEqual(palette, map[string]string{"message-error": "bright-red"}) {
		t.Fatalf("custom theme = %v, %v", palette, err)
	}
	entries, err := flash.ListThemes()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	want := []string{"aurora.theme", "catppuccin-mocha.theme", "dracula.theme", "gruvbox.theme", "mandalorian.theme", "mine.theme", "natt-dark.theme", "natt.theme", "nord.theme", "professional.theme"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("theme listing = %v", names)
	}
}

func TestThemeFileConfinementAndValidation(t *testing.T) {
	dir := t.TempDir()
	flash := Flash{Directory: filepath.Join(dir, "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dir, "outside.theme")
	if err := os.WriteFile(outside, []byte("color prompt-hostname red\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(flash.Directory, "themes", "link.theme")
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink unavailable: %v", err)
		}
		t.Fatal(err)
	}
	for _, path := range []string{"flash:themes/link.theme", "flash:themes/../outside.theme", "flash:themes/missing.theme"} {
		if _, err := flash.LoadTheme(path); err == nil {
			t.Errorf("loaded %q", path)
		}
	}
	if err := os.WriteFile(filepath.Join(flash.Directory, "themes", "broken.theme"), []byte("color prompt-hostname #123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := flash.LoadTheme("flash:themes/broken.theme"); err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("invalid theme: %v", err)
	}
	entries, err := flash.ListThemes()
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name == "link.theme" {
			t.Fatal("listed symlink as a theme")
		}
	}
}

func TestDeleteTheme(t *testing.T) {
	flash := Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	path := "flash:themes/custom.theme"
	filename := filepath.Join(flash.Directory, "themes", "custom.theme")
	if err := os.WriteFile(filename, []byte("invalid theme contents"), 0o600); err != nil {
		t.Fatal(err)
	}
	if exists, err := flash.ThemeExists(path); err != nil || !exists {
		t.Fatalf("existing theme: %v, %v", exists, err)
	}
	if err := flash.DeleteTheme(path); err != nil {
		t.Fatal(err)
	}
	if exists, err := flash.ThemeExists(path); err != nil || exists {
		t.Fatalf("deleted theme: %v, %v", exists, err)
	}
	if err := flash.DeleteTheme(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleting missing theme: %v", err)
	}
	for _, invalid := range []string{"flash:startup-config", "flash:themes/../outside.theme", "flash:themes/nested/file.theme", "flash:themes/"} {
		if err := flash.DeleteTheme(invalid); err == nil {
			t.Errorf("deleted invalid path %q", invalid)
		}
	}
	if err := flash.DeleteTheme("flash:themes/natt.theme"); err != nil {
		t.Fatal(err)
	}
	if exists, err := flash.ThemeExists("flash:themes/natt.theme"); err != nil || exists {
		t.Fatalf("bundled theme still exists: %v, %v", exists, err)
	}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	if exists, err := flash.ThemeExists("flash:themes/natt.theme"); err != nil || !exists {
		t.Fatalf("bundled theme was not reseeded: %v, %v", exists, err)
	}
	if exists, err := flash.ThemeExists(path); err != nil || exists {
		t.Fatalf("custom theme was unexpectedly reseeded: %v, %v", exists, err)
	}
	if err := os.Mkdir(filepath.Join(flash.Directory, "themes", "directory.theme"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := flash.DeleteTheme("flash:themes/directory.theme"); err == nil {
		t.Fatal("deleted a directory")
	}
}

func TestDeleteThemeRejectsSymlink(t *testing.T) {
	flash := Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.theme")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(flash.Directory, "themes", "link.theme")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink unavailable: %v", err)
		}
		t.Fatal(err)
	}
	if _, err := flash.ThemeExists("flash:themes/link.theme"); err == nil {
		t.Fatal("accepted a symlink as a theme")
	}
	if err := flash.DeleteTheme("flash:themes/link.theme"); err == nil {
		t.Fatal("deleted a theme symlink")
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "keep" {
		t.Fatalf("outside file changed: %q, %v", data, err)
	}
}

func TestThemeDirectorySymlinkRejected(t *testing.T) {
	dir := t.TempDir()
	flash := Flash{Directory: filepath.Join(dir, "flash")}
	if err := flash.Ensure(); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dir, "outside")
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(flash.Directory, "themes")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink unavailable: %v", err)
		}
		t.Fatal(err)
	}
	if err := flash.EnsureThemes(); err == nil {
		t.Fatal("seeded through a directory symlink")
	}
	if _, err := flash.ListThemes(); err == nil {
		t.Fatal("listed a directory symlink")
	}
	if err := flash.SaveTheme("flash:themes/new.theme", map[string]string{"prompt-hostname": "red"}); err == nil {
		t.Fatal("saved through a directory symlink")
	}
}

func TestSaveThemeRejectsUnsafeTargetsAndPalettes(t *testing.T) {
	dir := t.TempDir()
	flash := Flash{Directory: filepath.Join(dir, "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dir, "outside.theme")
	if err := os.WriteFile(outside, []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(flash.Directory, "themes", "link.theme")
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink unavailable: %v", err)
		}
		t.Fatal(err)
	}
	for _, tt := range []struct {
		path    string
		palette map[string]string
	}{
		{"flash:themes/link.theme", map[string]string{"prompt-hostname": "red"}},
		{"flash:themes/../outside.theme", map[string]string{"prompt-hostname": "red"}},
		{"flash:themes/new.theme", nil},
		{"flash:themes/new.theme", map[string]string{"unknown": "red"}},
		{"flash:themes/new.theme", map[string]string{"prompt-hostname": "#bad"}},
	} {
		if err := flash.SaveTheme(tt.path, tt.palette); err == nil {
			t.Errorf("saved invalid theme %s: %v", tt.path, tt.palette)
		}
	}
	if content, err := os.ReadFile(outside); err != nil || string(content) != "unchanged" {
		t.Fatalf("outside file changed: %q, %v", content, err)
	}
}
