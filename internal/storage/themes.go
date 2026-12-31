package storage

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/theme"
	themefiles "github.com/bitcanon/natt/themes"
)

func (f Flash) themeRoot(create bool) (*os.Root, error) {
	root, err := f.open(create)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, fmt.Errorf("open flash:themes/: %w", os.ErrNotExist)
	}
	if create {
		if err := root.Mkdir("themes", 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, errors.Join(fmt.Errorf("create flash:themes/: %w", err), root.Close())
		}
	}
	info, err := root.Lstat("themes")
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open flash:themes/: %w", err), root.Close())
	}
	if !info.IsDir() {
		return nil, errors.Join(fmt.Errorf("flash:themes/ is not a directory"), root.Close())
	}
	dir, openErr := root.OpenRoot("themes")
	if err := errors.Join(openErr, root.Close()); err != nil {
		if dir != nil {
			err = errors.Join(err, dir.Close())
		}
		return nil, fmt.Errorf("open flash:themes/: %w", err)
	}
	return dir, nil
}

// EnsureThemes copies bundled themes to flash without replacing existing files.
func (f Flash) EnsureThemes() (resultErr error) {
	root, err := f.themeRoot(true)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	entries, err := themefiles.Files.ReadDir(".")
	if err != nil {
		return fmt.Errorf("read embedded themes: %w", err)
	}
	sources := make(map[string]string)
	for _, entry := range entries {
		source := entry.Name()
		if !strings.HasSuffix(source, ".txt") && !strings.HasSuffix(source, ".theme") {
			continue
		}
		base, txt := strings.CutSuffix(source, ".txt")
		if !txt {
			base, _ = strings.CutSuffix(source, ".theme")
		}
		name := base + ".theme"
		if _, exists := sources[name]; !exists || strings.HasSuffix(source, ".theme") {
			sources[name] = source
		}
	}
	names := make([]string, 0, len(sources))
	for name := range sources {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		source := sources[name]
		if _, err := theme.Path(theme.Prefix + name); err != nil {
			return fmt.Errorf("embedded theme: %w", err)
		}
		data, err := themefiles.Files.ReadFile(source)
		if err != nil {
			return fmt.Errorf("read embedded theme %s: %w", source, err)
		}
		if _, err := theme.Parse(strings.NewReader(string(data))); err != nil {
			return fmt.Errorf("invalid embedded theme %s: %w", source, err)
		}
		if _, err := flashFile(root, name); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("check flash:themes/%s: %w", name, err)
		}
		if err := writeFlash(root, name, strings.NewReader(string(data)), false, false); err != nil {
			if errors.Is(err, os.ErrExist) {
				if _, checkErr := flashFile(root, name); checkErr == nil {
					continue
				} else {
					return fmt.Errorf("check flash:themes/%s: %w", name, checkErr)
				}
			}
			return fmt.Errorf("seed flash:themes/%s: %w", name, err)
		}
	}
	return nil
}

// ReadTheme reads a regular theme file from flash.
func (f Flash) ReadTheme(path string) (content string, resultErr error) {
	name, err := theme.Path(path)
	if err != nil {
		return "", err
	}
	root, err := f.themeRoot(false)
	if err != nil {
		return "", err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	file, err := openFlashFile(root, name)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	data, readErr := io.ReadAll(io.LimitReader(file, 1024*1024+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > 1024*1024 {
		return "", fmt.Errorf("%s exceeds the theme size limit", path)
	}
	return string(data), nil
}

// LoadTheme reads and validates a regular theme file from flash.
func (f Flash) LoadTheme(path string) (map[string]string, error) {
	data, err := f.ReadTheme(path)
	if err != nil {
		return nil, err
	}
	palette, err := theme.Parse(strings.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("invalid theme %s: %w", path, err)
	}
	return palette, nil
}

// SaveTheme creates a theme without replacing an existing file.
func (f Flash) SaveTheme(path string, palette map[string]string) (resultErr error) {
	name, err := theme.Path(path)
	if err != nil {
		return err
	}
	content, err := theme.Format(palette)
	if err != nil {
		return err
	}
	root, err := f.themeRoot(false)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	if err := writeFlash(root, name, strings.NewReader(content), false, false); err != nil {
		return fmt.Errorf("save %s: %w", path, err)
	}
	return nil
}

// ThemeExists reports whether a regular theme file exists.
func (f Flash) ThemeExists(path string) (exists bool, resultErr error) {
	name, err := theme.Path(path)
	if err != nil {
		return false, err
	}
	root, err := f.themeRoot(false)
	if err != nil {
		return false, err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	if _, err := flashFile(root, name); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("check %s: %w", path, err)
	}
	return true, nil
}

// DeleteTheme removes a regular theme file without following symlinks.
func (f Flash) DeleteTheme(path string) (resultErr error) {
	name, err := theme.Path(path)
	if err != nil {
		return err
	}
	root, err := f.themeRoot(false)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	if _, err := flashFile(root, name); err != nil {
		return fmt.Errorf("delete %s: %w", path, err)
	}
	if err := root.Remove(name); err != nil {
		return fmt.Errorf("delete %s: %w", path, err)
	}
	return nil
}

// ListThemes lists valid regular theme filenames, including user-created files.
func (f Flash) ListThemes() (entries []interpreter.FlashEntry, resultErr error) {
	root, err := f.themeRoot(false)
	if err != nil {
		return nil, err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	dir, err := root.Open(".")
	if err != nil {
		return nil, fmt.Errorf("open flash:themes/: %w", err)
	}
	files, readErr := dir.ReadDir(-1)
	if err := errors.Join(readErr, dir.Close()); err != nil {
		return nil, fmt.Errorf("read flash:themes/: %w", err)
	}
	for _, file := range files {
		if _, err := theme.Path(theme.Prefix + file.Name()); err != nil || !file.Type().IsRegular() {
			continue
		}
		info, err := file.Info()
		if err != nil {
			return nil, fmt.Errorf("stat flash:themes/%s: %w", file.Name(), err)
		}
		if info.Mode().IsRegular() {
			entries = append(entries, interpreter.FlashEntry{Name: file.Name(), Size: info.Size(), Modified: info.ModTime()})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries, nil
}
