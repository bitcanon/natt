package config

import (
	"fmt"
	"os"
	"path/filepath"
)

// Paths identifies NATT's user-specific configuration locations.
type Paths struct {
	Directory           string
	LegacyStartupConfig string
	Backups             string
	Saved               string
}

// UserPaths resolves the configuration paths without creating any files.
func UserPaths() (Paths, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return Paths{}, fmt.Errorf("find user configuration directory: %w", err)
	}
	if !filepath.IsAbs(base) {
		return Paths{}, fmt.Errorf("user configuration directory must be absolute: %q", base)
	}
	dir := filepath.Join(base, "natt")
	return Paths{
		Directory:           dir,
		LegacyStartupConfig: filepath.Join(dir, "startup.config"),
		Backups:             filepath.Join(dir, "backups"),
		Saved:               filepath.Join(dir, "saved"),
	}, nil
}
