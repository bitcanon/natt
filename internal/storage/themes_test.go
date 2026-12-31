package storage

import (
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
