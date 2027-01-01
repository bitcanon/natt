package interpreter

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	"github.com/bitcanon/natt/internal/theme"
)

// StartupFlashName is the protected startup configuration in flash.
const StartupFlashName = "startup-config"

const usageDeleteFlash = "usage: delete flash:<name> | delete flash:themes/<name>.theme"

// FlashEntry describes a file or directory in flash.
type FlashEntry struct {
	Name     string
	Size     int64
	Modified time.Time
	IsDir    bool
}

// FlashStore provides access to confined configuration files.
type FlashStore interface {
	List() ([]FlashEntry, error)
	ListDirectory(string) ([]FlashEntry, error)
	ListThemes() ([]FlashEntry, error)
	LoadTheme(string) (map[string]string, error)
	ReadTheme(string) (string, error)
	SaveTheme(string, map[string]string) error
	ThemeExists(string) (bool, error)
	DeleteTheme(string) error
	Exists(string) (bool, error)
	Read(string) (string, error)
	Load(string) (model.Config, error)
	Save(string, model.Config, bool) error
	Copy(string, string, bool) error
	Delete(string) error
}

// FlashDirectory validates a virtual flash directory path.
func FlashDirectory(path string) (string, error) {
	if !strings.HasPrefix(strings.ToLower(path), "flash:") {
		return "", fmt.Errorf("expected a flash: directory")
	}
	name := path[len("flash:"):]
	if name == "" || name == "/" {
		return "", nil
	}
	name = strings.TrimSuffix(name, "/")
	parts := strings.Split(name, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\:") ||
			strings.IndexFunc(part, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
			return "", fmt.Errorf("invalid flash directory %q", path)
		}
	}
	return strings.Join(parts, "/"), nil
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
	flashCopyOverwrite
	flashDelete
	flashDeleteTheme
	flashEraseStartup
	flashRestore
	flashLoadRunning
)

// FlashConfirmation describes a pending destructive flash operation.
type FlashConfirmation struct {
	Prompt string
	action flashAction
	name   string
	source string
}

type configCopy struct {
	startup bool
	restore bool
	running bool
	name    string
	source  string
}

type startupResetter interface {
	Reset(string, *model.User) (model.Config, map[string]string, error)
}

func (s *Session) eraseStartup(args []string) (Result, error) {
	if s.runtime.OtherInteractive(s.id) {
		return Result{}, fmt.Errorf("write erase is unavailable while other sessions are active")
	}
	if _, ok := s.store.(startupResetter); !ok {
		return Result{}, fmt.Errorf("configuration reset is unavailable")
	}
	if len(args) > 1 {
		return Result{}, fmt.Errorf(usageWrite)
	}
	kind := ""
	if len(args) == 1 {
		var err error
		kind, err = resolve(args[0], []string{"example", "full"})
		if err != nil {
			return Result{}, err
		}
	}
	if s.principal != "" && kind != "" {
		return Result{}, fmt.Errorf("write erase %s is available only from the local console", kind)
	}
	prompt := "Reset running and startup configuration to clean defaults? [y/N] "
	if kind == "example" {
		prompt = "Replace running and startup configuration with the example? [y/N] "
	} else if kind == "full" {
		prompt = "Reset configuration and delete flash backups, themes, logs, examples, and the SSH host key? [y/N] "
	} else if s.principal != "" {
		prompt = "Reset configuration and retain only your administrator login? [y/N] "
	}
	warning := "!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!\n" +
		"!!! WARNING: ALL CURRENT CONFIGURATION WILL BE ERASED.   !!!\n" +
		"!!! Projects, tasks, users, and settings will be lost.   !!!\n" +
		"!!! This is permanent unless you have a backup.          !!!\n" +
		"!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!\n"
	if s.principal != "" {
		warning += "Only your username and login credentials will be retained.\n"
	} else if kind == "full" {
		warning += "FLASH BACKUPS WILL ALSO BE DELETED; USE AN EXTERNAL BACKUP.\n"
	}
	result := messageResult(warning, model.RoleMessageError)
	result.ConfirmFlash = &FlashConfirmation{
		Prompt: prompt, action: flashEraseStartup, name: kind,
	}
	return result, nil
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
		return configCopy{}, fmt.Errorf("usage: copy running-config startup-config|[flash:]<name> | copy flash:<name> startup-config|running-config|[flash:]<name>")
	}
	_, startupErr := resolve(args[1], []string{"startup-config"})
	startup := startupErr == nil
	if _, err := resolve(args[0], []string{"running-config"}); err == nil {
		if startup {
			return configCopy{startup: true}, nil
		}
		name, err := flashArgument(args[1], false)
		return configCopy{name: name}, err
	}
	if strings.HasPrefix(strings.ToLower(args[0]), "flash:") {
		if startup {
			name, err := flashArgument(args[0], true)
			return configCopy{restore: true, name: name}, err
		}
		source, err := flashReadArgument(args[0])
		if err != nil {
			return configCopy{}, err
		}
		if strings.EqualFold(args[1], "running-config") {
			return configCopy{running: true, name: source}, nil
		}
		name, err := flashArgument(args[1], false)
		if err != nil {
			return configCopy{}, err
		}
		if source == name {
			return configCopy{}, fmt.Errorf("source and destination are the same flash file")
		}
		return configCopy{source: source, name: name}, nil
	}
	return configCopy{}, fmt.Errorf("copy source must be running-config or a flash: file")
}

