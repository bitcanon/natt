package storage

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

const LogFlashName = "logging"

// LogBuffer stores complete log lines in a bounded flash file.
type LogBuffer struct {
	Flash Flash
	// Syslog, when set, also receives each recorded event as a line prefixed
	// with a syslog priority (<PRI>), which journald and rsyslog understand.
	Syslog io.Writer
	mu     sync.Mutex
}

func (b *LogBuffer) read() (lines []string, resultErr error) {
	root, err := b.Flash.open(true)
	if err != nil {
		return nil, err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	_, err = root.Lstat(LogFlashName)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("stat log buffer: %w", err)
	}
	file, err := openFlashFile(root, LogFlashName)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, model.MaxLogSize+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, fmt.Errorf("read log buffer: %w", err)
	}
	if len(data) > model.MaxLogSize || len(data) > 0 && data[len(data)-1] != '\n' {
		return nil, fmt.Errorf("invalid log buffer")
	}
	if len(data) == 0 {
		return nil, nil
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"), nil
}

func (b *LogBuffer) Read() ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.read()
}

func (b *LogBuffer) Record(settings model.Logging, severity int, facility, event, message string) (resultErr error) {
	if settings.Disabled {
		return nil
	}
	threshold, ok := model.LoggingSeverity(settings.Level)
	if !ok || settings.Size < model.MinLogSize || settings.Size > model.MaxLogSize {
		return fmt.Errorf("invalid logging configuration")
	}
	if severity > threshold {
		return nil
	}
	line := fmt.Sprintf("*%s: %%%s-%d-%s: %s\n", time.Now().Format("Jan 02 2006 15:04:05.000 -07:00"), facility, severity, event, message)
	if strings.ContainsAny(message, "\r\n") || len(line) > settings.Size {
		return fmt.Errorf("invalid or oversized log entry")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.Syslog != nil {
		// Facility user (1) << 3 plus severity.
		if _, err := fmt.Fprintf(b.Syslog, "<%d>natt: %%%s-%d-%s: %s\n", 8+severity, facility, severity, event, message); err != nil {
			return fmt.Errorf("write syslog event: %w", err)
		}
	}
	lines, err := b.read()
	if err != nil {
		return err
	}
	lines = append(lines, strings.TrimSuffix(line, "\n"))
	return b.write(lines, settings.Size)
}

func (b *LogBuffer) Resize(size int) error {
	if size < model.MinLogSize || size > model.MaxLogSize {
		return fmt.Errorf("invalid log buffer size")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	lines, err := b.read()
	if err != nil {
		return err
	}
	total := 0
	for _, line := range lines {
		total += len(line) + 1
	}
	if total <= size {
		return nil
	}
	return b.write(lines, size)
}

func (b *LogBuffer) write(lines []string, limit int) (resultErr error) {
	size := 0
	start := len(lines)
	for start > 0 && size+len(lines[start-1])+1 <= limit {
		start--
		size += len(lines[start]) + 1
	}
	content := ""
	if start < len(lines) {
		content = strings.Join(lines[start:], "\n") + "\n"
	}
	root, err := b.Flash.open(true)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return fmt.Errorf("generate temporary log filename: %w", err)
	}
	name := fmt.Sprintf(".natt-log-%x.tmp", random)
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create temporary log: %w", err)
	}
	defer func() {
		if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			resultErr = errors.Join(resultErr, fmt.Errorf("remove temporary log: %w", err))
		}
	}()
	if _, err := io.WriteString(file, content); err != nil {
		return errors.Join(fmt.Errorf("write log: %w", err), file.Close())
	}
	if err := file.Sync(); err != nil {
		return errors.Join(fmt.Errorf("sync log: %w", err), file.Close())
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close log: %w", err)
	}
	if err := root.Rename(name, LogFlashName); err != nil {
		return fmt.Errorf("replace log: %w", err)
	}
	return nil
}
