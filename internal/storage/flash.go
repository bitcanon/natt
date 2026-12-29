package storage

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
)

// Flash stores configuration backups under a confined directory.
type Flash struct {
	Directory string
}

// Ensure creates the flash directory if needed and checks its permissions.
func (f Flash) Ensure() error {
	root, err := f.open(true)
	if err != nil {
		return err
	}
	return root.Close()
}

func (f Flash) open(create bool) (*os.Root, error) {
	if !filepath.IsAbs(f.Directory) {
		return nil, fmt.Errorf("flash directory must be an absolute path")
	}
	if create {
		if err := os.MkdirAll(f.Directory, 0o700); err != nil {
			return nil, fmt.Errorf("create flash directory: %w", err)
		}
	}
	root, err := os.OpenRoot(f.Directory)
	if errors.Is(err, os.ErrNotExist) && !create {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open flash directory: %w", err)
	}
	info, err := root.Stat(".")
	if err != nil {
		return nil, errors.Join(fmt.Errorf("stat flash directory: %w", err), root.Close())
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, errors.Join(fmt.Errorf("flash directory %q must not be accessible to group or others", f.Directory), root.Close())
	}
	return root, nil
}

func flashFile(root *os.Root, name string) (os.FileInfo, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("flash:%s is not a regular file", name)
	}
	return info, nil
}

func openFlashFile(root *os.Root, name string) (*os.File, error) {
	if _, err := flashFile(root, name); err != nil {
		return nil, fmt.Errorf("open flash:%s: %w", name, err)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open flash:%s: %w", name, err)
	}
	info, err := file.Stat()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("stat flash:%s: %w", name, err), file.Close())
	}
	if !info.Mode().IsRegular() {
		return nil, errors.Join(fmt.Errorf("flash:%s is not a regular file", name), file.Close())
	}
	return file, nil
}

