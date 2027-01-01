package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	"github.com/bitcanon/natt/internal/storage"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func testSSHClient(t *testing.T, binary, home string) {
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
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	publicKey, err := ssh.NewPublicKey(&private.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	identity := filepath.Join(t.TempDir(), "identity")
	if err := os.WriteFile(identity, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateKey}), 0o600); err != nil {
		t.Fatal(err)
	}
	password := "test-ssh-password"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.Default()
	cfg.Version = "test"
	cfg.Users = []model.User{{
		Name: "admin", Privilege: model.PrivilegeAdmin, PasswordHash: hash,
		SSHKeys: []string{strings.TrimSpace(string(ssh.MarshalAuthorizedKey(publicKey)))},
	}}
	currentUser, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	if currentUser.Username != "admin" {
		cfg.Users = append(cfg.Users, model.User{
			Name: currentUser.Username, Privilege: model.PrivilegeAdmin, PasswordHash: hash,
			SSHKeys: []string{strings.TrimSpace(string(ssh.MarshalAuthorizedKey(publicKey)))},
		})
	}
	flash := storage.Flash{Directory: filepath.Join(paths.Directory, "flash")}
	if err := flash.Ensure(); err != nil {
		t.Fatal(err)
	}
	if err := (storage.FlashStartup{Flash: flash}).Initialize(cfg); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	server := exec.CommandContext(ctx, binary, "serve", "--listen", "127.0.0.1:0")
	server.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home)
	stderr, err := server.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := server.Process.Signal(os.Interrupt); err != nil && ctx.Err() == nil {
			t.Error(err)
		}
		if err := server.Wait(); err != nil && ctx.Err() == nil {
			t.Errorf("SSH server: %v", err)
		}
	}()
	startup := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stderr).ReadString('\n')
		startup <- line
	}()
	var port string
	select {
	case line := <-startup:
		_, port, _ = strings.Cut(strings.TrimSpace(line), "127.0.0.1:")
		if port == "" {
			t.Fatalf("SSH server did not start: %q", line)
		}
	case <-ctx.Done():
		t.Fatal("SSH server did not start")
	}
	if output, err := exec.Command(binary, "serve").CombinedOutput(); err == nil || !strings.Contains(string(output), "configuration is in use") {
		t.Fatalf("local process did not respect server lock: %v\n%s", err, output)
	}
	for _, args := range [][]string{{"--help"}, {"--version"}, {"127.0.0.1", "--help"}, {"completion", "bash"}} {
		if output, err := exec.Command(binary, args...).CombinedOutput(); err != nil {
			t.Fatalf("%v blocked by server lock: %v\n%s", args, err, output)
		}
	}

	for _, mode := range []string{"password", "explicit", "default", "default-ed25519", "encrypted-default", "explicit-override", "agent", "login-flag", "login-override"} {
		for _, name := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
			err := os.Remove(filepath.Join(home, ".ssh", name))
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
		args := ""
		agentSocket := ""
		var agentListener net.Listener
		var agentDone chan error
		if mode == "agent" {
			agentSocket = filepath.Join(t.TempDir(), "agent.sock")
			agentListener, err = net.Listen("unix", agentSocket)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { agentListener.Close() })
			keyring := agent.NewKeyring()
			if err := keyring.Add(agent.AddedKey{PrivateKey: private}); err != nil {
				t.Fatal(err)
			}
			agentDone = make(chan error, 1)
			go func() {
				conn, err := agentListener.Accept()
				if err != nil {
					agentDone <- err
					return
				}
				defer conn.Close()
				agentDone <- agent.ServeAgent(keyring, conn)
			}()
		}
		if mode == "explicit" || mode == "explicit-override" {
			args = " --identity '" + strings.ReplaceAll(identity, "'", "'\\''") + "'"
		}
		if mode == "default" || mode == "default-ed25519" || mode == "encrypted-default" {
			sshDir := filepath.Join(home, ".ssh")
			if err := os.MkdirAll(sshDir, 0o700); err != nil {
				t.Fatal(err)
			}
			data := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateKey})
			if mode == "encrypted-default" {
				block, err := ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte("secret-key-passphrase"))
				if err != nil {
					t.Fatal(err)
				}
				data = pem.EncodeToMemory(block)
			}
			identityName := "id_rsa"
			if mode == "default-ed25519" {
				identityName = "id_ed25519"
			}
			if err := os.WriteFile(filepath.Join(sshDir, identityName), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		target := "admin@127.0.0.1"
		if mode == "password" || mode == "login-flag" {
			target = "127.0.0.1"
		} else if mode == "login-override" {
			target = "wrong-user@127.0.0.1"
		}
		if mode == "login-flag" {
			args += " -l " + currentUser.Username
		} else if mode == "login-override" {
			args += " --login admin"
		}
		command := fmt.Sprintf("stty rows 24 cols 80; exec '%s' --port %s%s %s", strings.ReplaceAll(binary, "'", "'\\''"), port, args, target)
		client := exec.CommandContext(ctx, script, "-q", "-e", "-c", command, "/dev/null")
		client.Env = append(os.Environ(), "TERM=xterm-256color", "HOME="+home, "USERPROFILE="+home, "SSH_AUTH_SOCK="+agentSocket)
		input, err := client.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		output, err := client.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := client.Start(); err != nil {
			t.Fatal(err)
		}
		screen := cvt.NewSafeEmulator(80, 24)
		go io.Copy(io.Discard, screen)
		go io.Copy(screen, output)
		await := func(want string) {
			t.Helper()
			ticker := time.NewTicker(10 * time.Millisecond)
			defer ticker.Stop()
			for {
				display := ansi.Strip(screen.Render())
				if strings.Contains(display, want) {
					return
				}
				select {
				case <-ticker.C:
				case <-ctx.Done():
					t.Fatalf("waiting for %q: %v; screen:\n%s", want, ctx.Err(), display)
				}
			}
		}
		if mode == "password" {
			await("Trust this host?")
			if _, err := io.WriteString(input, "yes\r"); err != nil {
				t.Fatal(err)
			}
		}
		if mode == "password" || mode == "login-flag" || mode == "login-override" {
			await("'s password:")
			if _, err := io.WriteString(input, password+"\r"); err != nil {
				t.Fatal(err)
			}
		}
		if mode == "encrypted-default" {
			await("SSH identity passphrase:")
			if _, err := io.WriteString(input, "secret-key-passphrase\r"); err != nil {
				t.Fatal(err)
			}
		}
		await("NATT# ")
		if mode == "default" {
			ticker := time.NewTicker(10 * time.Millisecond)
			defer ticker.Stop()
			for {
				lines := strings.Split(ansi.Strip(screen.Render()), "\n")
				visible := false
				for row, line := range lines {
					if col := strings.Index(line, "NATT# "); col >= 0 {
						cell := screen.CellAt(ansi.StringWidth(line[:col])+len("NATT# "), row)
						visible = cell != nil && cell.Style.Attrs&uv.AttrReverse != 0
						if visible {
							break
						}
					}
				}
				if visible {
					break
				}
				select {
				case <-ticker.C:
				case <-ctx.Done():
					t.Fatal("SSH client did not display the prompt cursor")
				}
			}
		}
		for _, secret := range []string{password, "secret-key-passphrase"} {
			if strings.Contains(ansi.Strip(screen.Render()), secret) {
				t.Fatal("SSH secret was echoed")
			}
		}
		if mode == "password" {
			for _, step := range []struct {
				input string
				want  string
			}{
				{"configure terminal\r", "NATT(config)# "},
				{"user remote-reader\r", "NATT(config-user)*# "},
				{"privilege read-only\r", "NATT(config-user)*# "},
				{"password\r", "Password: "},
				{"new-reader-password\r", "Confirm password: "},
				{"new-reader-password\r", "Password updated."},
				{"end\r", "NATT*# "},
				{"write memory\r", "Configuration saved."},
			} {
				if _, err := io.WriteString(input, step.input); err != nil {
					t.Fatal(err)
				}
				await(step.want)
				if strings.Contains(ansi.Strip(screen.Render()), "new-reader-password") {
					t.Fatal("new password was echoed")
				}
			}
			data, err := os.ReadFile(filepath.Join(paths.Directory, "flash", interpreter.StartupFlashName))
			if err != nil || strings.Contains(string(data), "new-reader-password") ||
				!strings.Contains(string(data), "user remote-reader\n privilege read-only\n password encrypted $argon2id$") {
				t.Fatalf("new user not securely persisted: %v", err)
			}
		}
		if _, err := io.WriteString(input, "show version\r"); err != nil {
			t.Fatal(err)
		}
		await("NATT Software, Version v1.2.3")
		if _, err := io.WriteString(input, "exit\r"); err != nil {
			t.Fatal(err)
		}
		if err := client.Wait(); err != nil {
			t.Fatalf("NATT SSH client (%s): %v", mode, err)
		}
		if agentDone != nil {
			if err := <-agentDone; err != nil && err != io.EOF {
				t.Fatalf("SSH agent: %v", err)
			}
		}
		input.Close()
		screen.Close()
	}
}
