package storage

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
)

// LoadStartup loads the startup configuration without modifying it.
func LoadStartup(path string) (model.Config, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return model.Default(), nil
	}
	if err != nil {
		return model.Config{}, fmt.Errorf("open startup-config %q: %w", path, err)
	}
	cfg, parseErr := interpreter.ParseConfig(file)
	closeErr := file.Close()
	if parseErr != nil || closeErr != nil {
		return model.Config{}, fmt.Errorf("read startup-config %q: %w", path, errors.Join(parseErr, closeErr))
	}
	return cfg, nil
}

// File stores the startup configuration at Path.
type File struct {
	Path string
}

// Load reads and validates the startup configuration.
func (f File) Load() (model.Config, error) {
	return LoadStartup(f.Path)
}

// Save validates and atomically replaces the startup configuration.
func (f File) Save(cfg model.Config) (result error) {
	text, err := formatConfig(cfg)
	if err != nil {
		return fmt.Errorf("validate startup-config: %w", err)
	}
	dir := filepath.Dir(f.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create configuration directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".startup-config-*")
	if err != nil {
		return fmt.Errorf("create temporary startup-config: %w", err)
	}
	defer func() {
		if err := os.Remove(file.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
			result = errors.Join(result, fmt.Errorf("remove temporary startup-config: %w", err))
		}
	}()
	if _, err := io.WriteString(file, text); err != nil {
		return errors.Join(fmt.Errorf("write startup-config: %w", err), file.Close())
	}
	if err := file.Sync(); err != nil {
		return errors.Join(fmt.Errorf("sync startup-config: %w", err), file.Close())
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close startup-config: %w", err)
	}
	if err := os.Rename(file.Name(), f.Path); err != nil {
		return fmt.Errorf("replace startup-config: %w", err)
	}
	return nil
}

func formatConfig(cfg model.Config) (string, error) {
	text := interpreter.Format(cfg)
	parsed, err := interpreter.ParseConfig(strings.NewReader(text))
	if err != nil {
		return "", err
	}
	cfg = cfg.Clone()
	cfg.Normalize()
	if !reflect.DeepEqual(cfg, parsed) {
		return "", fmt.Errorf("configuration does not round-trip")
	}
	return text, nil
}
