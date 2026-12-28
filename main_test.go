package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEmbeddedSourceVersion(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "natt")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	metadata, err := os.ReadFile("version")
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(metadata))
	if len(fields) != 2 {
		t.Fatalf("invalid version metadata: %q", metadata)
	}
	if err := os.WriteFile(filepath.Join(dir, "version"), []byte("99.12.1 999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(binary, "--version")
	command.Dir = dir
	command.Env = append(os.Environ(),
		"HOME="+dir, "USERPROFILE="+dir,
		"XDG_CONFIG_HOME="+filepath.Join(dir, "config"),
		"APPDATA="+filepath.Join(dir, "config"))
	output, err := command.CombinedOutput()
	want := fmt.Sprintf("natt %s (build %s)\n", fields[0], fields[1])
	if err != nil || string(output) != want {
		t.Fatalf("version: %q, want %q: %v", output, want, err)
	}
}

func TestCLI(t *testing.T) {
	dir := t.TempDir()
	metadata, err := os.ReadFile("version")
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(metadata))
	if len(fields) != 2 {
		t.Fatalf("invalid version metadata: %q", metadata)
	}
	binary := filepath.Join(dir, "natt")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-ldflags", "-X github.com/bitcanon/natt/cmd.buildVersion=v1.2.3", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("APPDATA", filepath.Join(dir, "config"))
	t.Setenv("NATT_SERVER_LISTEN", "")
	t.Setenv("NATT_CLIENT_PORT", "")
	t.Setenv("NATT_CLIENT_IDENTITY", "")
	t.Setenv("NATT_STORAGE_FLASH", "")
	run := func(input string, args ...string) (string, error) {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(input)
		output, err := cmd.CombinedOutput()
		return string(output), err
	}
	for _, args := range [][]string{nil, {"help"}, {"--help"}} {
		output, err := run("", args...)
		if err != nil || !strings.Contains(output, "shell") || !strings.Contains(output, "serve") || !strings.Contains(output, "client") {
			t.Errorf("help %v: %q, %v", args, output, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "version"), []byte("99.12.1 999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := run("", "--version"); err != nil || output != "natt v1.2.3 (build "+fields[1]+")\n" {
		t.Errorf("--version: %q, %v", output, err)
	}
	for _, args := range [][]string{{"version"}, {"show", "version"}, {"hello"}} {
		if output, err := run("", args...); err == nil || !strings.Contains(output, "unknown command") {
			t.Errorf("removed %v: %q, %v", args, output, err)
		}
	}
	if output, err := run("show version\n", "shell"); err == nil || !strings.Contains(output, "requires a terminal") {
		t.Errorf("piped shell: %q, %v", output, err)
	}
	if output, err := run("show version\n"); err != nil || strings.Contains(output, "NATT Software") || !strings.Contains(output, "Usage:") {
		t.Errorf("piped root: %q, %v", output, err)
	}
	for _, command := range []string{"shell", "serve", "client", "connect"} {
		if output, err := run("", command, "--help"); err != nil || !strings.Contains(output, "Usage:") {
			t.Errorf("%s help: %q, %v", command, output, err)
		}
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	defaultSettings := filepath.Join(configDir, "natt", "config.yaml")
	displaySettings := filepath.Join("~", "config", "natt", "config.yaml")
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		displaySettings = filepath.Join("~", "Library", "Application Support", "natt", "config.yaml")
	}
	for _, args := range [][]string{{"--help"}, {"client", "--help"}, {"client"}} {
		if output, err := run("", args...); err != nil || !strings.Contains(output, "(default: "+displaySettings+")") || strings.Contains(output, dir) {
			t.Errorf("%v settings path: %q, %v", args, output, err)
		}
	}
	t.Run("config outside home", func(t *testing.T) {
		outside := t.TempDir()
		var want string
		switch runtime.GOOS {
		case "windows":
			t.Setenv("APPDATA", outside)
			want = filepath.Join("%APPDATA%", "natt", "config.yaml")
		case "darwin", "ios", "plan9":
			t.Skip("user configuration directory is always inside home")
		default:
			t.Setenv("XDG_CONFIG_HOME", outside)
			want = filepath.Join("$XDG_CONFIG_HOME", "natt", "config.yaml")
		}
		if output, err := run("", "client", "--help"); err != nil || !strings.Contains(output, "(default: "+want+")") || strings.Contains(output, outside) {
			t.Errorf("external settings path: %q, %v", output, err)
		}
	})
	t.Run("config with missing home", func(t *testing.T) {
		if runtime.GOOS == "darwin" || runtime.GOOS == "ios" || runtime.GOOS == "plan9" {
			t.Skip("user configuration directory requires home")
		}
		outside := t.TempDir()
		var want string
		if runtime.GOOS == "windows" {
			t.Setenv("USERPROFILE", "")
			t.Setenv("APPDATA", outside)
			want = filepath.Join("%APPDATA%", "natt", "config.yaml")
		} else {
			t.Setenv("HOME", "")
			t.Setenv("XDG_CONFIG_HOME", outside)
			want = filepath.Join("$XDG_CONFIG_HOME", "natt", "config.yaml")
		}
		if output, err := run("", "client", "--help"); err != nil || !strings.Contains(output, "(default: "+want+")") || strings.Contains(output, outside) {
			t.Errorf("settings path without home: %q, %v", output, err)
		}
	})
	t.Run("default config under home", func(t *testing.T) {
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" || runtime.GOOS == "ios" || runtime.GOOS == "plan9" {
			t.Skip("XDG default applies to Unix")
		}
		t.Setenv("XDG_CONFIG_HOME", "")
		want := filepath.Join("~", ".config", "natt", "config.yaml")
		if output, err := run("", "client", "--help"); err != nil || !strings.Contains(output, "(default: "+want+")") || strings.Contains(output, dir) {
			t.Errorf("default settings path: %q, %v", output, err)
		}
	})
	t.Run("help with unavailable config directory", func(t *testing.T) {
		switch runtime.GOOS {
		case "windows":
			t.Setenv("APPDATA", "relative")
		case "darwin", "ios":
			t.Setenv("HOME", "relative")
		default:
			t.Setenv("XDG_CONFIG_HOME", "relative")
		}
		if output, err := run("", "client", "--help"); err == nil || !strings.Contains(output, "configuration directory") {
			t.Errorf("help with invalid config directory: %q, %v", output, err)
		}
		if output, err := run("", "--version"); err == nil || !strings.Contains(output, "configuration directory") {
			t.Errorf("version with invalid config directory: %q, %v", output, err)
		}
	})
	for _, command := range []string{"client", "connect"} {
		help, err := run("", command, "--help")
		if err != nil {
			t.Fatalf("%s --help: %v", command, err)
		}
		if output, err := run("", command); err != nil || output != help {
			t.Errorf("%s without target: %q, %v", command, output, err)
		}
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"client", "admin@host", "--port", "0"}, "invalid SSH port"},
		{[]string{"client", "admin@host", "-i", ""}, "non-empty path"},
		{[]string{"connect", "admin@host", "-p", "2222"}, "requires an interactive terminal"},
		{[]string{"client", "admin@host", "extra"}, "accepts at most 1 arg"},
	} {
		if output, err := run("", tc.args...); err == nil || !strings.Contains(output, tc.want) {
			t.Errorf("%v: %q, %v", tc.args, output, err)
		}
	}
	data, err := os.ReadFile(defaultSettings)
	if err != nil || !strings.Contains(string(data), "listen: 127.0.0.1:2222") || !strings.Contains(string(data), "port: 2222") {
		t.Fatalf("default settings not created on first run: %q, %v", data, err)
	}
	t.Run("executable settings and explicit override", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
		t.Setenv("APPDATA", filepath.Join(home, "config"))
		executableSettings := filepath.Join(filepath.Dir(binary), "config.yaml")
		if err := os.WriteFile(executableSettings, []byte("client:\n  port: 0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Remove(executableSettings); err != nil {
				t.Error(err)
			}
		})
		if output, err := run("", "client", "admin@host"); err == nil || !strings.Contains(output, "invalid SSH port") {
			t.Fatalf("executable settings not applied: %q, %v", output, err)
		}
		userDir, err := os.UserConfigDir()
		if err != nil {
			t.Fatal(err)
		}
		userSettings := filepath.Join(userDir, "natt", "config.yaml")
		if err := os.WriteFile(userSettings, []byte("client:\n  port: 2222\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if output, err := run("", "client", "admin@host"); err == nil || !strings.Contains(output, "requires an interactive terminal") {
			t.Fatalf("user settings did not override executable settings: %q, %v", output, err)
		}
		if err := os.WriteFile(userSettings, []byte("client:\n  port: 0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		custom := filepath.Join(home, "custom.yaml")
		if err := os.WriteFile(custom, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if output, err := run("", "--config", custom, "client", "admin@host"); err == nil || !strings.Contains(output, "requires an interactive terminal") {
			t.Fatalf("explicit file did not replace discovered files: %q, %v", output, err)
		}
	})
	settingsFile := filepath.Join(dir, "custom.yaml")
	if err := os.WriteFile(settingsFile, []byte("client:\n  port: 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := run("", "--config", settingsFile, "client", "admin@host"); err == nil || !strings.Contains(output, "invalid SSH port") {
		t.Errorf("custom config: %q, %v", output, err)
	}
	if output, err := run("", "--config", settingsFile, "client", "admin@host", "--port", "2222"); err == nil || !strings.Contains(output, "requires an interactive terminal") {
		t.Errorf("flag overrides custom config: %q, %v", output, err)
	}
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		if output, err := run("", "completion", shell); err != nil || len(output) < 100 {
			t.Errorf("%s completion: %v, %q", shell, err, output)
		}
	}
	if output, err := run("", "__complete", "sh"); err != nil || !strings.Contains(output, "shell") || strings.Contains(output, "show") {
		t.Errorf("outer completion: %q, %v", output, err)
	}
	t.Run("interactive transcript", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
		t.Setenv("APPDATA", filepath.Join(t.TempDir(), "config"))
		testInteractiveTranscript(t, binary, dir)
	})
	t.Run("long output retains prompt", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
		t.Setenv("APPDATA", filepath.Join(t.TempDir(), "config"))
		testLongOutputPrompt(t, binary, dir)
	})
	t.Run("dedicated SSH client", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
		t.Setenv("APPDATA", filepath.Join(t.TempDir(), "config"))
		testSSHClient(t, binary, dir)
	})
	t.Run("completion installation", func(t *testing.T) {
		t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
		generated, err := run("", "completion", "bash")
		if err != nil {
			t.Fatal(err)
		}
		output, err := run("", "completion", "install")
		path := filepath.Join(dir, "data", "bash-completion", "completions", "natt")
		if err != nil || !strings.Contains(output, path) {
			t.Fatalf("install: %v\n%s", err, output)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != generated {
			t.Fatalf("installed completion differs: %v", err)
		}
		if bash, err := exec.LookPath("bash"); err == nil {
			completionLibrary := "/usr/share/bash-completion/bash_completion"
			if _, err := os.Stat(completionLibrary); err != nil {
				t.Log("bash-completion library unavailable; script equality was verified")
				return
			}
			test := exec.Command(bash, "-c", `source "$1"; source "$2"; COMP_WORDS=(natt sh); COMP_CWORD=1; COMP_LINE='natt sh'; COMP_POINT=7; __start_natt; printf '%s\n' "${COMPREPLY[@]}"`, "bash", completionLibrary, path)
			test.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			output, err := test.CombinedOutput()
			if err != nil || !strings.Contains(string(output), "shell") || strings.Contains(string(output), "show") {
				t.Fatalf("Bash completion: %v\n%s", err, output)
			}
		}
	})
}
