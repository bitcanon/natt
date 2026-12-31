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
	"github.com/bitcanon/natt/internal/interpreter"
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
	if err := os.MkdirAll(filepath.Join(paths.Directory, "flash"), 0o700); err != nil {
		t.Fatal(err)
	}
	var body strings.Builder
	body.WriteString("version v1\nhostname NATT\nnext-task-id 41\n!\n")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&body, "task %d \"task %d\"\n status pending\n priority normal\n notes \"%s\"\n!\n", i, i, strings.Repeat(fmt.Sprintf("T%02d", i), 35))
	}
	body.WriteString("end\n")
	if err := os.WriteFile(filepath.Join(paths.Directory, "flash", interpreter.StartupFlashName), []byte(body.String()), 0o600); err != nil {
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
			command := fmt.Sprintf("stty rows %d cols %d; exec %s shell", size.height, size.width, quotedBinary)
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
					if !strings.HasPrefix(strings.TrimSpace(rows[y]), "╰─ ") || y == 0 {
						return false
					}
					cell := screen.CellAt(ansi.StringWidth(prompt), y-1)
					return strings.TrimSpace(rows[y-1]) == strings.TrimSpace(prompt) &&
						cell != nil && cell.Style.Attrs&uv.AttrReverse != 0
				}
				return false
			}
			waitFor("initial prompt", func(display string) bool {
				return activePrompt(display, "NATT# ")
			})
			if _, err := io.WriteString(stdin, "conf t\r"); err != nil {
				t.Fatal(err)
			}
			waitFor("configuration prompt", func(display string) bool {
				return activePrompt(display, "NATT(config)# ")
			})
			if _, err := io.WriteString(stdin, "infobar top\r"); err != nil {
				t.Fatal(err)
			}
			waitFor("top infobar and prompt cursor", func(display string) bool {
				rows := strings.Split(display, "\n")
				for y := len(rows) - 1; y > 0; y-- {
					if strings.TrimSpace(rows[y]) == "" {
						continue
					}
					prompt := "NATT(config)*# "
					cell := screen.CellAt(ansi.StringWidth(prompt), y)
					return strings.TrimSpace(rows[y]) == strings.TrimSpace(prompt) &&
						strings.HasPrefix(strings.TrimSpace(rows[y-1]), "╭─ ") &&
						cell != nil && cell.Style.Attrs&uv.AttrReverse != 0
				}
				return false
			})
			if _, err := io.WriteString(stdin, "infobar bottom\r"); err != nil {
				t.Fatal(err)
			}
			waitFor("bottom infobar and prompt cursor", func(display string) bool {
				return activePrompt(display, "NATT(config)# ")
			})
			if _, err := io.WriteString(stdin, "end\r"); err != nil {
				t.Fatal(err)
			}
			waitFor("prompt after configuration", func(display string) bool {
				return activePrompt(display, "NATT# ")
			})
			if _, err := io.WriteString(stdin, "show task status\r"); err != nil {
				t.Fatal(err)
			}
			waitFor("tasks pager", func(display string) bool {
				return strings.Contains(display, "--More--") && strings.Contains(display, "NATT# show task status")
			})
			if _, err := io.WriteString(stdin, "q"); err != nil {
				t.Fatal(err)
			}
			waitFor("prompt after pager quit", func(display string) bool {
				return !strings.Contains(display, "--More--") && activePrompt(display, "NATT# ")
			})
			if _, err := io.WriteString(stdin, "show run\r"); err != nil {
				t.Fatal(err)
			}
			waitFor("first configuration page", func(display string) bool {
				return strings.Contains(display, "--More--") && strings.Contains(display, "Building configuration...")
			})
			if display := ansi.Strip(screen.Render()); strings.Contains(display, "task 40") {
				t.Fatalf("configuration was printed past the first page:\n%s", display)
			}
			for pages := 0; ; pages++ {
				if pages > 100 {
					t.Fatal("configuration pager did not finish")
				}
				before := ansi.Strip(screen.Render())
				keys := " "
				if pages == 0 {
					keys = "  "
				}
				if _, err := io.WriteString(stdin, keys); err != nil {
					t.Fatal(err)
				}
				waitFor("next configuration page", func(display string) bool {
					return display != before && (strings.Contains(display, "--More--") || activePrompt(display, "NATT# "))
				})
				if activePrompt(ansi.Strip(screen.Render()), "NATT# ") {
					break
				}
			}
			waitFor("configuration end and prompt", func(display string) bool {
				rows := strings.Split(strings.TrimSpace(display), "\n")
				return len(rows) >= 3 && strings.TrimSpace(rows[len(rows)-3]) == "end" &&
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
			for _, want := range []string{"NATT# show run", "Building configuration...", "hostname NATT", `title "task 1"`} {
				if !strings.Contains(history.String(), want) {
					t.Errorf("scrollback missing %q:\n%s", want, history.String())
				}
			}
			visibleAndHistory := history.String() + ansi.Strip(screen.Render())
			rows := strings.Split(visibleAndHistory, "\n")
			last := -1
			for i := 1; i <= 40; i++ {
				for _, want := range []string{fmt.Sprintf("task %d", i), fmt.Sprintf("title \"task %d\"", i)} {
					position, count := -1, 0
					for index, row := range rows {
						if strings.TrimSpace(row) == want {
							position, count = index, count+1
						}
					}
					if count != 1 || position <= last {
						t.Errorf("paged output did not contain %q exactly once in order", want)
					}
					last = position
				}
			}
			if _, err := io.WriteString(stdin, "show status\r"); err != nil {
				t.Fatal(err)
			}
			waitFor("next command and prompt", func(display string) bool {
				return strings.Contains(display, "NATT# show status") &&
					strings.Contains(display, "Hostname: NATT") &&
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
