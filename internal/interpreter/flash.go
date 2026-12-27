package interpreter

import (
	"fmt"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

// StartupFlashName is the protected startup configuration in flash.
const StartupFlashName = "startup-config"

// FlashEntry describes a file in flash.
type FlashEntry struct {
	Name     string
	Size     int64
	Modified time.Time
}

// FlashStore provides access to confined configuration files.
type FlashStore interface {
	List() ([]FlashEntry, error)
	Exists(string) (bool, error)
	Read(string) (string, error)
	Load(string) (model.Config, error)
	Save(string, model.Config, bool) error
	Delete(string) error
}

// FlashReadName validates a readable flash filename, including startup-config.
func FlashReadName(name string) (string, error) {
	if strings.EqualFold(name, StartupFlashName) {
		return StartupFlashName, nil
	}
	return FlashName(name)
}

// FlashName validates and normalizes a backup name.
func FlashName(name string) (string, error) {
	if strings.EqualFold(name, StartupFlashName) {
		return "", fmt.Errorf("flash:%s is reserved for startup-config", StartupFlashName)
	}
	if name == "" || len(name) > 200 || name[0] == '.' || name[0] == '-' {
		return "", fmt.Errorf("invalid flash filename %q", name)
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return "", fmt.Errorf("invalid flash filename %q", name)
		}
	}
	if !strings.HasSuffix(name, ".config") {
		if strings.Contains(name, ".") {
			return "", fmt.Errorf("flash filenames must use the .config extension")
		}
		name += ".config"
	}
	return name, nil
}

type flashAction uint8

const (
	flashOverwrite flashAction = iota + 1
	flashDelete
	flashRestore
)

// FlashConfirmation describes a pending destructive flash operation.
type FlashConfirmation struct {
	Prompt string
	action flashAction
	name   string
}

type configCopy struct {
	startup bool
	restore bool
	name    string
}

func flashArgument(value string, requirePrefix bool) (string, error) {
	if strings.HasPrefix(strings.ToLower(value), "flash:") {
		value = value[len("flash:"):]
	} else if requirePrefix {
		return "", fmt.Errorf("expected a flash: filename")
	}
	return FlashName(value)
}

func flashReadArgument(value string) (string, error) {
	if !strings.HasPrefix(strings.ToLower(value), "flash:") {
		return "", fmt.Errorf("expected a flash: filename")
	}
	return FlashReadName(value[len("flash:"):])
}

func parseConfigCopy(args []string) (configCopy, error) {
	if len(args) != 2 {
		return configCopy{}, fmt.Errorf("usage: copy running-config startup-config|flash:<name> | copy flash:<name> startup-config")
	}
	startup := strings.EqualFold(args[1], "start") || strings.EqualFold(args[1], "startup-config")
	if _, err := resolve(args[0], []string{"running-config"}); err == nil {
		if startup {
			return configCopy{startup: true}, nil
		}
		name, err := flashArgument(args[1], false)
		return configCopy{name: name}, err
	}
	if strings.HasPrefix(strings.ToLower(args[0]), "flash:") && startup {
		name, err := flashArgument(args[0], true)
		return configCopy{restore: true, name: name}, err
	}
	return configCopy{}, fmt.Errorf("copy source must be running-config or a flash: backup")
}

func (s *Session) writeMemory() (Result, error) {
	if s.store == nil {
		return Result{}, fmt.Errorf("startup-config storage is unavailable")
	}
	cfg := s.runtime.Running()
	cfg.Version = s.version
	cfg.NextTaskID = max(cfg.NextTaskID, s.runtime.Startup().NextTaskID)
	if err := s.store.Save(cfg); err != nil {
		return Result{}, err
	}
	s.runtime.Saved(cfg)
	return Result{Output: "Configuration saved.\n"}, nil
}

func (s *Session) saveFlash(name string, overwrite bool) (Result, error) {
	cfg := s.runtime.Running()
	if cfg.Version == "" {
		cfg.Version = s.version
	}
	if err := s.flash.Save(name, cfg, overwrite); err != nil {
		return Result{}, err
	}
	return Result{Output: fmt.Sprintf("Configuration saved to flash:%s.\n", name)}, nil
}

