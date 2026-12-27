package auth

import (
	"bytes"
	"crypto/rsa"
	"fmt"
	"strings"

	"github.com/alexedwards/argon2id"
	"github.com/bitcanon/natt/internal/model"
	"golang.org/x/crypto/ssh"
)

var passwordParams = &argon2id.Params{
	Memory: 19 * 1024, Iterations: 2, Parallelism: 1, SaltLength: 16, KeyLength: 32,
}

func HashPassword(password string) (string, error) {
	if len(password) == 0 || len(password) > 1024 {
		return "", fmt.Errorf("password must be between 1 and 1024 bytes")
	}
	hash, err := argon2id.CreateHash(password, passwordParams)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return hash, nil
}

func ValidateHash(hash string) error {
	if len(hash) > 512 {
		return fmt.Errorf("invalid password hash")
	}
	params, _, _, err := argon2id.DecodeHash(hash)
	if err != nil || params.Memory < 19*1024 || params.Memory > 64*1024 ||
		params.Iterations < 2 || params.Iterations > 4 || params.Parallelism < 1 ||
		params.Parallelism > 4 || params.SaltLength < 16 || params.SaltLength > 64 ||
		params.KeyLength < 32 || params.KeyLength > 64 {
		return fmt.Errorf("invalid or unsupported Argon2id password hash")
	}
	return nil
}

func VerifyPassword(hash, password string) (bool, error) {
	if err := ValidateHash(hash); err != nil {
		return false, err
	}
	if len(password) == 0 || len(password) > 1024 {
		return false, nil
	}
	match, err := argon2id.ComparePasswordAndHash(password, hash)
	if err != nil {
		return false, fmt.Errorf("verify password: %w", err)
	}
	return match, nil
}

func NormalizeKey(value string) (string, error) {
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(value))
	if err != nil || len(options) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return "", fmt.Errorf("invalid SSH public key")
	}
	if _, ok := key.(*ssh.Certificate); ok {
		return "", fmt.Errorf("SSH certificates are not supported")
	}
	if key.Type() == ssh.InsecureKeyAlgoDSA {
		return "", fmt.Errorf("DSA SSH keys are not supported")
	}
	if public, ok := key.(ssh.CryptoPublicKey); ok {
		if rsaKey, ok := public.CryptoPublicKey().(*rsa.PublicKey); ok && rsaKey.N.BitLen() < 2048 {
			return "", fmt.Errorf("RSA SSH keys must be at least 2048 bits")
		}
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), nil
}

func FindUser(cfg model.Config, name string) *model.User {
	for i := range cfg.Users {
		if strings.EqualFold(cfg.Users[i].Name, name) {
			return &cfg.Users[i]
		}
	}
	return nil
}

func HasAdmin(cfg model.Config) bool {
	for _, user := range cfg.Users {
		if user.Privilege == model.PrivilegeAdmin && (user.PasswordHash != "" || len(user.SSHKeys) > 0) {
			return true
		}
	}
	return false
}
