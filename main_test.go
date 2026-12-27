package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/config"
)

func TestCLI(t *testing.T) {
	dir := t.TempDir()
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
	run := func(input string, args ...string) (string, error) {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(input)
		output, err := cmd.CombinedOutput()
		return string(output), err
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
	t.Run("loads startup and executes piped input", func(t *testing.T) {
		paths, err := config.UserPaths()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(paths.Directory, 0o700); err != nil {
			t.Fatal(err)
		}
		startup := "!\nversion v0.9.0\nhostname NATT\n!\nproject saved\n description \"existing\"\n status active\n!\nend\n"
		if err := os.WriteFile(paths.StartupConfig, []byte(startup), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Remove(paths.StartupConfig); err != nil {
				t.Error(err)
			}
		})
		script := "show startup-config\nconfigure terminal\nproject unsaved\nexit\nend\nshow running-config\nshow startup-config\n"
		output, err := run(script)
		if err != nil || strings.Count(output, "project saved") != 3 || strings.Count(output, "project unsaved") != 1 || strings.Count(output, "version v0.9.0") != 3 {
			t.Fatalf("script: %v\n%s", err, output)
		}
		data, err := os.ReadFile(paths.StartupConfig)
		if err != nil || string(data) != startup {
			t.Fatalf("startup-config changed: %q, %v", data, err)
		}
		if err := os.WriteFile(paths.StartupConfig, []byte("version v1\ninvalid\nend\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if output, err := run("", "show", "version"); err == nil || !strings.Contains(output, "line 2") {
			t.Fatalf("invalid startup: %v\n%s", err, output)
		}
	})
	t.Run("ignores old configuration", func(t *testing.T) {
		paths, err := config.UserPaths()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(paths.Directory, "startup-config"), []byte("old format"), 0o600); err != nil {
			t.Fatal(err)
		}
		if output, err := run("show startup-config\n"); err != nil || !strings.Contains(output, "hostname NATT") {
			t.Fatalf("old file affected startup: %v\n%s", err, output)
		}
	})
	t.Run("write and restart", func(t *testing.T) {
		input := "configure terminal\nproject homelab\ndescription My home network\nstatus active\nexit\ntag networking\ndescription Network infrastructure\nexit\nend\nwrite memory\n"
		if output, err := run(input); err != nil || !strings.Contains(output, "Configuration saved.") {
			t.Fatalf("write: %v\n%s", err, output)
		}
		output, err := run("show projects\nshow tag brief\nshow startup-config\n")
		if err != nil || !strings.Contains(output, "homelab") || !strings.Contains(output, "Network infrastructure") || !strings.Contains(output, "version v1.2.3") {
			t.Fatalf("restart: %v\n%s", err, output)
		}
		paths, err := config.UserPaths()
		if err != nil {
			t.Fatal(err)
		}
		body, err := os.ReadFile(paths.StartupConfig)
		if err != nil {
			t.Fatal(err)
		}
		display, err := run("", "show", "startup-config")
		if err != nil {
			t.Fatal(err)
		}
		for _, input := range []string{string(body), display} {
			if output, err := run(input); err != nil || output != "" {
				t.Fatalf("piped configuration: %v\n%s", err, output)
			}
		}
		if after, err := os.ReadFile(paths.StartupConfig); err != nil || string(after) != string(body) {
			t.Fatalf("import modified startup file: %v", err)
		}
		output, err = run("configure terminal\nno tag networking\nend\nreload\n")
		if err == nil || !strings.Contains(output, "requires interactive confirmation") {
			t.Fatalf("unsafe reload: %v\n%s", err, output)
		}
		output, err = run("show tag brief\n")
		if err != nil || !strings.Contains(output, "networking") {
			t.Fatalf("noninteractive reload changed file: %v\n%s", err, output)
		}
		if err := os.Remove(paths.StartupConfig); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("project work changes persist after restart", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
		t.Setenv("APPDATA", filepath.Join(t.TempDir(), "config"))
		script := "configure terminal\nproject home\nexit\ntask new example\nproject home\nend\n" +
			"work project home\ndescription Updated project\ntask 1\nstatus completed\nend\nwrite memory\n"
		if output, err := run(script); err != nil {
			t.Fatalf("work mode script: %v\n%s", err, output)
		}
		output, err := run("work project home\nshow task brief completed\nshow task 1\nend\nshow project home\n")
		if err != nil || !strings.Contains(output, "example") || !strings.Contains(output, "completed") || !strings.Contains(output, "Updated project") {
			t.Fatalf("restored work changes: %v\n%s", err, output)
		}
	})
	t.Run("script errors include line numbers and do not stop later commands", func(t *testing.T) {
		output, err := run("invalid\nshow version\n")
		if err == nil || !strings.Contains(output, "line 1:") || !strings.Contains(output, "NATT Software, Version v1.2.3") {
			t.Fatalf("script errors: %v\n%s", err, output)
		}
	})
	t.Run("task configuration survives restart", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
		t.Setenv("APPDATA", filepath.Join(t.TempDir(), "config"))
		script := "configure terminal\nproject homelab\nexit\ntag networking\nexit\ntag security\nexit\n" +
			"task new \"Replace core switch\"\nproject homelab\ntag networking security\npriority high\n" +
			"due 2027-01-15\nnotes \"Downtime required\"\nstatus in-progress\nend\nwrite memory\n"
		output, err := run(script)
		if err != nil || !strings.Contains(output, "Created task 1.") || !strings.Contains(output, "Configuration saved.") {
			t.Fatalf("create task: %v\n%s", err, output)
		}
		output, err = run("", "show", "task", "1")
		for _, want := range []string{"Replace core switch", "in-progress", "homelab", "networking", "security", "2027-01-15", "Downtime required"} {
			if err != nil || !strings.Contains(output, want) {
				t.Fatalf("task after restart: %v, missing %q\n%s", err, want, output)
			}
		}
		display, err := run("", "show", "startup-config")
		if err != nil || !strings.Contains(display, "next-task-id 2") || !strings.Contains(display, "task 1") || !strings.Contains(display, " tag networking security\n") {
			t.Fatalf("saved task configuration: %v\n%s", err, display)
		}
		if output, err := run(display); err != nil || output != "" {
			t.Fatalf("piped task configuration: %v\n%s", err, output)
		}
		output, err = run("configure terminal\ntask 1\nstatus completed\nend\nwrite memory\n")
		if err != nil {
			t.Fatalf("complete task: %v\n%s", err, output)
		}
		output, err = run("", "show", "tasks")
		if err != nil || strings.Contains(output, "Replace core switch") || !strings.Contains(output, "Total: 0 tasks") {
			t.Fatalf("default task filter: %v\n%s", err, output)
		}
		output, err = run("", "show", "tasks", "completed")
		if err != nil || !strings.Contains(output, "Replace core switch") {
			t.Fatalf("completed task filter: %v\n%s", err, output)
		}
		output, err = run("configure terminal\nno task 1\nend\nwrite memory\n")
		if err == nil || !strings.Contains(output, "requires interactive confirmation") {
			t.Fatalf("noninteractive deletion was not rejected: %v\n%s", err, output)
		}
		if output, err := run("", "show", "task", "1"); err != nil || !strings.Contains(output, "Replace core switch") {
			t.Fatalf("unconfirmed deletion changed startup: %v\n%s", err, output)
		}
	})
	t.Run("migrates a legacy default project explicitly", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
		t.Setenv("APPDATA", filepath.Join(t.TempDir(), "config"))
		paths, err := config.UserPaths()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(paths.Directory, 0o700); err != nil {
			t.Fatal(err)
		}
		legacy := "version v1\nhostname NATT\n!\nproject default\n description \"Existing project\"\n status active\n!\nend\n"
		if err := os.WriteFile(paths.StartupConfig, []byte(legacy), 0o600); err != nil {
			t.Fatal(err)
		}
		output, err := run("configure terminal\ntask new example\n")
		if err == nil || !strings.Contains(output, "rename the existing project") {
			t.Fatalf("legacy conflict was not reported: %v\n%s", err, output)
		}
		if data, err := os.ReadFile(paths.StartupConfig); err != nil || string(data) != legacy {
			t.Fatalf("legacy configuration changed: %v", err)
		}
		output, err = run("configure terminal\nrename project default old-default\ntask new example\nend\nwrite memory\n")
		if err != nil || !strings.Contains(output, "Created task 1.") {
			t.Fatalf("explicit migration failed: %v\n%s", err, output)
		}
		output, err = run("", "show", "project", "old-default")
		if err != nil || !strings.Contains(output, "Existing project") {
			t.Fatalf("migration lost project data: %v\n%s", err, output)
		}
	})
	if output, err := run("", "--version"); err != nil || output != "natt v1.2.3\n" {
		t.Errorf("--version: %q, %v", output, err)
	}
	for _, args := range [][]string{{"version"}, {"ver"}} {
		if output, err := run("", args...); err == nil || !strings.Contains(output, "unknown command") {
			t.Errorf("removed %v: %q, %v", args, output, err)
		}
	}
	if output, err := run("", "show", "version"); err != nil ||
		!strings.Contains(output, "NATT Software, Version v1.2.3\n") ||
		!strings.Contains(output, "Process platform: ") || strings.Contains(output, "--More--") {
		t.Errorf("show version: %q, %v", output, err)
	}
	if output, err := run("", "hello"); err == nil || !strings.Contains(output, "unknown command") {
		t.Errorf("removed command: %q, %v", output, err)
	}
	if output, err := run("", "show", "running-config"); err != nil || !strings.Contains(output, "hostname NATT") {
		t.Errorf("direct show: %q, %v", output, err)
	}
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
			test := exec.Command(bash, "-c", `source "$1"; COMP_WORDS=(natt show r); COMP_CWORD=2; _natt_completion; printf '%s\n' "${COMPREPLY[@]}"`, "bash", path)
			test.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			output, err := test.CombinedOutput()
			if err != nil || string(output) != "running-config\n" {
				t.Fatalf("Bash completion: %v\n%s", err, output)
			}
		}
	})
}
