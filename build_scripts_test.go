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

func scriptFixture(t *testing.T, scripts ...string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("build scripts require Bash")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "script"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range append(scripts, "version.sh") {
		content, err := os.ReadFile(filepath.Join("script", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "script", name), content, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{
		"version":    "26.12.1 0\n",
		".gitignore": "/dist/\n/.natt-build.lock/\n",
		"go.mod":     "module example.com/natt\n\ngo 1.23.0\n",
		"main.go": `package main
import (_ "embed"; "fmt")
//go:embed version
var version string
func main() { fmt.Print(version) }
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func fixtureCommand(dir string, env []string, name string, args ...string) (string, error) {
	command := exec.Command(name, args...)
	command.Dir = dir
	command.Env = append(os.Environ(), env...)
	output, err := command.CombinedOutput()
	return string(output), err
}

func TestBuildScriptIncrementsAndEmbeds(t *testing.T) {
	dir := scriptFixture(t, "build.sh")
	env := []string{"GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH, "CGO_ENABLED=0"}
	var firstBinary string
	for build := 1; build <= 2; build++ {
		outputDir := filepath.Join(t.TempDir(), "output")
		output, err := fixtureCommand(dir, append(env, "OUTPUT_DIR="+outputDir), "bash", "script/build.sh")
		if err != nil {
			t.Fatalf("build %d: %v\n%s", build, err, output)
		}
		binary := filepath.Join(outputDir, "natt")
		got, err := fixtureCommand(t.TempDir(), nil, binary)
		want := fmt.Sprintf("26.12.1 %d\n", build)
		if err != nil || got != want {
			t.Fatalf("build %d embedded %q, want %q: %v", build, got, want, err)
		}
		if build == 1 {
			firstBinary = binary
		}
	}
	if got, err := fixtureCommand(t.TempDir(), nil, firstBinary); err != nil || got != "26.12.1 1\n" {
		t.Fatalf("first binary changed after later builds: %q, %v", got, err)
	}
	content, err := os.ReadFile(filepath.Join(dir, "version"))
	if err != nil || string(content) != "26.12.1 2\n" {
		t.Fatalf("counter after builds: %q, %v", content, err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".natt-build.lock"), 0o755); err != nil {
		t.Fatal(err)
	}
	if output, err := fixtureCommand(dir, env, "bash", "script/build.sh"); err == nil || !strings.Contains(output, "cannot acquire build lock") {
		t.Fatalf("concurrent build was not rejected: %q, %v", output, err)
	}
	if err := os.Remove(filepath.Join(dir, ".natt-build.lock")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("invalid Go code\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if output, err := fixtureCommand(dir, env, "bash", "script/build.sh"); err == nil {
		t.Fatalf("invalid build succeeded: %s", output)
	}
	content, err = os.ReadFile(filepath.Join(dir, "version"))
	if err != nil || string(content) != "26.12.1 3\n" {
		t.Fatalf("failed build did not consume its number: %q, %v", content, err)
	}
}

func releaseFixture(t *testing.T) (string, []string, string) {
	t.Helper()
	dir := scriptFixture(t, "release.sh")
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git unavailable")
	}
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeTools := map[string]string{
		"git": "#!/bin/sh\nif [ \"$1\" = push ]; then exit 0; fi\nexec " + strconvShellQuote(git) + " \"$@\"\n",
		"go": `#!/bin/sh
case "$1" in
  list) echo example.com/natt ;;
  test) exit 0 ;;
  build)
    if [ "${FAIL_BUILD:-}" = 1 ]; then exit 1; fi
    cat version >> "$BUILD_LOG"
    while [ "$#" -gt 0 ]; do
      if [ "$1" = -o ]; then shift; printf binary > "$1"; exit; fi
      shift
    done
    exit 1 ;;
  *) exit 1 ;;
esac
`,
		"gh":  "#!/bin/sh\nexit 0\n",
		"tar": "#!/bin/sh\nprintf archive > \"$2\"\n",
		"zip": "#!/bin/sh\nprintf archive > \"$3\"\n",
	}
	for name, content := range fakeTools {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	logPath := filepath.Join(t.TempDir(), "builds")
	env := []string{
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"GITHUB_REPOSITORY=example/natt", "BUILD_LOG=" + logPath,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"commit", "-qm", "Initial"}} {
		if output, err := fixtureCommand(dir, env, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	return dir, env, logPath
}

func strconvShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func TestReleaseScriptCommitsVersionBeforeTag(t *testing.T) {
	dir, env, logPath := releaseFixture(t)
	dirty := filepath.Join(dir, "dirty")
	if err := os.WriteFile(dirty, []byte("user work"), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := fixtureCommand(dir, env, "bash", "script/release.sh"); err == nil || !strings.Contains(output, "requires a clean Git worktree") {
		t.Fatalf("dirty release not rejected: %q, %v", output, err)
	}
	if err := os.Remove(dirty); err != nil {
		t.Fatal(err)
	}
	if output, err := fixtureCommand(dir, env, "bash", "script/release.sh"); err != nil {
		t.Fatalf("release: %v\n%s", err, output)
	}
	tagged, err := fixtureCommand(dir, env, "git", "show", "v26.12.1:version")
	if err != nil || tagged != "26.12.1 1\n" {
		t.Fatalf("tagged version: %q, %v", tagged, err)
	}
	builds, err := os.ReadFile(logPath)
	if err != nil || strings.Count(string(builds), "26.12.1 1\n") != 11 {
		t.Fatalf("platform build metadata: %q, %v", builds, err)
	}
	if output, err := fixtureCommand(dir, env, "git", "status", "--porcelain"); err != nil || output != "" {
		t.Fatalf("release left worktree dirty: %q, %v", output, err)
	}
	if output, err := fixtureCommand(dir, env, "bash", "script/release.sh"); err == nil || !strings.Contains(output, "already exists") {
		t.Fatalf("duplicate release accepted: %q, %v", output, err)
	}
}

func TestReleaseBuildFailureLeavesCommitWithoutTag(t *testing.T) {
	dir, env, _ := releaseFixture(t)
	if output, err := fixtureCommand(dir, append(env, "FAIL_BUILD=1"), "bash", "script/release.sh"); err == nil {
		t.Fatalf("failed build succeeded: %s", output)
	}
	version, err := fixtureCommand(dir, env, "git", "show", "HEAD:version")
	if err != nil || version != "26.12.1 1\n" {
		t.Fatalf("release commit missing: %q, %v", version, err)
	}
	if _, err := fixtureCommand(dir, env, "git", "show-ref", "--verify", "refs/tags/v26.12.1"); err == nil {
		t.Fatal("failed build created a tag")
	}
}

func TestReleaseRejectsModifiedCommitMetadata(t *testing.T) {
	dir, env, logPath := releaseFixture(t)
	hook := filepath.Join(dir, ".git", "hooks", "pre-commit")
	content := "#!/bin/sh\nprintf '27.01.1 999\\n' > version\ngit add version\n"
	if err := os.WriteFile(hook, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	output, err := fixtureCommand(dir, env, "bash", "script/release.sh")
	if err == nil || !strings.Contains(output, "does not match the selected build") {
		t.Fatalf("changed metadata not rejected: %q, %v", output, err)
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("build ran after metadata mismatch: %v", err)
	}
	if _, err := fixtureCommand(dir, env, "git", "show-ref", "--verify", "refs/tags/v26.12.1"); err == nil {
		t.Fatal("metadata mismatch created a tag")
	}
}
