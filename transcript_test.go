package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/model"
	"github.com/bitcanon/natt/internal/storage"
	"github.com/charmbracelet/x/ansi"
)

func testInteractiveTranscript(t *testing.T, binary, home string) {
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
	cfg := model.Default()
	cfg.Version = "v1.2.3"
	if err := (storage.FlashStartup{Flash: storage.Flash{Directory: filepath.Join(paths.Directory, "flash")}}).Save(cfg); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	quotedBinary := "'" + strings.ReplaceAll(binary, "'", "'\\''") + "'"
	cmd := exec.CommandContext(ctx, script, "-q", "-e", "-c", "stty rows 24 cols 80; exec "+quotedBinary+" shell", "/dev/null")
	cmd.Dir = home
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
	waited := false
	defer func() {
		_ = stdin.Close()
		if !waited {
			cancel()
			_ = cmd.Wait()
		}
	}()

	chunks := make(chan string, 32)
	screen := cvt.NewSafeEmulator(80, 24)
	defer screen.Close()
	go io.Copy(io.Discard, screen)
	go func() {
		defer close(chunks)
		buffer := make([]byte, 4096)
		for {
			n, err := stdout.Read(buffer)
			if n > 0 {
				if _, err := screen.Write(buffer[:n]); err != nil {
					return
				}
				select {
				case chunks <- string(buffer[:n]):
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	var output strings.Builder
	position := 0
	await := func(want string) {
		t.Helper()
		for {
			text := ansi.Strip(output.String())
			if offset := strings.Index(text[position:], want); offset >= 0 {
				position += offset + len(want)
				return
			}
			select {
			case chunk, ok := <-chunks:
				if !ok {
					t.Fatalf("terminal closed waiting for %q; output: %q", want, output.String())
				}
				output.WriteString(chunk)
			case <-ctx.Done():
				t.Fatalf("waiting for %q: %v; output: %q", want, ctx.Err(), output.String())
			}
		}
	}
	send := func(line string) {
		t.Helper()
		if _, err := io.WriteString(stdin, line+"\r"); err != nil {
			t.Fatal(err)
		}
	}
	awaitScreen := func(want string) {
		t.Helper()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			if strings.Contains(ansi.Strip(screen.Render()), want) {
				return
			}
			select {
			case <-ticker.C:
			case <-ctx.Done():
				t.Fatalf("waiting for %q on terminal screen: %v; screen: %q", want, ctx.Err(), ansi.Strip(screen.Render()))
			}
		}
	}
	awaitPrompt := func(prompt string) {
		t.Helper()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			display := ansi.Strip(screen.Render())
			rows := strings.Split(display, "\n")
			for i := len(rows) - 1; i >= 0; i-- {
				if strings.TrimSpace(rows[i]) == "" {
					continue
				}
				if strings.HasPrefix(strings.TrimSpace(rows[i]), "╰─ ") && i > 0 &&
					strings.TrimSpace(rows[i-1]) == strings.TrimSpace(prompt) {
					return
				}
				break
			}
			select {
			case <-ticker.C:
			case <-ctx.Done():
				t.Fatalf("waiting for prompt %q: %v; screen: %q", prompt, ctx.Err(), display)
			}
		}
	}
	awaitClearedScreen := func(want string) {
		t.Helper()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			display := ansi.Strip(screen.Render())
			rows := strings.Split(strings.TrimSpace(display), "\n")
			if len(rows) == 2 && strings.TrimSpace(rows[0]) == want &&
				strings.HasPrefix(strings.TrimSpace(rows[1]), "╰─ ") {
				return
			}
			select {
			case <-ticker.C:
			case chunk, ok := <-chunks:
				if !ok {
					t.Fatal("terminal closed while waiting for Ctrl+L")
				}
				output.WriteString(chunk)
			case <-ctx.Done():
				t.Fatalf("waiting for cleared screen %q: %v; screen: %q", want, ctx.Err(), display)
			}
		}
	}

	currentUser, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	awaitScreen("╰─ " + currentUser.Username + " (local)")
	await("NATT# ")
	send("conf t")
	await("NATT# conf t\r\n")
	send("theme flash:themes/natt.theme")
	await("NATT(config)# theme flash:themes/natt.theme\r\n")
	send("do show run theme")
	await("NATT(config)*# do show run theme\r\n")
	await("theme flash:themes/natt.theme\r\n")
	send("no theme")
	await("NATT(config)*# no theme\r\n")
	send("end")
	await("NATT(config)# end\r\n")
	awaitPrompt("NATT# ")
	if _, err := io.WriteString(stdin, "\x1b[200~conf t\nhostname ROUTER\nhostname NATT\nend\n\x1b[201~"); err != nil {
		t.Fatal(err)
	}
	await("NATT# conf t\r\n")
	await("NATT(config)# hostname ROUTER\r\n")
	await("ROUTER(config)*# hostname NATT\r\n")
	await("NATT(config)# end\r\n")
	awaitPrompt("NATT# ")
	if _, err := io.WriteString(stdin, "\x1b[200~conf t\nnot-a-command\nhostname BAD\nend\n\x1b[201~"); err != nil {
		t.Fatal(err)
	}
	await("NATT# conf t\r\n")
	await("NATT(config)# not-a-command\r\n")
	await(`% unknown command "not-a-command"`)
	await("% Paste stopped; remaining lines were not run.")
	awaitPrompt("NATT(config)# ")
	send("end")
	await("NATT(config)# end\r\n")
	awaitPrompt("NATT# ")
	send("help")
	await("NATT# help\r\n")
	await(`% unknown command "help"`)
	awaitPrompt("NATT# ")
	if _, err := io.WriteString(stdin, "\x1b[A"); err != nil {
		t.Fatal(err)
	}
	awaitPrompt("NATT# help")
	if _, err := io.WriteString(stdin, "\x1b[B"); err != nil {
		t.Fatal(err)
	}
	awaitPrompt("NATT# ")
	if _, err := io.WriteString(stdin, "?"); err != nil {
		t.Fatal(err)
	}
	await("NATT# ?\r\n")
	await("Show application information")
	if _, err := io.WriteString(stdin, "show proj\t"); err != nil {
		t.Fatal(err)
	}
	send("status")
	await("NATT# show project status\r\n")
	await("Total: 0 projects")
	if _, err := io.WriteString(stdin, "show project status\t"); err != nil {
		t.Fatal(err)
	}
	await("NATT# show project status\r\n")
	await("active  archived  completed")
	if _, err := io.WriteString(stdin, "?"); err != nil {
		t.Fatal(err)
	}
	await("NATT# show project status ?\r\n")
	await("active     show active projects")
	await("archived   show archived projects")
	await("completed  show completed projects")
	await("<cr>")
	send("active")
	await("NATT# show project status active\r\n")
	await("Total: 0 projects")
	send("show version")
	await("NATT# show version\r\n")
	await("NATT Software, Version v1.2.3")
	await("Projects: 0  Tasks: 0  Tags: 0")
	if _, err := io.WriteString(stdin, "show project statu"); err != nil {
		t.Fatal(err)
	}
	awaitScreen("NATT# show project statu")
	if _, err := io.WriteString(stdin, "\x0c"); err != nil {
		t.Fatal(err)
	}
	awaitClearedScreen("NATT# show project statu")
	send("s")
	await("NATT# show project status\r\n")
	await("Total: 0 projects")
	send("configure terminal")
	await("NATT# configure terminal\r\n")
	if _, err := io.WriteString(stdin, "project ?"); err != nil {
		t.Fatal(err)
	}
	await("NATT(config)# project ?\r\n")
	await("% usage: project <name>")
	await("project  Create or edit a project")
	if _, err := io.WriteString(stdin, "test ?"); err != nil {
		t.Fatal(err)
	}
	await("NATT(config)# project test ?\r\n")
	await("<cr>")
	send("")
	await("NATT(config)# project test \r\n")
	if _, err := io.WriteString(stdin, "description ?"); err != nil {
		t.Fatal(err)
	}
	await("NATT(config-project)*# description ?\r\n")
	await("description  Set the description")
	send("Home lab")
	await("NATT(config-project)*# description Home lab\r\n")
	send("end")
	await("NATT(config-project)*# end\r\n")
	send("show project status")
	await("NATT*# show project status\r\n")
	await("NAME      STATUS   DESCRIPTION\r\n")
	await("--------- -------- --------------------------\r\n")
	await("test      active   Home lab\r\n")
	await("Total: 1 projects")
	send("show logging last 1 reverse")
	await("NATT*# show logging last 1 reverse\r\n")
	await("Log Buffer (1048576 bytes):")
	await(`Project "test" updated`)
	send("show running-config")
	await("NATT*# show running-config\r\n")
	await("project test")
	send("write memory")
	await("NATT*# write memory\r\n")
	await("Configuration saved.")
	send("configure terminal")
	await("NATT# configure terminal\r\n")
	if _, err := io.WriteString(stdin, "tag?"); err != nil {
		t.Fatal(err)
	}
	await("NATT(config)# tag?\r\n")
	await("tag  Create or edit a tag")
	if _, err := io.WriteString(stdin, " ?"); err != nil {
		t.Fatal(err)
	}
	await("NATT(config)# tag ?\r\n")
	await("% usage: tag <name>")
	await("tag  Create or edit a tag")
	send("temp")
	await("NATT(config)# tag temp\r\n")
	send("end")
	await("NATT(config-tag)*# end\r\n")
	send("show tag summary")
	await("NATT*# show tag summary\r\n")
	await("NAME      DESCRIPTION\r\n")
	await("--------- --------------------------\r\n")
	await("temp\r\n")
	await("Total: 1 tags")
	send("reload")
	await("NATT*# reload\r\n")
	awaitScreen("Discard unsaved changes? [y/N]")
	if _, err := io.WriteString(stdin, "\x0c"); err != nil {
		t.Fatal(err)
	}
	awaitClearedScreen("Discard unsaved changes? [y/N]")
	send("n")
	await("Reload cancelled.")
	send("reload")
	await("NATT*# reload\r\n")
	send("y")
	await("Configuration reloaded.")
	send("configure terminal")
	await("NATT# configure terminal\r\n")
	send(`task new "Replace switch"`)
	await("NATT(config)# task new \"Replace switch\"\r\n")
	await("Created task 1.")
	send("status in-progress")
	await("NATT(config-task)*# status in-progress\r\n")
	send("end")
	await("NATT(config-task)*# end\r\n")
	send("show task status")
	await("NATT*# show task status\r\n")
	await("in-progress")
	await("Replace switch")
	send("use project default")
	await("NATT*# use project default\r\n")
	send("show task status")
	await("NATT(project-default)*# show task status\r\n")
	await("Replace switch")
	send("task 1")
	await("NATT(project-default)*# task 1\r\n")
	send("status completed")
	await("NATT(project-default-task-1)*# status completed\r\n")
	send("exit")
	await("NATT(project-default-task-1)*# exit\r\n")
	send("show task status completed")
	await("NATT(project-default)*# show task status completed\r\n")
	await("Replace switch")
	send("end")
	await("NATT(project-default)*# end\r\n")
	send("write memory")
	await("Configuration saved.")
	send("configure terminal")
	await("NATT# configure terminal\r\n")
	send("no task 1")
	await("NATT(config)# no task 1\r\n")
	awaitScreen("Delete task 1? [y/N]")
	send("n")
	await("Task deletion cancelled.")
	send("no task 1")
	await("NATT(config)# no task 1\r\n")
	send("y")
	await("Task 1 deleted.")
	send("end")
	await("NATT(config)*# end\r\n")
	send("show task status all")
	await("Total: 0 tasks")
	send("write memory")
	await("Configuration saved.")
	send("configure terminal")
	await("NATT# configure terminal\r\n")
	send("task new another")
	await("Created task 2.")
	send("end")
	await("NATT(config-task)*# end\r\n")
	send("write memory")
	await("Configuration saved.")
	send("configure terminal")
	await("NATT# configure terminal\r\n")
	send("task 2")
	await("NATT(config)# task 2\r\n")
	send("project test")
	await("NATT(config-task)# project test\r\n")
	send("exit")
	await("NATT(config-task)*# exit\r\n")
	send("no project test")
	await("% project \"test\" is referenced by task 2")
	awaitScreen("Delete project \"test\" and 1 associated task? [y/N]")
	send("n")
	await("Project deletion cancelled.")
	send("no project test")
	await("% project \"test\" is referenced by task 2")
	send("y")
	await("Project \"test\" and 1 task deleted.")
	send("end")
	await("NATT(config)*# end\r\n")
	send("reload")
	awaitScreen("Discard unsaved changes? [y/N]")
	send("y")
	await("Configuration reloaded.")
	send("exit")
	await("NATT# exit\r\n")
	if err := cmd.Wait(); err != nil {
		waited = true
		t.Fatalf("interactive shell: %v; output: %q", err, output.String())
	}
	waited = true
	if ctx.Err() != nil {
		t.Fatalf("interactive transcript timed out: %v", ctx.Err())
	}
	saved, err := (storage.FlashStartup{Flash: storage.Flash{Directory: filepath.Join(paths.Directory, "flash")}}).Load()
	if err != nil || saved.Version != "v1.2.3" || len(saved.Projects) != 1 ||
		saved.Projects[0].Name != "test" || len(saved.Tasks) != 1 ||
		saved.Tasks[0].ID != 2 || saved.Tasks[0].Title != "another" {
		t.Fatalf("saved configuration: %+v, %v", saved, err)
	}
}