// List returns flash directories and regular configuration files.
func (f Flash) List() (entries []interpreter.FlashEntry, resultErr error) {
	root, err := f.open(false)
	if err != nil || root == nil {
		return nil, err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	dir, err := root.Open(".")
	if err != nil {
		return nil, fmt.Errorf("open flash listing: %w", err)
	}
	files, readErr := dir.ReadDir(-1)
	if err := errors.Join(readErr, dir.Close()); err != nil {
		return nil, fmt.Errorf("read flash listing: %w", err)
	}
	for _, file := range files {
		name := file.Name()
		if file.IsDir() {
			info, err := file.Info()
			if err != nil {
				return nil, fmt.Errorf("stat flash:%s: %w", name, err)
			}
			if info.IsDir() {
				entries = append(entries, interpreter.FlashEntry{Name: name, Modified: info.ModTime(), IsDir: true})
			}
			continue
		}
		if name != interpreter.StartupFlashName && name != LogFlashName {
			validated, err := interpreter.FlashName(name)
			if err != nil || validated != name || !strings.HasSuffix(name, ".config") {
				continue
			}
		}
		if !file.Type().IsRegular() {
			continue
		}
		info, err := file.Info()
		if err != nil {
			return nil, fmt.Errorf("stat flash:%s: %w", name, err)
		}
		if info.Mode().IsRegular() {
			entries = append(entries, interpreter.FlashEntry{Name: name, Size: info.Size(), Modified: info.ModTime()})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries, nil
}

// ListDirectory returns regular files and directories below flash, without following symlinks.
func (f Flash) ListDirectory(path string) (entries []interpreter.FlashEntry, resultErr error) {
	name, err := interpreter.FlashDirectory(path)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return f.List()
	}
	root, err := f.open(false)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, fmt.Errorf("open flash:%s/: %w", name, os.ErrNotExist)
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	parts := strings.Split(name, "/")
	if parts[0] != "themes" && strings.EqualFold(parts[0], "themes") {
		if _, err := root.Lstat(parts[0]); errors.Is(err, os.ErrNotExist) {
			parts[0] = "themes"
			name = strings.Join(parts, "/")
		} else if err != nil {
			return nil, fmt.Errorf("open flash:%s/: %w", name, err)
		}
	}
	current := ""
	for _, part := range parts {
		if current != "" {
			current += "/"
		}
		current += part
		info, err := root.Lstat(current)
		if err != nil {
			return nil, fmt.Errorf("open flash:%s/: %w", name, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("flash:%s is not a directory", current)
		}
	}
	dir, err := root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open flash:%s/: %w", name, err)
	}
	files, readErr := dir.ReadDir(-1)
	if err := errors.Join(readErr, dir.Close()); err != nil {
		return nil, fmt.Errorf("read flash:%s/: %w", name, err)
	}
	for _, file := range files {
		if !file.IsDir() && !file.Type().IsRegular() {
			continue
		}
		info, err := file.Info()
		if err != nil {
			return nil, fmt.Errorf("stat flash:%s/%s: %w", name, file.Name(), err)
		}
		if info.IsDir() || info.Mode().IsRegular() {
			entry := interpreter.FlashEntry{Name: file.Name(), Modified: info.ModTime(), IsDir: info.IsDir()}
			if !entry.IsDir {
				entry.Size = info.Size()
			}
			entries = append(entries, entry)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries, nil
}

// Exists checks whether a regular flash configuration file exists.
func (f Flash) Exists(input string) (exists bool, resultErr error) {
	name, err := interpreter.FlashReadName(input)
	if err != nil {
		return false, err
	}
	root, err := f.open(false)
	if err != nil || root == nil {
		return false, err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	_, err = flashFile(root, name)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check flash:%s: %w", name, err)
	}
	return true, nil
}

// Load parses a flash configuration without following links outside flash.
func (f Flash) Load(input string) (cfg model.Config, resultErr error) {
	name, err := interpreter.FlashReadName(input)
	if err != nil {
		return model.Config{}, err
	}
	return f.load(name)
}

func (f Flash) load(name string) (cfg model.Config, resultErr error) {
	root, err := f.open(false)
	if err != nil {
		return model.Config{}, err
	}
	if root == nil {
		return model.Config{}, fmt.Errorf("open flash:%s: %w", name, os.ErrNotExist)
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	file, err := openFlashFile(root, name)
	if err != nil {
		return model.Config{}, err
	}
	cfg, parseErr := interpreter.ParseConfig(file)
	if err := errors.Join(parseErr, file.Close()); err != nil {
		return model.Config{}, fmt.Errorf("read flash:%s: %w", name, err)
	}
	return cfg, nil
}

// Read returns the contents of a regular configuration file in flash.
func (f Flash) Read(input string) (content string, resultErr error) {
	name, err := interpreter.FlashReadName(input)
	if err != nil {
		return "", err
	}
	root, err := f.open(false)
	if err != nil {
		return "", err
	}
	if root == nil {
		return "", fmt.Errorf("open flash:%s: %w", name, os.ErrNotExist)
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	file, err := openFlashFile(root, name)
	if err != nil {
		return "", err
	}
	data, readErr := io.ReadAll(file)
	if err := errors.Join(readErr, file.Close()); err != nil {
		return "", fmt.Errorf("read flash:%s: %w", name, err)
	}
	return string(data), nil
}

// Save writes a validated backup; existing files require explicit overwrite.
func (f Flash) Save(input string, cfg model.Config, overwrite bool) (resultErr error) {
	name, err := interpreter.FlashName(input)
	if err != nil {
		return err
	}
	return f.save(name, cfg, overwrite, false)
}

func (f Flash) save(name string, cfg model.Config, overwrite, allowMissing bool) (resultErr error) {
	text, err := formatConfig(cfg)
	if err != nil {
		return fmt.Errorf("validate flash configuration: %w", err)
	}
	root, err := f.open(true)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	return writeFlash(root, name, strings.NewReader(text), overwrite, allowMissing)
}

// Copy copies a flash configuration file without changing its contents.
func (f Flash) Copy(source, destination string, overwrite bool) (resultErr error) {
	source, err := interpreter.FlashReadName(source)
	if err != nil {
		return err
	}
	destination, err = interpreter.FlashName(destination)
	if err != nil {
		return err
	}
	if source == destination {
		return fmt.Errorf("source and destination are the same flash file")
	}
	root, err := f.open(false)
	if err != nil {
		return err
	}
	if root == nil {
		return fmt.Errorf("open flash:%s: %w", source, os.ErrNotExist)
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	file, err := openFlashFile(root, source)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, file.Close()) }()
	sourceInfo, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat flash:%s: %w", source, err)
	}
	destinationInfo, err := flashFile(root, destination)
	if err == nil && os.SameFile(sourceInfo, destinationInfo) {
		return fmt.Errorf("source and destination are the same flash file")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check flash:%s: %w", destination, err)
	}
	return writeFlash(root, destination, file, overwrite, false)
}

func writeFlash(root *os.Root, name string, content io.Reader, overwrite, allowMissing bool) (resultErr error) {
	var err error
	var file *os.File
	var temporary string
	for range 10 {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return fmt.Errorf("generate temporary flash filename: %w", err)
		}
		temporary = fmt.Sprintf(".natt-%x.tmp", random)
		file, err = root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if !errors.Is(err, os.ErrExist) {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("create temporary flash file: %w", err)
	}
	defer func() {
		if err := root.Remove(temporary); err != nil && !errors.Is(err, os.ErrNotExist) {
			resultErr = errors.Join(resultErr, fmt.Errorf("remove temporary flash file: %w", err))
		}
	}()
	if _, err := io.Copy(file, content); err != nil {
		return errors.Join(fmt.Errorf("write flash:%s: %w", name, err), file.Close())
	}
	if err := file.Sync(); err != nil {
		return errors.Join(fmt.Errorf("sync flash:%s: %w", name, err), file.Close())
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close flash:%s: %w", name, err)
	}
	if overwrite {
		if _, err := flashFile(root, name); err != nil && !(allowMissing && errors.Is(err, os.ErrNotExist)) {
			return fmt.Errorf("check flash:%s: %w", name, err)
		}
		err = root.Rename(temporary, name)
	} else {
		err = root.Link(temporary, name)
	}
	if err != nil {
		return fmt.Errorf("save flash:%s: %w", name, err)
	}
	return nil
}

// FlashStartup stores the protected startup configuration in flash.
type FlashStartup struct {
	Flash Flash
}

// Load reads startup-config, returning the default configuration if absent.
func (s FlashStartup) Load() (model.Config, error) {
	cfg, err := s.Flash.load(interpreter.StartupFlashName)
	if errors.Is(err, os.ErrNotExist) {
		return model.Default(), nil
	}
	return cfg, err
}

// Save atomically replaces startup-config.
func (s FlashStartup) Save(cfg model.Config) error {
	return s.Flash.save(interpreter.StartupFlashName, cfg, true, true)
}

// Initialize creates startup-config without replacing an existing file.
func (s FlashStartup) Initialize(cfg model.Config) error {
	return s.Flash.save(interpreter.StartupFlashName, cfg, false, false)
}

// Delete removes a regular flash backup.
func (f Flash) Delete(input string) (resultErr error) {
	name, err := interpreter.FlashName(input)
	if err != nil {
		return err
	}
	root, err := f.open(false)
	if err != nil {
		return err
	}
	if root == nil {
		return fmt.Errorf("delete flash:%s: %w", name, os.ErrNotExist)
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	if _, err := flashFile(root, name); err != nil {
		return fmt.Errorf("delete flash:%s: %w", name, err)
	}
	if err := root.Remove(name); err != nil {
		return fmt.Errorf("delete flash:%s: %w", name, err)
	}
	return nil
}
