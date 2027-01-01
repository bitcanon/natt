package main

import (
	"archive/tar"
	"compress/gzip"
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

func TestInstallScriptDownloadsLatestRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("installer requires Bash and tar")
	}
	for _, tool := range []string{"bash", "tar"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s unavailable", tool)
		}
	}
	content, err := os.ReadFile("script/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	definitions, _, ok := strings.Cut(string(content), "\nUNINSTALL=0\n")
	if !ok {
		t.Fatal("installer definitions not found")
	}
	for _, tc := range []struct {
		name, machine, arch, latest, failStage, entry string
		symlink                                       bool
		fail                                          bool
	}{
		{name: "amd64", machine: "x86_64", arch: "amd64", entry: "natt"},
		{name: "386", machine: "i686", arch: "386", entry: "natt"},
		{name: "arm64", machine: "aarch64", arch: "arm64", entry: "natt"},
		{name: "unsupported architecture", machine: "armv7l", fail: true, entry: "natt"},
		{name: "invalid latest release", machine: "x86_64", latest: "https://github.com/bitcanon/natt/releases/latest", fail: true, entry: "natt"},
		{name: "lookup failure", machine: "x86_64", failStage: "lookup", fail: true, entry: "natt"},
		{name: "download failure", machine: "x86_64", failStage: "download", fail: true, entry: "natt"},
		{name: "missing binary", machine: "x86_64", fail: true, entry: "other"},
		{name: "symlink binary", machine: "x86_64", fail: true, entry: "natt", symlink: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			archive := filepath.Join(dir, "fixture.tgz")
			file, err := os.Create(archive)
			if err != nil {
				t.Fatal(err)
			}
			gz := gzip.NewWriter(file)
			tw := tar.NewWriter(gz)
			data := []byte("release binary")
			header := &tar.Header{Name: tc.entry, Mode: 0o755, Size: int64(len(data))}
			if tc.symlink {
				header.Typeflag, header.Linkname, header.Size = tar.TypeSymlink, "other", 0
			}
			if err := tw.WriteHeader(header); err != nil {
				t.Fatal(err)
			}
			if !tc.symlink {
				if _, err := tw.Write(data); err != nil {
					t.Fatal(err)
				}
			}
			for _, close := range []func() error{tw.Close, gz.Close, file.Close} {
				if err := close(); err != nil {
					t.Fatal(err)
				}
			}
			destination := filepath.Join(dir, "download")
			if err := os.Mkdir(destination, 0o700); err != nil {
				t.Fatal(err)
			}
			latest := tc.latest
			if latest == "" {
				latest = "https://github.com/bitcanon/natt/releases/tag/v27.01.2"
			}
			log := filepath.Join(dir, "requests")
			env := []string{"MACHINE=" + tc.machine, "LATEST=" + latest, "FAIL_STAGE=" + tc.failStage, "ARCHIVE=" + archive, "CURL_LOG=" + log}
			mocks := `
uname() { printf '%s\n' "$MACHINE"; }
curl() {
  local output url
  for url in "$@"; do :; done
  printf '%s\n' "$url" >> "$CURL_LOG"
  while [[ $# -gt 0 ]]; do
    if [[ "$1" == --output ]]; then output="$2"; shift; fi
    shift
  done
  if [[ "$url" == */latest ]]; then
    if [[ "$FAIL_STAGE" == lookup ]]; then echo "release lookup failed" >&2; return 22; fi
    printf '%s' "$LATEST"
  else
    if [[ "$FAIL_STAGE" == download ]]; then echo "release download failed" >&2; return 22; fi
    cp "$ARCHIVE" "$output"
  fi
}
download_release "$1"
`
			output, err := fixtureCommand(dir, env, "bash", "-c", definitions+mocks, "installer-test", destination)
			if (err != nil) != tc.fail {
				t.Fatalf("download error = %v, want failure = %v\n%s", err, tc.fail, output)
			}
			if tc.fail {
				return
			}
			got, err := os.ReadFile(filepath.Join(destination, "natt"))
			if err != nil || string(got) != string(data) {
				t.Fatalf("downloaded binary = %q, %v", got, err)
			}
			requests, err := os.ReadFile(log)
			want := "https://github.com/bitcanon/natt/releases/download/v27.01.2/natt-linux-" + tc.arch + "-27.01.2.tgz"
			if err != nil || !strings.Contains(string(requests), want) {
				t.Fatalf("wrong release asset: %s, %v; want %s", requests, err, want)
			}
		})
	}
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
