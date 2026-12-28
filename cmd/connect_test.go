package cmd

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func TestDefaultIdentityAuth(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "id_rsa")
	ctx := &ssh.ClientAuthContext{AllowedMethods: []string{"publickey", "password"}}
	missing := defaultIdentityAuth(nil, []string{path})
	if method, err := missing(ctx); err != nil || method != nil {
		t.Fatalf("missing default identity should allow password authentication: %v", err)
	}

	if err := os.WriteFile(path, []byte("invalid private key"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: key}); err != nil {
		t.Fatal(err)
	}
	callback := defaultIdentityAuth(keyring, []string{path})
	if method, err := callback(&ssh.ClientAuthContext{AllowedMethods: []string{"password"}}); err != nil || method != nil {
		t.Fatalf("key authentication was selected when not allowed: %v", err)
	}
	if method, err := callback(ctx); err != nil || method == nil {
		t.Fatalf("agent key should be tried before reading the default identity: %v", err)
	}
	if _, err := callback(ctx); err == nil {
		t.Fatal("invalid default identity was silently ignored")
	}
}
