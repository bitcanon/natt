package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/bitcanon/natt/internal/config"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func testLongOutputPrompt(t *testing.T, binary, home string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("requires Linux script command")
	}
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("script command unavailable")
	}
	paths, err := config.UserPaths()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(paths.StartupConfig), 0o700); err != nil {
		t.Fatal(err)
	}
	var body strings.Builder
	body.WriteString("version v1\nhostname NATT\nnext-task-id 41\n!\n")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&body, "task %d \"task %d\"\n status pending\n priority normal\n notes \"%s\"\n!\n", i, i, strings.Repeat("x", 105))
	}
	body.WriteString("end\n")
	if err := os.WriteFile(paths.StartupConfig, []byte(body.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, size := range []struct {
		width, height int
	}{
		{80, 24},
		{30, 8},
	} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			quotedBinary := "'" + strings.ReplaceAll(binary, "'", "'\\''") + "'"
			command := fmt.Sprintf("stty rows %d cols %d; exec %s", size.height, size.width, quotedBinary)
			cmd := exec.CommandContext(ctx, script, "-q", "-e", "-c", command, "/dev/null")
			cmd.Env = append(os.Environ(), "TERM=xterm-256color", "HOME="+home, "USERPROFILE="+home)
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				_ = stdin.Close()
				cancel()
				_ = cmd.Wait()
			}()
			screen := cvt.NewSafeEmulator(size.width, size.height)
			defer screen.Close()
			go io.Copy(io.Discard, screen)
			go io.Copy(screen, stdout)

			waitFor := func(description string, matches func(string) bool) {
				t.Helper()
				ticker := time.NewTicker(10 * time.Millisecond)
				defer ticker.Stop()
				for {
					display := ansi.Strip(screen.Render())
					if matches(display) {
						return
					}
					select {
					case <-ticker.C:
					case <-ctx.Done():
						t.Fatalf("waiting for %s: %v; screen:\n%s", description, ctx.Err(), display)
					}
				}
			}
			activePrompt := func(display, prompt string) bool {
				rows := strings.Split(display, "\n")
				for y := len(rows) - 1; y >= 0; y-- {
					if strings.TrimSpace(rows[y]) == "" {
						continue
					}
					cell := screen.CellAt(len(prompt), y)
					return strings.TrimSpace(rows[y]) == strings.TrimSpace(prompt) &&
						cell != nil && cell.Style.Attrs&uv.AttrReverse != 0
				}
				return false
			}
			waitFor("initial prompt", func(display string) bool {
				return activePrompt(display, "NATT# ")
			})
			if _, err := io.WriteString(stdin, "show run\r"); err != nil {
				t.Fatal(err)
			}
			waitFor("configuration end and prompt", func(display string) bool {
				rows := strings.Split(strings.TrimSpace(display), "\n")
				return len(rows) >= 2 && strings.TrimSpace(rows[len(rows)-2]) == "end" &&
					activePrompt(display, "NATT# ")
			})

			var history strings.Builder
			for y := 0; y < screen.ScrollbackLen(); y++ {
				for x := 0; x < size.width; x++ {
					if cell := screen.ScrollbackCellAt(x, y); cell != nil {
						history.WriteString(cell.Content)
					}
				}
				history.WriteByte('\n')
			}
			for _, want := range []string{"NATT# show run", "Building configuration...", "hostname NATT", `task 1 "task 1"`} {
				if !strings.Contains(history.String(), want) {
					t.Errorf("scrollback missing %q:\n%s", want, history.String())
				}
			}
			if _, err := io.WriteString(stdin, "version\r"); err != nil {
				t.Fatal(err)
			}
			waitFor("next command and prompt", func(display string) bool {
				return strings.Contains(display, "NATT# version") &&
					strings.Contains(display, "natt v1.2.3") &&
					activePrompt(display, "NATT# ")
			})
			if _, err := io.WriteString(stdin, "configure terminal\r"); err != nil {
				t.Fatal(err)
			}
			waitFor("configuration prompt", func(display string) bool {
				return activePrompt(display, "NATT(config)# ")
			})
			if _, err := io.WriteString(stdin, "\r\r\r\rexit\r"); err != nil {
				t.Fatal(err)
			}
			waitFor("prompt after empty entries and mode exit", func(display string) bool {
				return strings.Contains(display, "NATT(config)# exit") && activePrompt(display, "NATT# ")
			})
		})
	}
}
