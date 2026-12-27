package cmd

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/config"
)

func TestCLISettingsPrecedence(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{Directory: dir}
	path := filepath.Join(dir, "config.yaml")
	systemPath := filepath.Join(dir, "system.yaml")
	executablePath := filepath.Join(dir, "executable.yaml")
	files := []settingsFile{{path: systemPath, optional: true}, {path: executablePath, optional: true}, {path: path}}
	t.Setenv("NATT_SERVER_LISTEN", "")
	t.Setenv("NATT_CLIENT_PORT", "")
	t.Setenv("NATT_CLIENT_IDENTITY", "")
	t.Setenv("NATT_STORAGE_FLASH", "")
	root := newRootCommand()
	client, _, err := root.Find([]string{"client"})
	if err != nil {
		t.Fatal(err)
	}
	if err := initializeCLISettings(paths); err != nil {
		t.Fatal(err)
	}
	generated, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(generated), "{}") {
		t.Fatalf("generated settings: %q, %v", generated, err)
	}
	settings, err := loadCLISettingsLayers(client, files)
	if err != nil || settings != (cliSettings{"127.0.0.1:2222", "2222", "", ""}) {
		t.Fatalf("defaults: %+v, %v", settings, err)
	}
	if err := os.WriteFile(systemPath, []byte("server:\n  listen: 127.0.0.1:3000\nclient:\n  port: 3001\n  identity: /system/key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executablePath, []byte("client:\n  port: 3002\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err = loadCLISettingsLayers(client, files)
	if err != nil || settings != (cliSettings{"127.0.0.1:3000", "3002", "/system/key", ""}) {
		t.Fatalf("system and executable: %+v, %v", settings, err)
	}
	edited := strings.Replace(string(generated), "# client:\n#   port: 2222\n", "client:\n  port: 3004\n", 1)
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err = loadCLISettingsLayers(client, files)
	if err != nil || settings != (cliSettings{"127.0.0.1:3000", "3004", "/system/key", ""}) {
		t.Fatalf("uncommented settings: %+v, %v", settings, err)
	}
	if err := os.WriteFile(path, []byte("server:\n  listen: 127.0.0.1:3003\nclient:\n  identity: /user/key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err = loadCLISettingsLayers(client, files)
	if err != nil || settings != (cliSettings{"127.0.0.1:3003", "3002", "/user/key", ""}) {
		t.Fatalf("user overrides: %+v, %v", settings, err)
	}
	t.Setenv("NATT_SERVER_LISTEN", "127.0.0.1:4000")
	t.Setenv("NATT_CLIENT_PORT", "4001")
	t.Setenv("NATT_CLIENT_IDENTITY", "/env/key")
	settings, err = loadCLISettingsLayers(client, files)
	if err != nil || settings != (cliSettings{"127.0.0.1:4000", "4001", "/env/key", ""}) {
		t.Fatalf("environment: %+v, %v", settings, err)
	}
	if err := client.Flags().Set("port", "5001"); err != nil {
		t.Fatal(err)
	}
	if err := client.Flags().Set("identity", "/flag/key"); err != nil {
		t.Fatal(err)
	}
	settings, err = loadCLISettingsLayers(client, files)
	if err != nil || settings != (cliSettings{"127.0.0.1:4000", "5001", "/flag/key", ""}) {
		t.Fatalf("flags: %+v, %v", settings, err)
	}
	serve, _, err := root.Find([]string{"serve"})
	if err != nil {
		t.Fatal(err)
	}
	if err := serve.Flags().Set("listen", "127.0.0.1:5000"); err != nil {
		t.Fatal(err)
	}
	settings, err = loadCLISettingsLayers(serve, files)
	if err != nil || settings.listen != "127.0.0.1:5000" {
		t.Fatalf("listen flag: %+v, %v", settings, err)
	}
}

func TestFlashSettingsPrecedence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NATT_STORAGE_FLASH", "")
	paths := config.Paths{Directory: dir}
	client, _, err := newRootCommand().Find([]string{"client"})
	if err != nil {
		t.Fatal(err)
	}
	defaultFile := defaultCLISettingsPath(paths)
	systemFile := filepath.Join(dir, "system.yaml")
	userFlash := filepath.Join(dir, "user-flash")
	systemFlash := filepath.Join(dir, "system-flash")
	write := func(path, flash string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("storage:\n  flash: "+strconv.Quote(flash)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(defaultFile, []byte("# defaults\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := loadCLISettings(paths, defaultFile, client)
	if err != nil || settings.flash != filepath.Join(dir, "flash") {
		t.Fatalf("default flash: %+v, %v", settings, err)
	}
	write(systemFile, systemFlash)
	write(defaultFile, userFlash)
	files := []settingsFile{{path: systemFile}, {path: defaultFile}}
	settings, err = loadCLISettingsLayers(client, files)
	if err != nil || settings.flash != userFlash {
		t.Fatalf("file precedence: %+v, %v", settings, err)
	}
	settings, err = loadCLISettings(paths, systemFile, client)
	if err != nil || settings.flash != systemFlash {
		t.Fatalf("explicit config: %+v, %v", settings, err)
	}
	envFlash := filepath.Join(dir, "env-flash")
	t.Setenv("NATT_STORAGE_FLASH", envFlash)
	settings, err = loadCLISettings(paths, systemFile, client)
	if err != nil || settings.flash != envFlash {
		t.Fatalf("environment precedence: %+v, %v", settings, err)
	}
	t.Setenv("NATT_STORAGE_FLASH", "")
	for _, invalid := range []string{"relative/path", "", "   "} {
		write(defaultFile, invalid)
		if _, err := loadCLISettings(paths, defaultFile, client); err == nil || !strings.Contains(err.Error(), "storage.flash") {
			t.Errorf("accepted flash path %q: %v", invalid, err)
		}
	}
}

func TestInitializeCLISettings(t *testing.T) {
	t.Run("migrates previous settings", func(t *testing.T) {
		t.Setenv("NATT_SERVER_LISTEN", "")
		t.Setenv("NATT_CLIENT_PORT", "")
		t.Setenv("NATT_CLIENT_IDENTITY", "")
		paths := config.Paths{Directory: filepath.Join(t.TempDir(), "natt")}
		if err := os.MkdirAll(paths.Directory, 0o700); err != nil {
			t.Fatal(err)
		}
		legacyPath := filepath.Join(paths.Directory, "cli.yaml")
		legacy := []byte("client:\n  port: 4321\n")
		if err := os.WriteFile(legacyPath, legacy, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := initializeCLISettings(paths); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{legacyPath, defaultCLISettingsPath(paths)} {
			if got, err := os.ReadFile(path); err != nil || string(got) != string(legacy) {
				t.Fatalf("settings %q: %q, %v", path, got, err)
			}
		}
		client, _, err := newRootCommand().Find([]string{"client"})
		if err != nil {
			t.Fatal(err)
		}
		settings, err := loadCLISettingsLayers(client, []settingsFile{{path: defaultCLISettingsPath(paths)}})
		if err != nil || settings.port != "4321" {
			t.Fatalf("migrated settings not loaded: %+v, %v", settings, err)
		}
	})
	t.Run("preserves existing settings", func(t *testing.T) {
		paths := config.Paths{Directory: t.TempDir()}
		path := defaultCLISettingsPath(paths)
		content := []byte("client:\n  port: 3333\n")
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(paths.Directory, "cli.yaml"), []byte("client:\n  port: 4444\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := initializeCLISettings(paths); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != string(content) {
			t.Fatalf("existing settings changed: %q, %v", got, err)
		}
	})
	t.Run("concurrent initialization", func(t *testing.T) {
		paths := config.Paths{Directory: filepath.Join(t.TempDir(), "natt")}
		const count = 8
		results := make(chan error, count)
		for range count {
			go func() { results <- initializeCLISettings(paths) }()
		}
		for range count {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		client, _, err := newRootCommand().Find([]string{"client"})
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("NATT_SERVER_LISTEN", "")
		t.Setenv("NATT_CLIENT_PORT", "")
		t.Setenv("NATT_CLIENT_IDENTITY", "")
		if _, err := loadCLISettingsLayers(client, []settingsFile{{path: defaultCLISettingsPath(paths)}}); err != nil {
			t.Fatalf("concurrently initialized settings: %v", err)
		}
	})
}

func TestCLISettingsErrors(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{Directory: dir}
	t.Setenv("NATT_SERVER_LISTEN", "")
	t.Setenv("NATT_CLIENT_PORT", "")
	t.Setenv("NATT_CLIENT_IDENTITY", "")
	root := newRootCommand()
	client, _, err := root.Find([]string{"client"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadCLISettings(paths, filepath.Join(dir, "missing.yaml"), client); err == nil {
		t.Fatal("explicit missing file accepted")
	}
	for _, tc := range []struct {
		body, want string
	}{
		{"client: [\n", "read CLI settings"},
		{"client:\n  port: 65536\n", "invalid SSH port"},
		{"client:\n  port: false\n", "client.port"},
		{"client:\n  port: null\n", "client.port"},
		{"client:\n  identity: [key]\n", "client.identity"},
		{"server:\n  listen: ''\n", "server.listen"},
		{"server: invalid\n", "unknown CLI setting"},
		{"client:\n  prt: 2222\n", "unknown CLI setting"},
	} {
		path := filepath.Join(dir, "custom.yaml")
		if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadCLISettings(paths, path, client); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("settings %q: %v", tc.body, err)
		}
		bad := filepath.Join(dir, "bad.yaml")
		good := filepath.Join(dir, "good.yaml")
		if err := os.WriteFile(bad, []byte("server: invalid\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(good, []byte("server:\n  listen: 127.0.0.1:2222\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadCLISettingsLayers(client, []settingsFile{{path: bad}, {path: good}}); err == nil || !strings.Contains(err.Error(), bad) {
			t.Errorf("malformed lower-priority settings: %v", err)
		}
	}
}
