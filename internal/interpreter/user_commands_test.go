package interpreter

import (
	"crypto/ed25519"
	"crypto/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"golang.org/x/crypto/ssh"
)

func TestUsersRoundTripAndAuthorization(t *testing.T) {
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	keyText := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	r := nruntime.New(model.Default())
	s := New(r, "v1")
	execute(t, s, "configure terminal", "user admin", "privilege admin")
	if err := s.SetPassword("correct horse"); err != nil {
		t.Fatal(err)
	}
	execute(t, s, `ssh-key "`+keyText+`"`, "exit", "user operator", "privilege read-only")
	if err := s.SetPassword("observer password"); err != nil {
		t.Fatal(err)
	}
	execute(t, s, "end")
	cfg := r.Running()
	cfg.Version = "v1"
	body := Format(cfg)
	loaded, err := ParseConfig(strings.NewReader(body))
	if err != nil || !reflect.DeepEqual(cfg, loaded) {
		t.Fatalf("user configuration round trip failed: %v", err)
	}
	admin := auth.FindUser(loaded, "ADMIN")
	if admin == nil || admin.PasswordHash == "" || strings.Contains(body, "correct horse") {
		t.Fatal("administrator password was not safely stored")
	}
	if ok, err := auth.VerifyPassword(admin.PasswordHash, "correct horse"); err != nil || !ok {
		t.Fatalf("password verification failed: %v", err)
	}
	if ok, err := auth.VerifyPassword(admin.PasswordHash, "incorrect"); err != nil || ok {
		t.Fatalf("incorrect password accepted: %v", err)
	}

	readOnly := New(nruntime.New(loaded), "v1")
	if err := readOnly.SetRemoteUser("operator"); err != nil {
		t.Fatal(err)
	}
	result, err := readOnly.Execute("show running-config")
	if err != nil || strings.Contains(result.Output, admin.PasswordHash) || strings.Contains(result.Output, keyText) ||
		!strings.Contains(result.Output, "password encrypted <redacted>") {
		t.Fatalf("read-only configuration not redacted: %v\n%s", err, result.Output)
	}
	for _, command := range []string{"show run user", "show run user ADMIN"} {
		filtered, err := readOnly.Execute(command)
		if err != nil || strings.Contains(filtered.Output, admin.PasswordHash) || strings.Contains(filtered.Output, keyText) ||
			!strings.Contains(filtered.Output, "password encrypted <redacted>") || !strings.Contains(filtered.Output, `ssh-key "<redacted>"`) {
			t.Errorf("%s exposed credentials or lost redaction: %v\n%s", command, err, filtered.Output)
		}
	}
	if _, err := ParseConfig(strings.NewReader(result.Output)); err == nil {
		t.Fatal("redacted configuration must not be importable")
	}
	for _, line := range []string{"configure terminal", "write memory", "use project default", "reload", "version"} {
		if _, err := readOnly.Execute(line); err == nil {
			t.Errorf("read-only user could execute %q", line)
		}
	}
	if _, err := readOnly.ConfirmReload(); err == nil {
		t.Fatal("read-only user could confirm reload")
	}
	if _, err := readOnly.ConfirmDeleteTask(1); err == nil {
		t.Fatal("read-only user could confirm task deletion")
	}
	if _, err := readOnly.ConfirmDeleteProject(&ProjectDeleteConfirmation{}); err == nil {
		t.Fatal("read-only user could confirm project deletion")
	}

	remoteAdmin := New(nruntime.New(loaded), "v1")
	if err := remoteAdmin.SetRemoteUser("admin"); err != nil {
		t.Fatal(err)
	}
	execute(t, remoteAdmin, "configure terminal")
	if _, err := remoteAdmin.Execute("no user admin"); err == nil {
		t.Fatal("last administrator could be deleted")
	}
	execute(t, remoteAdmin, "user admin")
	if _, err := remoteAdmin.Execute("privilege read-only"); err == nil {
		t.Fatal("last administrator could be demoted")
	}
}

func TestUserConfigurationValidation(t *testing.T) {
	for _, text := range []string{
		"version v1\nuser bad/name\n!\nend\n",
		"version v1\nuser a\nprivilege admin\n!\nuser A\n!\nend\n",
		"version v1\nuser a\npassword encrypted invalid\n!\nend\n",
		"version v1\nuser a\nssh-key invalid\n!\nend\n",
	} {
		if _, err := ParseConfig(strings.NewReader(text)); err == nil {
			t.Errorf("invalid user configuration accepted: %q", text)
		}
	}
}
