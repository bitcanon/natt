package cmd

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/storage"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func testSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func TestSSHWriteErasePreservesAdministrator(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{Directory: filepath.Join(dir, "config")}
	flash := storage.Flash{Directory: filepath.Join(dir, "flash")}
	err := withState(paths, flash.Directory, func(state *nruntime.Runtime, store interpreter.Store, local *interpreter.Session) error {
		hostKey, userKey := testSigner(t), testSigner(t)
		key := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(userKey.PublicKey())))
		hash, err := auth.HashPassword("a unique administrator password")
		if err != nil {
			return err
		}
		if err := state.Update(func(cfg *model.Config) error {
			auth.FindUser(*cfg, "admin").PasswordHash = hash
			cfg.AccessLists = []model.AccessList{{Name: "TEAM", Entries: []model.AccessEntry{{Seq: 10, Permit: true, Project: model.AnyProject}}}}
			cfg.Users = append(cfg.Users, model.User{
				Name: "ops", Privilege: model.PrivilegeAdmin, PasswordHash: hash, SSHKeys: []string{key},
				AccessGroups: []string{"TEAM"}, Theme: "flash:themes/natt.theme", Email: "ops@example.com", InfobarTop: true,
			})
			return nil
		}); err != nil {
			return err
		}
		if _, err := local.Execute("write memory"); err != nil {
			return err
		}
		if err := flash.Save("backup", state.Running(), false); err != nil {
			return err
		}
		hostKeyPath := filepath.Join(paths.Directory, "ssh_host_ed25519_key")
		if err := os.WriteFile(hostKeyPath, []byte("existing host key"), 0o600); err != nil {
			return err
		}

		remote := interpreter.New(state, "test")
		remote.SetStore(store)
		remote.SetFlashStore(flash)
		if err := remote.SetRemoteUser("ops"); err != nil {
			return err
		}
		authorized := true
		if err := remote.StartInteractiveAuthorized(func() bool { return authorized }); err != nil {
			return err
		}
		if !remote.CanExecute("write erase ") || remote.CanExecute("write erase full ") ||
			!reflect.DeepEqual(remote.Complete("write "), []string{"erase", "memory", "theme"}) {
			t.Fatal("remote erase help or completion is incorrect")
		}
		pending, err := remote.Execute("write erase")
		if err != nil || pending.ConfirmFlash == nil || !strings.Contains(pending.Output, "permanent unless you have a backup") {
			t.Fatalf("erase confirmation = %+v, %v", pending, err)
		}
		authorized = false
		if _, err := remote.ConfirmFlash(pending.ConfirmFlash); err == nil || !strings.Contains(err.Error(), "credentials") {
			t.Fatalf("revoked credential accepted: %v", err)
		}
		authorized = true
		if err := state.Update(func(cfg *model.Config) error {
			auth.FindUser(*cfg, "ops").Privilege = model.PrivilegeUser
			return nil
		}); err != nil {
			return err
		}
		if _, err := remote.ConfirmFlash(pending.ConfirmFlash); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("demoted administrator accepted: %v", err)
		}
		if err := state.Update(func(cfg *model.Config) error {
			auth.FindUser(*cfg, "ops").Privilege = model.PrivilegeAdmin
			return nil
		}); err != nil {
			return err
		}
		other := interpreter.New(state, "test")
		if err := other.SetRemoteUser("admin"); err != nil {
			return err
		}
		if err := other.StartInteractive(); err != nil {
			return err
		}
		if _, err := remote.Execute("write erase"); err == nil || !strings.Contains(err.Error(), "other sessions") {
			t.Fatalf("erase request accepted with another session: %v", err)
		}
		if _, err := remote.ConfirmFlash(pending.ConfirmFlash); err == nil || !strings.Contains(err.Error(), "other sessions") {
			t.Fatalf("erase accepted with another session: %v", err)
		}
		other.Close()
		remote.Close()

		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- serveSSH(ctx, listener, state, store, flash, hostKey) }()
		defer func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(5 * time.Second):
				t.Error("SSH server did not stop")
			}
		}()
		dial := func(user string, method ssh.AuthMethod) (*ssh.Client, error) {
			return ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{
				User: user, Auth: []ssh.AuthMethod{method}, Timeout: 5 * time.Second,
				HostKeyCallback: ssh.FixedHostKey(hostKey.PublicKey()),
			})
		}
		client, err := dial("ops", ssh.PublicKeys(userKey))
		if err != nil {
			return err
		}
		defer client.Close()
		run := func(opts execOptions) (string, error) {
			t.Helper()
			channel, err := client.NewSession()
			if err != nil {
				return "", err
			}
			defer channel.Close()
			command, err := encodeRemoteExec(opts)
			if err != nil {
				return "", err
			}
			output, err := channel.CombinedOutput(command)
			return string(output), err
		}
		for _, command := range []string{"write erase example", "write erase full"} {
			output, err := run(execOptions{commands: []string{command}, yes: true})
			if err == nil || !strings.Contains(output, "only from the local console") {
				t.Fatalf("%s = %q, %v", command, output, err)
			}
		}
		output, err := run(execOptions{commands: []string{"write erase"}})
		if err == nil || !strings.Contains(output, "confirmation required") || !strings.Contains(output, "WARNING: ALL CURRENT CONFIGURATION") {
			t.Fatalf("unconfirmed erase = %q, %v", output, err)
		}
		if len(state.Running().Projects) == 0 {
			t.Fatal("unconfirmed erase changed configuration")
		}
		output, err = run(execOptions{commands: []string{"write erase | exclude WARNING"}, json: true})
		var report execReport
		if err == nil || json.Unmarshal([]byte(output), &report) != nil || len(report.Results) != 1 ||
			!strings.Contains(report.Results[0].Output, "WARNING: ALL CURRENT CONFIGURATION") {
			t.Fatalf("JSON erase warning = %q, %v", output, err)
		}
		output, err = run(execOptions{commands: []string{"write erase"}, yes: true})
		if err != nil || !strings.Contains(output, "WARNING: ALL CURRENT CONFIGURATION") || !strings.Contains(output, "login was retained") {
			t.Fatalf("confirmed erase = %q, %v", output, err)
		}
		running, saved := state.Running(), state.Startup()
		wantUser := model.User{Name: "ops", Privilege: model.PrivilegeAdmin, PasswordHash: hash, SSHKeys: []string{key}}
		if len(running.Users) != 1 || !reflect.DeepEqual(running.Users[0], wantUser) || !reflect.DeepEqual(running, saved) ||
			len(running.Projects) != 0 || len(running.Tasks) != 0 || len(running.AccessLists) != 0 {
			t.Fatalf("reset configuration = %+v", running)
		}
		persisted, err := store.Load()
		if err != nil || !reflect.DeepEqual(persisted, running) {
			t.Fatalf("saved reset configuration = %+v, %v", persisted, err)
		}
		if exists, err := flash.Exists("backup"); err != nil || !exists {
			t.Fatalf("reset removed backup: %v, %v", exists, err)
		}
		if _, err := os.Stat(hostKeyPath); err != nil {
			t.Fatalf("reset removed SSH host key: %v", err)
		}
		for _, method := range []ssh.AuthMethod{ssh.PublicKeys(userKey), ssh.Password("a unique administrator password")} {
			reconnected, err := dial("ops", method)
			if err != nil {
				t.Fatalf("retained credentials cannot reconnect: %v", err)
			}
			reconnected.Close()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSSHRemoteCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("APPDATA", filepath.Join(dir, "config"))
	t.Setenv("SSH_AUTH_SOCK", "")
	paths, err := config.UserPaths()
	if err != nil {
		t.Fatal(err)
	}
	if err := initializeCLISettings(paths); err != nil {
		t.Fatal(err)
	}

	hostKey := testSigner(t)
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyBlock, err := ssh.MarshalPrivateKey(privateKey, "")
	if err != nil {
		t.Fatal(err)
	}
	identity := filepath.Join(dir, "identity")
	if err := os.WriteFile(identity, pem.EncodeToMemory(keyBlock), 0o600); err != nil {
		t.Fatal(err)
	}
	userKey, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	key := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(userKey.PublicKey())))
	hash, err := auth.HashPassword("not the default password")
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.Default()
	cfg.Version = "test"
	cfg.Users = []model.User{
		{Name: "admin", Privilege: model.PrivilegeAdmin, PasswordHash: hash, SSHKeys: []string{key}},
		{Name: "alice", Privilege: model.PrivilegeUser, SSHKeys: []string{key}, AccessGroups: []string{"ALL"}},
		{Name: "reader", Privilege: model.PrivilegeReadOnly, SSHKeys: []string{key}, AccessGroups: []string{"ALL"}},
	}
	cfg.AccessLists = []model.AccessList{{Name: "ALL", Entries: []model.AccessEntry{{Seq: 10, Permit: true, Project: model.AnyProject}}}}
	store := storage.File{Path: filepath.Join(dir, "startup.config")}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(cfg)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	known := knownhosts.Line([]string{knownhosts.Normalize(listener.Addr().String())}, hostKey.PublicKey())
	if err := os.WriteFile(filepath.Join(paths.Directory, "known_hosts"), []byte(known+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serveSSH(ctx, listener, state, store, storage.Flash{Directory: filepath.Join(dir, "flash")}, hostKey)
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("SSH server did not stop")
		}
	}()

	run := func(user string, args ...string) (string, string, error) {
		t.Helper()
		command := newRootCommand()
		var out, errOut bytes.Buffer
		command.SetOut(&out)
		command.SetErr(&errOut)
		command.SetArgs(append([]string{user + "@127.0.0.1", "-p", port, "-i", identity}, args...))
		err := command.Execute()
		return out.String(), errOut.String(), err
	}
	hasProject := func(cfg model.Config, name string) bool {
		for _, project := range cfg.Projects {
			if project.Name == name {
				return true
			}
		}
		return false
	}
	out, errOut, err := run("admin", "-c", "show task status")
	if err != nil || errOut != "" || !strings.Contains(out, "Total: 0 tasks") || strings.Contains(out, "NATT#") {
		t.Fatalf("remote show: %q, %q, %v", out, errOut, err)
	}
	out, errOut, err = run("admin", "-c", "show task status", "--json")
	var report execReport
	if err != nil || errOut != "" || json.Unmarshal([]byte(out), &report) != nil || !report.OK || report.Saved || len(report.Results) != 1 {
		t.Fatalf("remote JSON: %q, %q, %v", out, errOut, err)
	}
	out, errOut, err = run("admin", "-c", "conf t", "-c", "project remote", "-c", "end")
	if err != nil || errOut != "" || !hasProject(state.Running(), "remote") || hasProject(state.Startup(), "remote") {
		t.Fatalf("unsaved remote changes: %q, %q, %v", out, errOut, err)
	}
	out, errOut, err = run("admin", "-c", "conf t", "-c", "project partial", "-c", "bogus", "-c", "project skipped")
	if err == nil || !Reported(err) || errOut == "" || !hasProject(state.Running(), "partial") ||
		hasProject(state.Running(), "skipped") || hasProject(state.Startup(), "partial") {
		t.Fatalf("failed remote batch: %q, %q, %v", out, errOut, err)
	}
	out, errOut, err = run("reader", "-c", "configure terminal")
	if err == nil || errOut == "" {
		t.Fatalf("reader changed configuration: %q, %q, %v", out, errOut, err)
	}
	out, errOut, err = run("reader", "-c", "show task status")
	if err != nil || errOut != "" || hasProject(state.Startup(), "remote") {
		t.Fatalf("reader show changed startup configuration: %q, %q, %v", out, errOut, err)
	}
	out, errOut, err = run("admin", "-c", "write memory")
	if err != nil || errOut != "" || !hasProject(state.Startup(), "remote") || !hasProject(state.Startup(), "partial") {
		t.Fatalf("explicit remote save: %q, %q, %v", out, errOut, err)
	}
	out, errOut, err = run("alice", "-c", "conf t", "-c", "task new User task", "-c", "end")
	if err != nil || errOut != "" || len(state.Running().Tasks) != 1 || len(state.Startup().Tasks) != 0 {
		t.Fatalf("user changes were unexpectedly saved: %q, %q, %v", out, errOut, err)
	}
	out, errOut, err = run("admin", "-c", "conf t", "-c", "no task 1")
	if err == nil || !strings.Contains(errOut, "confirmation required") || len(state.Running().Tasks) != 1 {
		t.Fatalf("unconfirmed deletion: %q, %q, %v", out, errOut, err)
	}
	out, errOut, err = run("admin", "-c", "conf t", "-c", "no task 1", "--yes")
	if err != nil || errOut != "" || len(state.Running().Tasks) != 0 {
		t.Fatalf("confirmed deletion: %q, %q, %v", out, errOut, err)
	}
	out, errOut, err = run("admin", "-c", "not-a-command", "--json")
	if err == nil || !Reported(err) || errOut != "" || json.Unmarshal([]byte(out), &report) != nil || report.OK {
		t.Fatalf("remote JSON error: %q, %q, %v", out, errOut, err)
	}

	client, err := ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{
		User: "admin", Auth: []ssh.AuthMethod{ssh.PublicKeys(userKey)}, Timeout: 5 * time.Second,
		HostKeyCallback: ssh.FixedHostKey(hostKey.PublicKey()),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	output, err := session.Output("show project status")
	if err != nil || !strings.Contains(string(output), "remote") {
		t.Fatalf("standard SSH exec = %q, %v", output, err)
	}
	if err := state.Update(func(cfg *model.Config) error {
		for i := range cfg.Users {
			if cfg.Users[i].Name == "admin" {
				cfg.Users[i].SSHKeys = nil
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	stale, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer stale.Close()
	if err := stale.Run("show task status"); err == nil {
		t.Fatal("revoked credentials accepted for SSH exec")
	}
}

func TestSSHRejectedKeyLogging(t *testing.T) {
	hash, err := auth.HashPassword("changed locally")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		password    string
		usePassword bool
		success     bool
	}{
		{name: "key then password", password: "changed locally", usePassword: true, success: true},
		{name: "key only"},
		{name: "key then wrong password", password: "wrong", usePassword: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hostKey, unknownKey := testSigner(t), testSigner(t)
			cfg := model.Default()
			cfg.Logging.Level = "informational"
			cfg.Users = []model.User{{Name: "admin", Privilege: model.PrivilegeAdmin, PasswordHash: hash}}
			state := nruntime.New(cfg)
			flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
			logBuffer := &storage.LogBuffer{Flash: flash}
			state.SetLogger(logBuffer)
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- serveSSH(ctx, listener, state, nil, flash, hostKey) }()
			defer func() {
				cancel()
				if err := <-done; err != nil {
					t.Error(err)
				}
			}()

			prompted := make(chan struct{})
			release := make(chan struct{}, 1)
			defer close(release)
			methods := []ssh.AuthMethod{ssh.PublicKeys(unknownKey)}
			if tc.usePassword {
				methods = append(methods, ssh.PasswordCallback(func() (string, error) {
					close(prompted)
					<-release
					return tc.password, nil
				}))
			}
			type dialResult struct {
				client *ssh.Client
				err    error
			}
			result := make(chan dialResult, 1)
			go func() {
				client, err := ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{
					User: "admin", Auth: methods, Timeout: 5 * time.Second,
					HostKeyCallback: ssh.FixedHostKey(hostKey.PublicKey()),
				})
				result <- dialResult{client, err}
			}()
			if tc.usePassword {
				select {
				case <-prompted:
				case <-time.After(5 * time.Second):
					t.Fatal("password prompt not reached")
				}
				logs, err := logBuffer.Read()
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(strings.Join(logs, "\n"), "LOGIN_FAILED") {
					t.Fatalf("rejected key logged as a failed login before password entry: %v", logs)
				}
				release <- struct{}{}
			}
			var dialed dialResult
			select {
			case dialed = <-result:
			case <-time.After(5 * time.Second):
				t.Fatal("SSH authentication did not complete")
			}
			if dialed.client != nil {
				defer dialed.client.Close()
			}
			if (dialed.err == nil) != tc.success {
				t.Fatalf("SSH authentication error = %v, success = %v", dialed.err, tc.success)
			}
			want := "LOGIN_FAILED"
			if tc.success {
				want = "LOGIN_SUCCESS"
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				logs, err := logBuffer.Read()
				if err != nil {
					t.Fatal(err)
				}
				logText := strings.Join(logs, "\n")
				if strings.Contains(logText, want) {
					if tc.success && strings.Contains(logText, "LOGIN_FAILED") {
						t.Fatalf("successful login logged as failure: %v", logs)
					}
					if !tc.success && (strings.Count(logText, "LOGIN_FAILED") != 1 || !strings.Contains(logText, `[user: "admin"]`)) {
						t.Fatalf("failed login should be logged once with the user: %v", logs)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("SSH log missing %s: %v", want, logs)
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}

func TestSSHBlocksInitialAdminPassword(t *testing.T) {
	hostKey, userKey := testSigner(t), testSigner(t)
	initial, err := auth.HashPassword(initialAdminPassword)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := auth.HashPassword("changed locally")
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.Default()
	cfg.Logging.Level = "errors"
	cfg.Users = []model.User{{
		Name: "admin", Privilege: model.PrivilegeAdmin, PasswordHash: initial,
		SSHKeys: []string{strings.TrimSpace(string(ssh.MarshalAuthorizedKey(userKey.PublicKey())))},
	}}
	state := nruntime.New(cfg)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	logBuffer := &storage.LogBuffer{Flash: flash}
	state.SetLogger(logBuffer)
	go func() {
		done <- serveSSH(ctx, listener, state, nil, flash, hostKey)
	}()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	dial := func(method ssh.AuthMethod) (*ssh.Client, error) {
		return ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{
			User: "admin", Auth: []ssh.AuthMethod{method}, Timeout: 5 * time.Second,
			HostKeyCallback: ssh.FixedHostKey(hostKey.PublicKey()),
		})
	}
	for i, method := range []ssh.AuthMethod{ssh.Password(initialAdminPassword), ssh.PublicKeys(userKey)} {
		client, err := dial(method)
		if err == nil {
			client.Close()
			t.Fatal("SSH accepted the initial administrator password")
		}
		logs, err := logBuffer.Read()
		if err != nil {
			t.Fatal(err)
		}
		if len(logs) <= i {
			t.Fatalf("blocked SSH attempt not logged at errors level: %v", logs)
		}
		entry := logs[len(logs)-1]
		for _, want := range []string{"%SEC_LOGIN-3-LOGIN_FAILED", "SSH login blocked", "default admin password", "local shell", `[user: "admin"]`, `[source: "127.0.0.1:`} {
			if !strings.Contains(entry, want) {
				t.Errorf("blocked login entry missing %q: %s", want, entry)
			}
		}
	}
	if err := state.Update(func(cfg *model.Config) error {
		cfg.Users[0].PasswordHash = changed
		cfg.Logging.Level = "informational"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if client, err := dial(ssh.Password("wrong")); err == nil {
		client.Close()
		t.Fatal("SSH accepted an incorrect password")
	}
	logs, err := logBuffer.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) == 0 || !strings.Contains(logs[len(logs)-1], "%SEC_LOGIN-4-LOGIN_FAILED: Login failed") {
		t.Fatalf("incorrect password should retain the normal warning: %v", logs)
	}
	client, err := dial(ssh.PublicKeys(userKey))
	if err != nil {
		t.Fatalf("SSH rejected a changed password: %v", err)
	}
	client.Close()
}

func TestDemoUserSSHLoginAfterAdminPasswordChange(t *testing.T) {
	cfg, err := demoConfig(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	flash := storage.Flash{Directory: filepath.Join(dir, "flash")}
	if err := flash.Ensure(); err != nil {
		t.Fatal(err)
	}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	if err := flash.Save("demo", cfg, false); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(model.Default())
	store := storage.File{Path: filepath.Join(dir, "startup.config")}
	session := interpreter.New(state, "test")
	session.SetStore(store)
	session.SetFlashStore(flash)
	result, err := session.Execute("copy flash:demo.config running-config")
	if err != nil || result.ConfirmFlash == nil {
		t.Fatalf("load demo confirmation: %v", err)
	}
	if _, err := session.ConfirmFlash(result.ConfirmFlash); err != nil {
		t.Fatal(err)
	}
	if blocked, err := initialPasswordInUse(state.Running()); err != nil || !blocked {
		t.Fatalf("demo should require changing the initial admin password: blocked=%v err=%v", blocked, err)
	}
	for _, line := range []string{"configure terminal", "user admin"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	if err := session.SetPassword("a new admin password"); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"end", "write memory"} {
		if _, err := session.Execute(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	saved, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	state = nruntime.New(saved)
	hostKey := testSigner(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveSSH(ctx, listener, state, store, flash, hostKey) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	client, err := ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{
		User: "bjorn", Auth: []ssh.AuthMethod{ssh.Password(initialAdminPassword)}, Timeout: 5 * time.Second,
		HostKeyCallback: ssh.FixedHostKey(hostKey.PublicKey()),
	})
	if err != nil {
		t.Fatalf("demo user login after changing admin password: %v", err)
	}
	client.Close()
}

func TestHostKeysArePersistentAndVerified(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "host_key")
	first, err := loadHostKey(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := loadHostKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(first.PublicKey().Marshal()) != string(second.PublicKey().Marshal()) {
		t.Fatal("server host key changed across restarts")
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := loadHostKey(path); err == nil {
			t.Fatal("insecure host-key permissions accepted")
		}
	}
	known := filepath.Join(dir, "known_hosts")
	address := "127.0.0.1:2222"
	if err := os.WriteFile(known, []byte(knownhosts.Line([]string{address}, first.PublicKey())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 2222}
	check := hostKeyCallback(known)
	if err := check(address, remote, first.PublicKey()); err != nil {
		t.Fatalf("known SSH host was rejected: %v", err)
	}
	if err := check(address, remote, testSigner(t).PublicKey()); err == nil {
		t.Fatal("changed SSH host key was accepted")
	}
}

func TestSSHMultipleSessionsAndLiveLimit(t *testing.T) {
	hostKey, userKey := testSigner(t), testSigner(t)
	key := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(userKey.PublicKey())))
	cfg := model.Default()
	cfg.Version = "test"
	cfg.Projects = []model.Project{{Name: "home", Status: model.ProjectActive}}
	cfg.Tasks = []model.Task{{ID: 42, Title: "Example", Project: "home", Status: model.TaskPending, Priority: model.PriorityNormal}}
	cfg.NextTaskID = 43
	cfg.Users = []model.User{
		{Name: "admin", Privilege: model.PrivilegeAdmin, SSHKeys: []string{key}},
		{Name: "other", Privilege: model.PrivilegeAdmin, SSHKeys: []string{key}},
	}
	state := nruntime.New(cfg)
	state.SetTheme("", map[string]string{"chat-muted-notice": "red"})
	store := storage.File{Path: filepath.Join(t.TempDir(), "startup.config")}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	serverDone := make(chan error, 1)
	go func() { serverDone <- serveSSH(ctx, listener, state, store, flash, hostKey) }()
	defer func() {
		cancel()
		select {
		case err := <-serverDone:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("SSH server did not stop")
		}
	}()
	dial := func(user string) *ssh.Client {
		t.Helper()
		client, err := ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{
			User: user, Auth: []ssh.AuthMethod{ssh.PublicKeys(userKey)}, Timeout: 5 * time.Second,
			HostKeyCallback: ssh.FixedHostKey(hostKey.PublicKey()),
		})
		if err != nil {
			t.Fatal(err)
		}
		return client
	}
	admin, other := dial("admin"), dial("other")
	defer admin.Close()
	defer other.Close()
	screens := []*testSSHScreen{
		openTestSSHScreen(t, admin, "xterm"),
		openTestSSHScreen(t, other, "xterm"),
		openTestSSHScreen(t, admin, "xterm"),
		openTestSSHScreen(t, other, "xterm"),
	}
	for _, screen := range screens {
		screen.await("NATT#")
	}
	screens[0].await("╰─ admin (SSH)")
	screens[1].await("╰─ other (SSH)")
	screens[1].send("show task")
	screens[1].await("NATT# show task")
	screens[0].send("chat other \"Can you check task 9?\"\r")
	screens[0].await("Message sent to other.")
	screens[1].await("admin (SSH-01)# Can you check task 9?")
	screens[3].await("admin (SSH-01)# Can you check task 9?")
	if display := ansi.Strip(screens[1].screen.Render()); !regexp.MustCompile(`\[\d{2}:\d{2}\] admin \(SSH-01\)# Can you check task 9\?`).MatchString(display) {
		t.Fatalf("chat timestamp missing from screen: %q", display)
	}
	screens[1].await("NATT# show task")
	screens[1].send("\x15")
	screens[0].send("chat other\r")
	screens[0].await("NATT(chat-other)#")
	screens[0].send("Is this chat working?\r")
	screens[1].await("admin (SSH-01)# Is this chat working?")
	screens[3].await("admin (SSH-01)# Is this chat working?")
	screens[0].send("exit\r")
	screens[0].await("Left chat with other.")
	screens[1].send("chat mute admin\r")
	screens[1].await("Muted admin.")
	screens[0].send("chat other Are you there?\r")
	screens[0].await("other has muted you; message not sent")
	screens[0].awaitPromptColors("other has muted you; message not sent", map[int]ansi.BasicColor{0: ansi.Red})
	screens[3].send("chat unmute admin\r")
	screens[3].await("Unmuted admin.")
	screens[0].send("chat other Back again\r")
	screens[1].await("admin (SSH-01)# Back again")
	screens[3].await("admin (SSH-01)# Back again")
	screens[0].send("conf t\r")
	screens[0].await("NATT(config)#")
	screens[0].send("infobar top\r")
	screens[0].await("╭─ admin (SSH)")
	screens[0].awaitCursorBlink("NATT(config)*# ")
	screens[2].await("╭─ admin (SSH)")
	screens[1].await("╰─ other (SSH)")
	screens[0].send("infobar bottom\r")
	screens[0].await("╰─ admin (SSH)")
	screens[0].awaitCursorBlink("NATT(config)# ")
	screens[2].await("╰─ admin (SSH)")
	screens[0].send("end\r")
	screens[0].await("NATT#")
	screens[0].send("use project home\r")
	screens[0].await("NATT(project-home)#")
	screens[1].send("use project home\r")
	screens[1].await("Project \"home\" is also open by admin.")
	screens[1].await("other (SSH) - with admin (SSH-01)")
	screens[0].await("admin (SSH) - with other (SSH-02)")
	screens[0].send("task 42\r")
	screens[0].await("NATT(project-home-task-42)#")
	screens[1].send("task 42\r")
	screens[1].await("other (SSH) - locked by admin (SSH-01)")
	screens[0].await("admin (SSH) - editing task 42 - viewed by other (SSH-02)")
	screens[1].send("exit\r")
	screens[1].send("exit\r")
	screens[0].send("exit\r")
	screens[0].await("NATT(project-home)#")
	screens[0].send("exit\r")
	rejected := func() {
		t.Helper()
		session, err := admin.NewSession()
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		if err := session.RequestPty("xterm", 24, 80, nil); err != nil {
			t.Fatal(err)
		}
		if err := session.Shell(); err == nil {
			t.Fatal("shell accepted above the configured session limit")
		}
	}
	rejected()
	screens[0].send("configure terminal\r")
	screens[0].await("NATT(config)#")
	screens[0].send("ssh max-sessions 5\r")
	deadline := time.Now().Add(5 * time.Second)
	for state.Running().SSHMaxSessions != 5 {
		if time.Now().After(deadline) {
			t.Fatal("live session limit was not updated")
		}
		time.Sleep(10 * time.Millisecond)
	}
	fifth := openTestSSHScreen(t, admin, "xterm")
	fifth.await("NATT*#")
	screens[0].send("ssh max-sessions 2\r")
	deadline = time.Now().Add(5 * time.Second)
	for state.Running().SSHMaxSessions != 2 {
		if time.Now().After(deadline) {
			t.Fatal("live session limit was not updated")
		}
		time.Sleep(10 * time.Millisecond)
	}
	fifth.send("show status\r")
	fifth.await("Hostname: NATT")
	rejected()
	for _, screen := range screens[1:] {
		screen.send("exit\r")
		screen.wait(t)
	}
	rejected()
	if err := fifth.session.Close(); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for state.InteractiveCount() != 1 {
		if time.Now().After(deadline) {
			t.Fatal("abrupt disconnect did not release its session slot")
		}
		time.Sleep(10 * time.Millisecond)
	}
	reused := openTestSSHScreen(t, other, "xterm")
	reused.await("NATT*#")
	reused.send("exit\r")
	reused.wait(t)
	screens[0].send("end\rexit\r")
	screens[0].wait(t)
}

func TestSSHServerSessions(t *testing.T) {
	hostKey, userKey := testSigner(t), testSigner(t)
	adminHash, err := auth.HashPassword("administrator password")
	if err != nil {
		t.Fatal(err)
	}
	readerHash, err := auth.HashPassword("reader password")
	if err != nil {
		t.Fatal(err)
	}
	key := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(userKey.PublicKey())))
	cfg := model.Default()
	cfg.SSHMaxSessions = 1
	cfg.Version = "test"
	cfg.Users = []model.User{
		{Name: "admin", Privilege: model.PrivilegeAdmin, PasswordHash: adminHash},
		{Name: "reader", Privilege: model.PrivilegeReadOnly, PasswordHash: readerHash, SSHKeys: []string{key}, AccessGroups: []string{"VIEW"}},
	}
	cfg.AccessLists = []model.AccessList{{Name: "VIEW", Entries: []model.AccessEntry{{Seq: 10, Permit: true, Project: model.AnyProject, ReadOnly: true}}}}
	store := storage.File{Path: filepath.Join(t.TempDir(), "startup.config")}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	state := nruntime.New(cfg)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	serverDone := make(chan error, 1)
	flash := storage.Flash{Directory: filepath.Join(t.TempDir(), "flash")}
	if err := flash.EnsureThemes(); err != nil {
		t.Fatal(err)
	}
	palette := "color prompt-hostname cyan\ncolor prompt-parentheses white\ncolor prompt-mode bright-blue\ncolor prompt-submode bright-blue\n" +
		"color prompt-separator white\ncolor prompt-project-name cyan\ncolor prompt-unsaved-marker yellow\ncolor prompt-symbol green\n"
	if err := os.WriteFile(filepath.Join(flash.Directory, "themes", "test.theme"), []byte(palette), 0o600); err != nil {
		t.Fatal(err)
	}
	logBuffer := &storage.LogBuffer{Flash: flash}
	state.SetLogger(logBuffer)
	go func() { serverDone <- serveSSH(ctx, listener, state, store, flash, hostKey) }()
	defer func() {
		cancel()
		select {
		case err := <-serverDone:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("SSH server did not stop")
		}
	}()
	dial := func(username string, method ssh.AuthMethod) (*ssh.Client, error) {
		return ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{
			User: username, Auth: []ssh.AuthMethod{method}, Timeout: 5 * time.Second,
			HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
				if string(key.Marshal()) != string(hostKey.PublicKey().Marshal()) {
					return fmt.Errorf("unexpected host key")
				}
				return nil
			},
		})
	}
	if client, err := dial("admin", ssh.Password("wrong")); err == nil {
		client.Close()
		t.Fatal("incorrect password accepted")
	}
	client, err := dial("admin", ssh.Password("administrator password"))
	if err != nil {
		t.Fatal(err)
	}
	session, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Run("echo forbidden"); err == nil {
		t.Fatal("arbitrary OS shell command succeeded")
	}
	session.Close()

	admin := openTestSSHScreen(t, client, "xterm-256color")
	admin.await("NATT# ")
	admin.awaitCursorBlink("NATT# ")
	admin.send("\x1b[200~conf t\nhostname ROUTER\nhostname NATT\nend\n\x1b[201~")
	admin.await("NATT(config)# hostname ROUTER")
	admin.await("ROUTER(config)*# hostname NATT")
	admin.await("NATT(config)# end")
	admin.send("ver")
	admin.await("NATT# ver")
	admin.awaitCursorBlink("NATT# ver")
	admin.send("\x03")
	admin.send("configure terminal\r")
	admin.await("NATT(config)# ")
	admin.send("color prompt-hostname red\r")
	admin.awaitPromptColors("NATT(config)# ", map[int]ansi.BasicColor{0: ansi.Red})
	admin.send("theme flash:themes/natt.theme\r")
	admin.await("NATT(config)# theme flash:themes/natt.theme")
	wantPalette, err := flash.LoadTheme("flash:themes/natt.theme")
	if err != nil {
		t.Fatal(err)
	}
	if got := state.Colors(); state.Running().Theme != "flash:themes/natt.theme" || !reflect.DeepEqual(got.Palette, wantPalette) {
		t.Fatalf("SSH theme change failed: %+v", got)
	}
	admin.send("no theme\r")
	admin.await("NATT(config)*# no theme")
	admin.send("theme flash:themes/test.theme\r")
	admin.await("NATT(config)# theme flash:themes/test.theme")
	admin.send("project remote\r")
	admin.await("NATT(config-project)*# ")
	admin.awaitPromptColors("NATT(config-project)*# ", map[int]ansi.BasicColor{
		0: ansi.Cyan, len("NATT"): ansi.White, len("NATT("): ansi.BrightBlue,
		len("NATT(config"): ansi.White, len("NATT(config-"): ansi.BrightBlue, len("NATT(config-project"): ansi.White,
		len("NATT(config-project)"): ansi.Yellow, len("NATT(config-project)*"): ansi.Green,
	})
	logs, err := logBuffer.Read()
	if err != nil {
		t.Fatal(err)
	}
	logText := strings.Join(logs, "\n")
	for _, expected := range []string{"LOGIN_FAILED", "LOGIN_SUCCESS", `Project "remote" created`, `[user: "admin"]`} {
		if !strings.Contains(logText, expected) {
			t.Errorf("SSH log missing %q:\n%s", expected, logText)
		}
	}
	for _, secret := range []string{"administrator password", "wrong", adminHash, key} {
		if strings.Contains(logText, secret) {
			t.Errorf("SSH log exposed a credential")
		}
	}
	admin.send("end\r")
	admin.await("NATT*# ")
	admin.send("use project remote\r")
	admin.await("NATT(project-remote)*# ")
	admin.awaitPromptColors("NATT(project-remote)*# ", map[int]ansi.BasicColor{
		len("NATT("): ansi.BrightBlue, len("NATT(project"): ansi.White, len("NATT(project-"): ansi.Cyan,
	})
	admin.send("task add SSH notes test\r")
	admin.await("NATT(project-remote-task-1)*# ")
	admin.send("notes edit\r")
	admin.await("Enter notes.")
	admin.send("\x1b[200~SSH note\nend\n.\nstatus completed\n\x1b[201~")
	admin.await("Paste stopped; remaining lines were not run.")
	tasks := state.Running().Tasks
	if len(tasks) != 1 || !reflect.DeepEqual(tasks[0].Notes, []string{"SSH note", "end"}) || tasks[0].Status != model.TaskPending {
		t.Fatalf("SSH notes paste executed commands or lost content: %+v", tasks)
	}
	if err := state.Update(func(cfg *model.Config) error {
		cfg.Tasks = nil
		cfg.NextTaskID = 0
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	admin.send("end\r")
	admin.await("NATT*# ")
	admin.send("copy run remote\r")
	admin.await("Configuration saved to flash:remote.config.")
	if backup, err := flash.Load("remote"); err != nil || len(backup.Projects) != 1 || backup.Projects[0].Name != "remote" {
		t.Fatalf("SSH backup was not saved to the server's flash: %+v, %v", backup, err)
	}
	admin.send("\x0c")
	admin.awaitOnly("NATT*#")
	admin.send("more flash:remote\r")
	admin.await("version test")
	admin.await("--More--")
	admin.send("q")
	admin.awaitPagerClosed()

	second, err := dial("reader", ssh.PublicKeys(userKey))
	if err != nil {
		t.Fatal(err)
	}
	state.SetColorOverride("message-error", "bright-red")
	busy, err := second.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := busy.RequestPty("xterm-256color", 24, 80, nil); err != nil {
		t.Fatal(err)
	}
	if err := busy.Shell(); err == nil {
		t.Fatal("second simultaneous interactive session was accepted")
	}
	busy.Close()
	if state.Colors().Color("message-error") != "bright-red" {
		t.Fatal("rejected session cleared color preview")
	}
	admin.send("show version\r")
	admin.await("Interactive sessions: 1 / 1")
	version := ansi.Strip(admin.screen.Render())
	for _, want := range []string{
		"Mode: SSH server",
		"Server uptime:",
		"SSH listen address: " + listener.Addr().String(),
		"Server connection address: " + client.RemoteAddr().String(),
		"Authenticated SSH clients: 2",
		"admin  " + client.LocalAddr().String() + " (current)",
		"reader  " + second.LocalAddr().String(),
	} {
		if !strings.Contains(version, want) {
			t.Errorf("SSH version output missing %q:\n%s", want, version)
		}
	}
	second.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		admin.send("\x0c")
		admin.awaitOnly("NATT*#")
		admin.send("show version\r")
		admin.await("Interactive sessions: 1 / 1")
		if strings.Contains(ansi.Strip(admin.screen.Render()), "Authenticated SSH clients: 1") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("disconnected SSH client remained in server status")
		}
	}
	stale, err := dial("reader", ssh.Password("reader password"))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		input string
		want  string
	}{
		{"configure terminal\r", "NATT(config)*# "},
		{"user reader\r", "NATT(config-user)*# "},
		{"password\r", "Password: "},
		{"updated password\r", "Confirm password: "},
		{"updated password\r", "Password updated."},
		{"end\r", "NATT*# "},
	} {
		admin.send(step.input)
		admin.await(step.want)
		if step.want == "Password: " {
			admin.awaitCursorBlink("Password: ")
		}
	}
	admin.send("exit\r")
	admin.wait(t)
	client.Close()
	if state.Colors().Color("message-error") == "bright-red" {
		t.Fatal("disconnected session did not clear color preview")
	}

	staleSession, err := stale.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := staleSession.RequestPty("xterm-256color", 24, 80, nil); err != nil {
		t.Fatal(err)
	}
	if err := staleSession.Shell(); err == nil {
		t.Fatal("session authenticated with a replaced password was accepted")
	}
	staleSession.Close()
	stale.Close()
	if rejected, err := dial("reader", ssh.Password("reader password")); err == nil {
		rejected.Close()
		t.Fatal("replaced password was accepted")
	}
	passwordClient, err := dial("reader", ssh.Password("updated password"))
	if err != nil {
		t.Fatal(err)
	}
	passwordClient.Close()

	reader, err := dial("reader", ssh.PublicKeys(userKey))
	if err != nil {
		t.Fatal(err)
	}
	screen := openTestSSHScreen(t, reader, "vt100")
	screen.await("NATT*# ")
	screen.send("show project status\r")
	screen.await("remote")
	screen.send("configure terminal\r")
	screen.await("% unknown command")
	screen.send("\x03\x0c")
	screen.awaitOnly("NATT*#")
	screen.send("dir flash:\r")
	screen.await("% unknown command")
	screen.send("\x03\x0c")
	screen.awaitOnly("NATT*#")
	screen.send("more flash:remote\r")
	screen.await("% unknown command")
	screen.send("\x03show running-config\r")
	screen.await("password encrypted <redacted>")
	display := ansi.Strip(screen.screen.Render())
	newReaderHash := auth.FindUser(state.Running(), "reader").PasswordHash
	for _, secret := range []string{adminHash, readerHash, newReaderHash, key} {
		if strings.Contains(display, secret) {
			t.Fatal("read-only SSH session exposed credentials")
		}
	}
	screen.await("--More--")
	screen.send("q")
	screen.awaitPagerClosed()
	screen.screen.Resize(30, 8)
	if err := screen.session.WindowChange(8, 30); err != nil {
		t.Fatal(err)
	}
	if _, err := screen.session.SendRequest("natt-test-sync", true, nil); err != nil {
		t.Fatal(err)
	}
	screen.send("\x0c")
	screen.awaitOnly("NATT*#")
	screen.awaitCursorBlink("NATT*# ")
	screen.send("show status\r")
	screen.await("Hostname: NATT")
	screen.send("\x0c\x0c")
	screen.awaitOnly("NATT*#")
	screen.send("\x0cshow version\r")
	screen.await("--More--")
	screen.await("NATT Software")
	screen.send("\r")
	screen.await("Session started at")
	if strings.Contains(ansi.Strip(screen.screen.Render()), "Process runtime:") {
		t.Fatal("Enter advanced more than one display line")
	}
	screen.send(" ")
	screen.await("Process runtime:")
	screen.send("q")
	screen.awaitPagerClosed()
	screen.send("\x0c")
	screen.awaitOnly("NATT*#")
	screen.send("show run\r")
	screen.await("--More--")
	screen.await("hostname NATT")
	screen.send("\r\r\r\r\r\r\r")
	screen.await("user admin")
	if strings.Contains(ansi.Strip(screen.screen.Render()), "privilege admin") {
		t.Fatal("Enter skipped lines in running configuration")
	}
	screen.send(" ")
	screen.await("privilege admin")
	screen.send("q")
	screen.awaitPagerClosed()
	screen.send("exit\r")
	screen.wait(t)
	reader.Close()
}

type testSSHScreen struct {
	t       *testing.T
	session *ssh.Session
	input   io.WriteCloser
	screen  *cvt.SafeEmulator
}

func openTestSSHScreen(t *testing.T, client *ssh.Client, terminal string) *testSSHScreen {
	t.Helper()
	session, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	input, err := session.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := session.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := session.RequestPty(terminal, 24, 80, nil); err != nil {
		t.Fatal(err)
	}
	if err := session.Shell(); err != nil {
		t.Fatal(err)
	}
	screen := cvt.NewSafeEmulator(80, 24)
	t.Cleanup(func() { screen.Close() })
	go io.Copy(io.Discard, screen)
	go io.Copy(screen, output)
	return &testSSHScreen{t: t, session: session, input: input, screen: screen}
}

func (s *testSSHScreen) send(text string) {
	s.t.Helper()
	if _, err := io.WriteString(s.input, text); err != nil {
		s.t.Fatal(err)
	}
}

func (s *testSSHScreen) await(text string) {
	s.t.Helper()
	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		display := ansi.Strip(s.screen.Render())
		if strings.Contains(display, text) {
			return
		}
		select {
		case <-ticker.C:
		case <-deadline:
			s.t.Fatalf("waiting for %q; screen:\n%s", text, display)
		}
	}
}

func (s *testSSHScreen) awaitOnly(text string) {
	s.t.Helper()
	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		display := ansi.Strip(s.screen.Render())
		lines := strings.Split(strings.TrimSpace(display), "\n")
		if len(lines) == 2 && strings.TrimSpace(lines[0]) == text &&
			strings.HasPrefix(strings.TrimSpace(lines[1]), "╰─ ") {
			return
		}
		select {
		case <-ticker.C:
		case <-deadline:
			s.t.Fatalf("waiting for cleared screen %q; screen:\n%s", text, display)
		}
	}
}

