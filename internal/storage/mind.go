package storage

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/bitcanon/natt/internal/mind"
	"github.com/bitcanon/natt/internal/model"
)

const maxMindFileSize = 16 << 20

// MindStore keeps each user's Mind Management data in a private file inside
// Directory. It is separate from the startup-config and flash storage, and is
// readable only by the account that runs NATT (directory 0700, files 0600).
// One MindStore must be shared by all sessions so updates are serialised.
type MindStore struct {
	Directory string
	mu        sync.Mutex
}

// mindFileName maps a user to a file name. The console (empty user) has its own
// file. Names are lowercased, because users are matched case-insensitively,
// and anything outside [a-z0-9-] is hex-escaped so the mapping is injective
// and cannot traverse directories.
func mindFileName(user string) string {
	if user == "" {
		return "local.conf"
	}
	var b strings.Builder
	b.WriteString("user-")
	for _, c := range []byte(strings.ToLower(user)) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "_%02x", c)
		}
	}
	b.WriteString(".conf")
	return b.String()
}

func (s *MindStore) path(user string) string {
	return filepath.Join(s.Directory, mindFileName(user))
}

// ReadMind returns the user's data, or an empty data set if none was saved.
func (s *MindStore) ReadMind(user string) (model.MindData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load(user)
}

// UpdateMind applies change to the user's data and saves the result. Nothing
// is written if change fails.
func (s *MindStore) UpdateMind(user string, change func(*model.MindData) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.load(user)
	if err != nil {
		return err
	}
	if err := change(&data); err != nil {
		return err
	}
	return s.save(user, data)
}

func (s *MindStore) load(user string) (model.MindData, error) {
	path := s.path(user)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return model.MindData{NextID: 1}, nil
	}
	if err != nil {
		return model.MindData{}, fmt.Errorf("stat mind data: %w", err)
	}
	if !info.Mode().IsRegular() {
		return model.MindData{}, fmt.Errorf("mind data %q is not a regular file", path)
	}
	if info.Size() > maxMindFileSize {
		return model.MindData{}, fmt.Errorf("mind data %q is too large", path)
	}
	if info.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(path, 0o600); err != nil {
			return model.MindData{}, fmt.Errorf("restrict mind data permissions: %w", err)
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return model.MindData{}, fmt.Errorf("open mind data: %w", err)
	}
	data, parseErr := mind.Parse(io.LimitReader(file, maxMindFileSize))
	closeErr := file.Close()
	if parseErr != nil {
		return model.MindData{}, fmt.Errorf("read mind data %q: %w", path, parseErr)
	}
	if closeErr != nil {
		return model.MindData{}, fmt.Errorf("close mind data: %w", closeErr)
	}
	return data, nil
}

// save atomically replaces the file. The previous version is kept as .bak so a
// bad write can be recovered by hand.
func (s *MindStore) save(user string, data model.MindData) (resultErr error) {
	if err := os.MkdirAll(s.Directory, 0o700); err != nil {
		return fmt.Errorf("create mind directory: %w", err)
	}
	if err := os.Chmod(s.Directory, 0o700); err != nil {
		return fmt.Errorf("restrict mind directory permissions: %w", err)
	}
	text := mind.Format(data)
	if len(text) > maxMindFileSize {
		return errors.New("mind data is too large to save")
	}
	path := s.path(user)
	file, err := os.CreateTemp(s.Directory, ".mind-*")
	if err != nil {
		return fmt.Errorf("create temporary mind data: %w", err)
	}
	defer func() {
		if err := os.Remove(file.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
			resultErr = errors.Join(resultErr, fmt.Errorf("remove temporary mind data: %w", err))
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return fmt.Errorf("restrict mind data permissions: %w", err)
	}
	if _, err := file.WriteString(text); err != nil {
		_ = file.Close()
		return fmt.Errorf("write mind data: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync mind data: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close mind data: %w", err)
	}
	if _, err := os.Lstat(path); err == nil {
		backup := path + ".bak"
		if err := os.Remove(backup); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove old mind backup: %w", err)
		}
		// The backup is best effort: some file systems have no hard links.
		_ = os.Link(path, backup)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("replace mind data: %w", err)
	}
	if dir, err := os.Open(s.Directory); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}