func (s *Session) copyConfig(args []string) (Result, error) {
	copy, err := parseConfigCopy(args)
	if err != nil {
		return Result{}, err
	}
	if copy.startup {
		return s.writeMemory()
	}
	if s.flash == nil {
		return Result{}, fmt.Errorf("flash storage is unavailable")
	}
	if copy.restore {
		if s.store == nil {
			return Result{}, fmt.Errorf("startup-config storage is unavailable")
		}
		if _, err := s.flash.Load(copy.name); err != nil {
			return Result{}, err
		}
		return Result{ConfirmFlash: &FlashConfirmation{
			Prompt: fmt.Sprintf("Replace startup-config with flash:%s? [y/N] ", copy.name),
			action: flashRestore, name: copy.name,
		}}, nil
	}
	exists, err := s.flash.Exists(copy.name)
	if err != nil {
		return Result{}, err
	}
	if exists {
		return Result{ConfirmFlash: &FlashConfirmation{
			Prompt: fmt.Sprintf("Overwrite flash:%s? [y/N] ", copy.name),
			action: flashOverwrite, name: copy.name,
		}}, nil
	}
	return s.saveFlash(copy.name, false)
}

func (s *Session) dirFlash(args []string) (Result, error) {
	if len(args) != 1 || !strings.EqualFold(args[0], "flash:") {
		return Result{}, fmt.Errorf("usage: dir flash:")
	}
	if s.flash == nil {
		return Result{}, fmt.Errorf("flash storage is unavailable")
	}
	entries, err := s.flash.List()
	if err != nil {
		return Result{}, err
	}
	var out strings.Builder
	out.WriteString("Directory of flash:\n\n")
	for _, entry := range entries {
		fmt.Fprintf(&out, "%10d  %s  %s\n", entry.Size, entry.Modified.Format(time.RFC3339), entry.Name)
	}
	fmt.Fprintf(&out, "\n%d file(s)\n", len(entries))
	return Result{Output: out.String(), PageOutput: true}, nil
}

func (s *Session) moreFlash(args []string) (Result, error) {
	if len(args) != 1 {
		return Result{}, fmt.Errorf("usage: more flash:<name>")
	}
	name, err := flashReadArgument(args[0])
	if err != nil {
		return Result{}, err
	}
	if s.flash == nil {
		return Result{}, fmt.Errorf("flash storage is unavailable")
	}
	content, err := s.flash.Read(name)
	if err != nil {
		return Result{}, err
	}
	return Result{Output: content, PageOutput: true}, nil
}

func (s *Session) deleteFlash(args []string) (Result, error) {
	if len(args) != 1 {
		return Result{}, fmt.Errorf("usage: delete flash:<name>")
	}
	name, err := flashArgument(args[0], true)
	if err != nil {
		return Result{}, err
	}
	if s.flash == nil {
		return Result{}, fmt.Errorf("flash storage is unavailable")
	}
	exists, err := s.flash.Exists(name)
	if err != nil {
		return Result{}, err
	}
	if !exists {
		return Result{}, fmt.Errorf("flash:%s not found", name)
	}
	return Result{ConfirmFlash: &FlashConfirmation{
		Prompt: fmt.Sprintf("Delete flash:%s? [y/N] ", name), action: flashDelete, name: name,
	}}, nil
}

// ConfirmFlash executes a confirmed flash operation.
func (s *Session) ConfirmFlash(confirmation *FlashConfirmation) (Result, error) {
	if s.readOnly() || s.mode != execMode {
		return Result{}, fmt.Errorf("permission denied")
	}
	if s.flash == nil || confirmation == nil {
		return Result{}, fmt.Errorf("flash confirmation is unavailable")
	}
	switch confirmation.action {
	case flashOverwrite:
		return s.saveFlash(confirmation.name, true)
	case flashDelete:
		if err := s.flash.Delete(confirmation.name); err != nil {
			return Result{}, err
		}
		return Result{Output: fmt.Sprintf("Deleted flash:%s.\n", confirmation.name)}, nil
	case flashRestore:
		if s.store == nil {
			return Result{}, fmt.Errorf("startup-config storage is unavailable")
		}
		cfg, err := s.flash.Load(confirmation.name)
		if err != nil {
			return Result{}, err
		}
		cfg.NextTaskID = max(cfg.NextTaskID, s.runtime.Startup().NextTaskID)
		if err := s.store.Save(cfg); err != nil {
			return Result{}, err
		}
		s.runtime.SetStartup(cfg)
		return Result{Output: "Startup configuration restored. Use reload to apply it.\n"}, nil
	default:
		return Result{}, fmt.Errorf("invalid flash confirmation")
	}
}
