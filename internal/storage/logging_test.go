package storage

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/bitcanon/natt/internal/model"
)

func TestLogBufferRetentionAndPersistence(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "flash")
	buffer := &LogBuffer{Flash: Flash{Directory: dir}}
	settings := model.Logging{Level: "informational", Size: 4096}
	for i := 0; i < 80; i++ {
		if err := buffer.Record(settings, 5, "NATT", "TEST", strings.Repeat("x", 80)); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(filepath.Join(dir, LogFlashName))
	if err != nil || info.Size() > 4096 || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("buffer size or permissions: %v, %v", info, err)
	}
	reopened := &LogBuffer{Flash: Flash{Directory: dir}}
	lines, err := reopened.Read()
	if err != nil || len(lines) == 0 || len(lines) >= 80 || !strings.Contains(lines[0], "%NATT-5-TEST:") {
		t.Fatalf("persistent bounded buffer: %d lines, %v", len(lines), err)
	}
	if err := reopened.Record(settings, 7, "NATT", "TEST", "filtered"); err != nil {
		t.Fatal(err)
	}
	settings.Disabled = true
	if err := reopened.Record(settings, 3, "NATT", "TEST", "disabled"); err != nil {
		t.Fatal(err)
	}
	after, err := reopened.Read()
	if err != nil || len(after) != len(lines) {
		t.Fatalf("filtered events changed buffer: %v", err)
	}
}

func TestLogBufferResizeAndConcurrency(t *testing.T) {
	buffer := &LogBuffer{Flash: Flash{Directory: filepath.Join(t.TempDir(), "flash")}}
	settings := model.Logging{Level: "debugging", Size: 8192}
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- buffer.Record(settings, 5, "NATT", "TEST", strings.Repeat("x", 150))
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := buffer.Resize(4096); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(buffer.Flash.Directory, LogFlashName))
	if err != nil || info.Size() > 4096 {
		t.Fatalf("resized buffer: %v, %v", info, err)
	}
	lines, err := buffer.Read()
	if err != nil || len(lines) == 0 || len(lines) >= 40 {
		t.Fatalf("resize did not retain complete recent entries: %d, %v", len(lines), err)
	}
}

func TestLogBufferRejectsSymlink(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "flash")
	flash := Flash{Directory: dir}
	if err := flash.Ensure(); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("unchanged\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, LogFlashName)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	buffer := &LogBuffer{Flash: flash}
	if err := buffer.Record(model.Logging{Level: "informational", Size: 4096}, 5, "NATT", "TEST", "event"); err == nil {
		t.Fatal("accepted symlink")
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "unchanged\n" {
		t.Fatalf("target changed: %q, %v", data, err)
	}
}
