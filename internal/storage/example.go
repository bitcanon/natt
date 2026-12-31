package storage

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
)

const exampleFile = "startup.config"

func (f Flash) exampleRoot(create bool) (*os.Root, error) {
	root, err := f.open(create)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, fmt.Errorf("open flash:example/: %w", os.ErrNotExist)
	}
	if create {
		if err := root.Mkdir("example", 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, errors.Join(fmt.Errorf("create flash:example/: %w", err), root.Close())
		}
	}
	info, err := root.Lstat("example")
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open flash:example/: %w", err), root.Close())
	}
	if !info.IsDir() {
		return nil, errors.Join(fmt.Errorf("flash:example/ is not a directory"), root.Close())
	}
	dir, openErr := root.OpenRoot("example")
	if err := errors.Join(openErr, root.Close()); err != nil {
		if dir != nil {
			err = errors.Join(err, dir.Close())
		}
		return nil, fmt.Errorf("open flash:example/: %w", err)
	}
	return dir, nil
}

// EnsureExample creates the editable example once without overwriting it.
func (f Flash) EnsureExample(cfg model.Config) (resultErr error) {
	root, err := f.exampleRoot(true)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	if _, err := flashFile(root, exampleFile); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check flash:example/%s: %w", exampleFile, err)
	}
	text, err := formatConfig(cfg)
	if err != nil {
		return fmt.Errorf("validate example configuration: %w", err)
	}
	return writeFlash(root, exampleFile, strings.NewReader(text), false, false)
}

// LoadExample reads the editable example configuration.
func (f Flash) LoadExample() (cfg model.Config, resultErr error) {
	root, err := f.exampleRoot(false)
	if err != nil {
		return model.Config{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	file, err := openFlashFile(root, exampleFile)
	if err != nil {
		return model.Config{}, err
	}
	cfg, parseErr := interpreter.ParseConfig(file)
	if err := errors.Join(parseErr, file.Close()); err != nil {
		return model.Config{}, fmt.Errorf("read flash:example/%s: %w", exampleFile, err)
	}
	return cfg, nil
}

// ClearManaged removes supported flash backups, themes, examples, and logs.
func (f Flash) ClearManaged() (resultErr error) {
	root, err := f.open(false)
	if err != nil || root == nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	dir, err := root.Open(".")
	if err != nil {
		return fmt.Errorf("open flash: %w", err)
	}
	entries, readErr := dir.ReadDir(-1)
	if err := errors.Join(readErr, dir.Close()); err != nil {
		return fmt.Errorf("list flash: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		switch name {
		case "themes":
			if err := root.RemoveAll("themes"); err != nil {
				return fmt.Errorf("remove flash:themes/: %w", err)
			}
			continue
		case "example":
			if err := root.RemoveAll("example"); err != nil {
				return fmt.Errorf("remove flash:example/: %w", err)
			}
			continue
		}
		if entry.IsDir() {
			continue
		}
		valid, validErr := interpreter.FlashName(name)
		isBackup := validErr == nil && valid == name && strings.HasSuffix(name, ".config")
		if name != LogFlashName && !isBackup {
			continue
		}
		if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove flash:%s: %w", name, err)
		}
	}
	return nil
}
