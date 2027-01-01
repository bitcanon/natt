package storage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
)

// MaxExportSize is the largest import file accepted.
const MaxExportSize = 8 * 1024 * 1024

func (f Flash) exportRoot(create bool) (*os.Root, error) {
	root, err := f.open(create)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, fmt.Errorf("open flash:export/: %w", os.ErrNotExist)
	}
	if create {
		if err := root.Mkdir("export", 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, errors.Join(fmt.Errorf("create flash:export/: %w", err), root.Close())
		}
	}
	info, err := root.Lstat("export")
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open flash:export/: %w", err), root.Close())
	}
	if !info.IsDir() {
		return nil, errors.Join(fmt.Errorf("flash:export/ is not a directory"), root.Close())
	}
	dir, openErr := root.OpenRoot("export")
	if err := errors.Join(openErr, root.Close()); err != nil {
		if dir != nil {
			err = errors.Join(err, dir.Close())
		}
		return nil, fmt.Errorf("open flash:export/: %w", err)
	}
	return dir, nil
}

// ExportExists reports whether a regular file exists in flash:export/.
func (f Flash) ExportExists(name string) (exists bool, resultErr error) {
	root, err := f.exportRoot(false)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	if _, err := flashFile(root, name); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, nil
}

// WriteExport saves an export file in flash:export/.
func (f Flash) WriteExport(name string, data []byte, overwrite bool) (resultErr error) {
	root, err := f.exportRoot(true)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	return writeFlash(root, name, bytes.NewReader(data), overwrite, true)
}

// ReadExport reads an export file from flash:export/.
func (f Flash) ReadExport(name string) (data []byte, resultErr error) {
	root, err := f.exportRoot(false)
	if err != nil {
		return nil, err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	file, err := openFlashFile(root, name)
	if err != nil {
		return nil, fmt.Errorf("read flash:export/%s: %w", name, err)
	}
	data, readErr := io.ReadAll(io.LimitReader(file, MaxExportSize+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, fmt.Errorf("read flash:export/%s: %w", name, err)
	}
	if len(data) > MaxExportSize {
		return nil, fmt.Errorf("flash:export/%s exceeds the size limit", name)
	}
	return data, nil
}