func (s *Session) writeMemory() (Result, error) {
	if s.store == nil {
		return Result{}, fmt.Errorf("startup-config storage is unavailable")
	}
	err := s.runtime.WithSaveLock(func() error {
		cfg := s.runtime.Running()
		if _, err := s.themePalette(cfg.Theme); err != nil {
			return err
		}
		cfg.Version = s.version
		cfg.NextTaskID = max(cfg.NextTaskID, s.runtime.Startup().NextTaskID)
		if err := s.store.Save(cfg); err != nil {
			return err
		}
		s.runtime.Saved(cfg)
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	if err := s.event("SAVE", "Running configuration saved"); err != nil {
		return Result{}, fmt.Errorf("configuration saved but logging failed: %w", err)
	}
	return messageResult("Configuration saved.\n", model.RoleMessageSuccess), nil
}

func (s *Session) saveFlash(name string, overwrite bool) (Result, error) {
	cfg := s.runtime.Running()
	if cfg.Version == "" {
		cfg.Version = s.version
	}
	if err := s.flash.Save(name, cfg, overwrite); err != nil {
		return Result{}, err
	}
	return messageResult(fmt.Sprintf("Configuration saved to flash:%s.\n", name), model.RoleMessageSuccess), nil
}

func (s *Session) copyFlashFile(source, name string, overwrite bool) (Result, error) {
	if err := s.flash.Copy(source, name, overwrite); err != nil {
		return Result{}, err
	}
	return messageResult(fmt.Sprintf("Copied flash:%s to flash:%s.\n", source, name), model.RoleMessageSuccess), nil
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
	if (copy.running || copy.restore) && s.runtime.OtherInteractive(s.id) {
		return Result{}, fmt.Errorf("configuration replacement is unavailable while other sessions are active")
	}
	if copy.running {
		cfg, err := s.flash.Load(copy.name)
		if err != nil {
			return Result{}, err
		}
		if _, err := s.themePalette(cfg.Theme); err != nil {
			return Result{}, err
		}
		return Result{ConfirmFlash: &FlashConfirmation{
			Prompt: fmt.Sprintf("Replace running-config with flash:%s? [y/N] ", copy.name),
			action: flashLoadRunning, name: copy.name,
		}}, nil
	}
	if copy.restore {
		if s.store == nil {
			return Result{}, fmt.Errorf("startup-config storage is unavailable")
		}
		cfg, err := s.flash.Load(copy.name)
		if err != nil {
			return Result{}, err
		}
		if _, err := s.themePalette(cfg.Theme); err != nil {
			return Result{}, err
		}
		return Result{ConfirmFlash: &FlashConfirmation{
			Prompt: fmt.Sprintf("Replace startup-config with flash:%s? [y/N] ", copy.name),
			action: flashRestore, name: copy.name,
		}}, nil
	}
	if copy.source != "" {
		exists, err := s.flash.Exists(copy.source)
		if err != nil {
			return Result{}, err
		}
		if !exists {
			return Result{}, fmt.Errorf("flash:%s not found", copy.source)
		}
	}
	exists, err := s.flash.Exists(copy.name)
	if err != nil {
		return Result{}, err
	}
	if exists {
		action := flashOverwrite
		if copy.source != "" {
			action = flashCopyOverwrite
		}
		return Result{ConfirmFlash: &FlashConfirmation{
			Prompt: fmt.Sprintf("Overwrite flash:%s? [y/N] ", copy.name),
			action: action, name: copy.name, source: copy.source,
		}}, nil
	}
	if copy.source != "" {
		return s.copyFlashFile(copy.source, copy.name, false)
	}
	return s.saveFlash(copy.name, false)
}

func (s *Session) dirFlash(args []string) (Result, error) {
	if len(args) != 1 {
		return Result{}, fmt.Errorf("usage: dir flash:[<directory>/]")
	}
	name, err := FlashDirectory(args[0])
	if err != nil {
		return Result{}, err
	}
	if s.flash == nil {
		return Result{}, fmt.Errorf("flash storage is unavailable")
	}
	var entries []FlashEntry
	directory := "flash:/"
	if name != "" {
		entries, err = s.flash.ListDirectory("flash:" + name)
		directory = "flash:" + name + "/"
	} else {
		entries, err = s.flash.List()
	}
	if err != nil {
		return Result{}, err
	}
	var out outputBuilder
	out.styled("Directory of "+directory, model.RoleFileListingTitle)
	out.WriteString("\n\n")
	var total int64
	for i, entry := range entries {
		size, name := strconv.FormatInt(entry.Size, 10), entry.Name
		if entry.IsDir {
			size, name = "<DIR>", name+"/"
		} else {
			total += entry.Size
		}
		if strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
			name = strconv.QuoteToGraphic(name)
		}
		sizeRole, nameRole := model.RoleFileSize, model.RoleFileName
		if entry.IsDir {
			sizeRole, nameRole = model.RoleDirectorySize, model.RoleDirectoryName
		}
		size = fmt.Sprintf("%10s", size)
		out.styled(fmt.Sprintf("%5d", i+1), model.RoleFileIndex)
		out.WriteByte(' ')
		out.styled(size, sizeRole)
		out.WriteString("  ")
		out.styled(entry.Modified.Format("Jan 02 2006"), model.RoleFileDate)
		out.WriteByte(' ')
		out.styled(entry.Modified.Format("15:04:05 -07:00"), model.RoleFileTime)
		out.WriteString("  ")
		out.styled(name, nameRole)
		out.WriteByte('\n')
	}
	if len(entries) > 0 {
		out.WriteByte('\n')
	}
	out.styled(strconv.FormatInt(total, 10), model.RoleFileTotalSize)
	out.WriteByte(' ')
	out.styled("bytes used by listed files", model.RoleFileTotalLabel)
	out.WriteByte('\n')
	result := out.result()
	result.PageOutput = true
	return result, nil
}

func (s *Session) moreFlash(args []string) (Result, error) {
	if len(args) != 1 {
		return Result{}, fmt.Errorf("usage: more flash:<name>")
	}
	if s.flash == nil {
		return Result{}, fmt.Errorf("flash storage is unavailable")
	}
	var content string
	var err error
	if strings.HasPrefix(strings.ToLower(args[0]), theme.Prefix) {
		content, err = s.flash.ReadTheme(args[0])
	} else {
		var name string
		name, err = flashReadArgument(args[0])
		if err == nil {
			content, err = s.flash.Read(name)
		}
	}
	if err != nil {
		return Result{}, err
	}
	result := configResult(content, nil)
	result.PageOutput = true
	return result, nil
}

func (s *Session) deleteFlash(args []string) (Result, error) {
	if len(args) != 1 {
		return Result{}, fmt.Errorf("%s", usageDeleteFlash)
	}
	if strings.HasPrefix(strings.ToLower(args[0]), theme.Prefix) {
		name, err := theme.Path(args[0])
		if err != nil {
			return Result{}, err
		}
		path := theme.Prefix + name
		if s.flash == nil {
			return Result{}, fmt.Errorf("flash storage is unavailable")
		}
		if err := s.checkThemeNotSelected(path); err != nil {
			return Result{}, err
		}
		exists, err := s.flash.ThemeExists(path)
		if err != nil {
			return Result{}, err
		}
		if !exists {
			return Result{}, fmt.Errorf("%s not found", path)
		}
		return Result{ConfirmFlash: &FlashConfirmation{
			Prompt: fmt.Sprintf("Delete %s? [y/N] ", path), action: flashDeleteTheme, name: path,
		}}, nil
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

func (s *Session) checkThemeNotSelected(path string) error {
	for _, current := range []struct {
		name string
		cfg  model.Config
	}{
		{"running-config", s.runtime.Running()},
		{"startup-config", s.runtime.Startup()},
	} {
		if strings.EqualFold(current.cfg.Theme, path) {
			return fmt.Errorf("%s is selected in %s; select another theme or use no theme", path, current.name)
		}
		for _, user := range current.cfg.Users {
			if strings.EqualFold(user.Theme, path) {
				return fmt.Errorf("%s is selected by user %q in %s; clear or change their theme", path, user.Name, current.name)
			}
		}
	}
	return nil
}

// ConfirmFlash executes a confirmed flash operation.
func (s *Session) ConfirmFlash(confirmation *FlashConfirmation) (result Result, resultErr error) {
	defer s.runtime.LockCommands()()
	before := s.runtime.Running()
	skipChanges := false
	defer func() {
		if resultErr == nil && !skipChanges {
			resultErr = s.changed(before, "")
		}
	}()
	if s.readOnly() || s.mode != execMode {
		return Result{}, fmt.Errorf("permission denied")
	}
	if s.flash == nil || confirmation == nil {
		return Result{}, fmt.Errorf("flash confirmation is unavailable")
	}
	if (confirmation.action == flashLoadRunning || confirmation.action == flashRestore) && s.runtime.OtherInteractive(s.id) {
		return Result{}, fmt.Errorf("configuration replacement is unavailable while other sessions are active")
	}
	switch confirmation.action {
	case flashEraseStartup:
		if s.principal != "" && confirmation.name != "" {
			return Result{}, fmt.Errorf("write erase %s is available only from the local console", confirmation.name)
		}
		if s.runtime.OtherInteractive(s.id) {
			return Result{}, fmt.Errorf("write erase is unavailable while other sessions are active")
		}
		store, ok := s.store.(startupResetter)
		if !ok {
			return Result{}, fmt.Errorf("configuration reset is unavailable")
		}
		var keep *model.User
		if s.principal != "" {
			if s.authorize != nil && !s.authorize() {
				return Result{}, fmt.Errorf("SSH credentials are no longer valid")
			}
			user := auth.FindUser(before, s.principal)
			if user == nil || user.Privilege != model.PrivilegeAdmin || user.PasswordHash == "" && len(user.SSHKeys) == 0 {
				return Result{}, fmt.Errorf("administrator login credentials are unavailable")
			}
			keep = &model.User{Name: user.Name, Privilege: user.Privilege, PasswordHash: user.PasswordHash, SSHKeys: append([]string(nil), user.SSHKeys...)}
		}
		if err := s.runtime.WithSaveLock(func() error {
			cfg, palette, err := store.Reset(confirmation.name, keep)
			if err != nil {
				return err
			}
			s.runtime.Reload(cfg, palette)
			return nil
		}); err != nil {
			return Result{}, err
		}
		skipChanges = true
		if err := s.runtime.ResizeLog(s.runtime.Running().Logging.Size); err != nil {
			return Result{}, fmt.Errorf("configuration reset but resizing the log failed: %w", err)
		}
		if err := s.event("ERASE", "Configuration reset"); err != nil {
			return Result{}, fmt.Errorf("configuration reset but logging failed: %w", err)
		}
		if keep != nil {
			return messageResult("Configuration reset. Your administrator login was retained.\n", model.RoleMessageSuccess), nil
		}
		return messageResult("Configuration reset. Change and save the initial admin password before starting SSH.\n", model.RoleMessageSuccess), nil
	case flashOverwrite:
		return s.saveFlash(confirmation.name, true)
	case flashCopyOverwrite:
		return s.copyFlashFile(confirmation.source, confirmation.name, true)
	case flashLoadRunning:
		cfg, err := s.flash.Load(confirmation.name)
		if err != nil {
			return Result{}, err
		}
		palette, err := s.themePalette(cfg.Theme)
		if err != nil {
			return Result{}, err
		}
		s.runtime.ReplaceRunning(cfg, palette)
		return messageResult("Running configuration replaced. Use write memory to save it.\n", model.RoleMessageSuccess), nil
	case flashDelete:
		if err := s.flash.Delete(confirmation.name); err != nil {
			return Result{}, err
		}
		return messageResult(fmt.Sprintf("Deleted flash:%s.\n", confirmation.name), model.RoleMessageSuccess), nil
	case flashDeleteTheme:
		if err := s.checkThemeNotSelected(confirmation.name); err != nil {
			return Result{}, err
		}
		if err := s.flash.DeleteTheme(confirmation.name); err != nil {
			return Result{}, err
		}
		return messageResult(fmt.Sprintf("Deleted %s.\n", confirmation.name), model.RoleMessageSuccess), nil
	case flashRestore:
		if s.store == nil {
			return Result{}, fmt.Errorf("startup-config storage is unavailable")
		}
		cfg, err := s.flash.Load(confirmation.name)
		if err != nil {
			return Result{}, err
		}
		if _, err := s.themePalette(cfg.Theme); err != nil {
			return Result{}, err
		}
		err = s.runtime.WithSaveLock(func() error {
			cfg.NextTaskID = max(cfg.NextTaskID, s.runtime.Startup().NextTaskID)
			if err := s.store.Save(cfg); err != nil {
				return err
			}
			s.runtime.SetStartup(cfg)
			return nil
		})
		if err != nil {
			return Result{}, err
		}
		if err := s.event("RESTORE", fmt.Sprintf("Startup configuration restored from flash:%s", confirmation.name)); err != nil {
			return Result{}, fmt.Errorf("startup configuration restored but logging failed: %w", err)
		}
		return messageResult("Startup configuration restored. Use reload to apply it.\n", model.RoleMessageSuccess), nil
	default:
		return Result{}, fmt.Errorf("invalid flash confirmation")
	}
}