func (s *testSSHScreen) awaitCursorBlink(prompt string) {
	s.t.Helper()
	deadline := time.After(4 * time.Second)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	visible := false
	for {
		display := ansi.Strip(s.screen.Render())
		for row, line := range strings.Split(display, "\n") {
			col := strings.Index(line, prompt)
			if col < 0 {
				continue
			}
			cell := s.screen.CellAt(ansi.StringWidth(line[:col])+ansi.StringWidth(prompt), row)
			reversed := cell != nil && cell.Style.Attrs&uv.AttrReverse != 0
			if reversed {
				visible = true
			} else if visible {
				return
			}
		}
		select {
		case <-ticker.C:
		case <-deadline:
			s.t.Fatalf("cursor did not blink after %q; screen:\n%s", prompt, display)
		}
	}
}

func (s *testSSHScreen) awaitColored(text string) {
	s.t.Helper()
	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		display := ansi.Strip(s.screen.Render())
		for row, line := range strings.Split(display, "\n") {
			col := strings.Index(line, text)
			if col >= 0 {
				if cell := s.screen.CellAt(ansi.StringWidth(line[:col]), row); cell != nil && cell.Style.Fg == ansi.Cyan {
					return
				}
			}
		}
		select {
		case <-ticker.C:
		case <-deadline:
			s.t.Fatalf("%q was not colored in SSH terminal", text)
		}
	}
}

func (s *testSSHScreen) awaitPromptColors(prompt string, colors map[int]ansi.BasicColor) {
	s.t.Helper()
	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		display := ansi.Strip(s.screen.Render())
		for row, line := range strings.Split(display, "\n") {
			col := strings.Index(line, prompt)
			if col < 0 {
				continue
			}
			matches := true
			for offset, color := range colors {
				cell := s.screen.CellAt(ansi.StringWidth(line[:col])+offset, row)
				if cell == nil || cell.Style.Fg != color {
					matches = false
					break
				}
			}
			if matches {
				return
			}
		}
		select {
		case <-ticker.C:
		case <-deadline:
			s.t.Fatalf("prompt segments were not colored as expected: %q", prompt)
		}
	}
}

func (s *testSSHScreen) awaitPagerClosed() {
	s.t.Helper()
	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		display := ansi.Strip(s.screen.Render())
		if !strings.Contains(display, "--More--") && strings.Contains(display, "NATT*#") {
			return
		}
		select {
		case <-ticker.C:
		case <-deadline:
			s.t.Fatalf("waiting for pager to close; screen:\n%s", display)
		}
	}
}

func (s *testSSHScreen) wait(t *testing.T) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- s.session.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("SSH session: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SSH session did not exit")
	}
}
