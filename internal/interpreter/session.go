package interpreter

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

type mode int

const (
	execMode mode = iota
	configMode
	projectMode
	tagMode
	taskMode
	workProjectMode
	workTaskMode
	userMode
)

// Store provides startup-config persistence.
type Store interface {
	Load() (model.Config, error)
	Save(model.Config) error
}

// ServerClient describes an authenticated SSH connection.
type ServerClient struct {
	User    string
	Address string
	Current bool
}

// ServerStatus describes the SSH server hosting a session.
type ServerStatus struct {
	Started        time.Time
	ListenAddress  string
	LocalAddress   string
	Clients        []ServerClient
	ActiveSessions int
	SessionLimit   int
}

// Session executes commands against an in-memory runtime.
type Session struct {
	runtime     *nruntime.Runtime
	mode        mode
	name        string
	taskID      int
	version     string
	build       string
	started     time.Time
	principal   string
	userTheme   string
	userPalette map[string]string
	store       Store
	flash       FlashStore
	loading     bool
	server      func() ServerStatus
}

// New creates a command session.
func New(r *nruntime.Runtime, version string) *Session {
	return &Session{runtime: r, version: version, started: time.Now()}
}

// SetBuildNumber supplies the build identifier displayed by show version.
func (s *Session) SetBuildNumber(build string) { s.build = build }

// SetStore supplies startup-config persistence for this session.
func (s *Session) SetStore(store Store) { s.store = store }

// SetFlashStore supplies virtual flash storage for configuration backups.
func (s *Session) SetFlashStore(flash FlashStore) { s.flash = flash }

// Close clears shared temporary color previews when an interactive session ends.
func (s *Session) Close() { s.runtime.ClearColorOverrides("") }

// SetServerStatus supplies live SSH server information for show version.
func (s *Session) SetServerStatus(status func() ServerStatus) { s.server = status }

// SetRemoteUser enables authorization for an authenticated remote user.
func (s *Session) SetRemoteUser(name string) error {
	if name == "" || auth.FindUser(s.runtime.Running(), name) == nil {
		return fmt.Errorf("authenticated user is unavailable")
	}
	s.principal = name
	return nil
}

var errPermission = errors.New("permission denied")

// role returns the session's privilege. The local console is an administrator.
func (s *Session) role() model.Privilege {
	if s.principal == "" {
		return model.PrivilegeAdmin
	}
	user := auth.FindUser(s.runtime.Running(), s.principal)
	if user == nil {
		return model.PrivilegeReadOnly
	}
	return user.Privilege
}

// readOnly reports that the session lacks administrator rights. Users with
// the user privilege are also restricted here but may still edit tasks.
func (s *Session) readOnly() bool {
	return s.role() != model.PrivilegeAdmin
}

// canWorkOnTasks reports whether the session may create and edit tasks.
func (s *Session) canWorkOnTasks() bool {
	return s.role() != model.PrivilegeReadOnly
}

// authorizeTask checks task access inside a runtime update. Unowned tasks
// are open to every user; owned tasks can be edited by their owner and
// assignee, and deleted only by their owner. Administrators can do both.
func (s *Session) authorizeTask(cfg *model.Config, task *model.Task, deleting bool) error {
	if s.principal == "" {
		return nil
	}
	user := auth.FindUser(*cfg, s.principal)
	if user == nil {
		return fmt.Errorf("%w: authenticated user is unavailable", errPermission)
	}
	switch user.Privilege {
	case model.PrivilegeAdmin:
		return nil
	case model.PrivilegeUser:
		if task.Owner == "" || strings.EqualFold(task.Owner, user.Name) ||
			!deleting && strings.EqualFold(task.Assignee, user.Name) {
			return nil
		}
		return fmt.Errorf("%w: task %d is owned by %s", errPermission, task.ID, task.Owner)
	}
	return errPermission
}

// Prompt returns the current mode and unsaved-state indicator.
func (s *Session) Prompt() string {
	prompt, _ := s.PromptWithSpans()
	return prompt
}

// PromptWithSpans returns the plain prompt and its semantic color spans.
func (s *Session) PromptWithSpans() (string, []OutputSpan) {
	label := ""
	suffix := ""
	suffixRole := "prompt-context"
	hasSuffix := false
	switch s.mode {
	case configMode:
		label = "config"
	case projectMode:
		label, suffix, hasSuffix = "config", "project", true
	case tagMode:
		label, suffix, hasSuffix = "config", "tag", true
	case taskMode:
		label, suffix, hasSuffix = "config", "task", true
	case workProjectMode, workTaskMode:
		label, suffix, hasSuffix = "project", s.name, true
		suffixRole = "prompt-project-name"
	case userMode:
		label, suffix, hasSuffix = "config", "user", true
	}
	dirty := ""
	if s.runtime.Dirty() {
		dirty = "*"
	}
	var out outputBuilder
	out.styled(s.runtime.Running().Hostname, "prompt")
	if label != "" {
		out.styled("(", "prompt-parentheses")
		out.styled(label, "prompt-context")
		if hasSuffix {
			out.styled("-", "prompt-separator")
			out.styled(suffix, suffixRole)
		}
		if s.mode == workTaskMode {
			out.styled("-", "prompt-separator")
			out.styled("task", "prompt-context")
			out.styled("-", "prompt-separator")
			out.styled(fmt.Sprint(s.taskID), "prompt-context")
		}
		out.styled(")", "prompt-parentheses")
	}
	out.styled(dirty, "prompt-dirty")
	out.styled("#", "prompt-symbol")
	out.WriteByte(' ')
	return out.String(), out.spans
}

// Result contains a command's output and any interaction request.
type Result struct {
	Output               string
	Spans                []OutputSpan
	PageOutput           bool
	Exit                 bool
	ConfirmReload        bool
	ConfirmDeleteTask    int
	ConfirmDeleteProject *ProjectDeleteConfirmation
	ConfirmFlash         *FlashConfirmation
	RequestPassword      bool
	RequestNotes         bool
}

// Execute parses and executes one command.
func (s *Session) Execute(line string) (result Result, resultErr error) {
	before := s.runtime.Running()
	skipChanges := false
	defer func() {
		if resultErr == nil && !s.loading && !skipChanges {
			resultErr = s.changed(before, line)
		}
		s.logDenied(resultErr)
	}()
	if s.principal != "" && auth.FindUser(s.runtime.Running(), s.principal) == nil {
		return Result{}, fmt.Errorf("authenticated user is no longer available")
	}
	words, err := tokenize(line)
	if err != nil {
		return Result{}, err
	}
	if len(words) == 0 {
		return Result{}, nil
	}
	words[0], err = resolve(words[0], s.keywords())
	if err != nil {
		return Result{}, err
	}
	switch words[0] {
	case "do":
		if len(words) < 2 {
			return Result{}, fmt.Errorf("usage: do show [<arguments>]")
		}
		if _, err := resolve(words[1], []string{"show"}); err != nil {
			return Result{}, fmt.Errorf("usage: do show [<arguments>]")
		}
		privileged := *s
		privileged.mode = execMode
		result, err := privileged.show(words[2:])
		result.PageOutput = err == nil && result.Output != ""
		return result, err
	case "copy":
		return s.copyConfig(words[1:])
	case "dir":
		return s.dirFlash(words[1:])
	case "more":
		return s.moreFlash(words[1:])
	case "delete":
		return s.deleteFlash(words[1:])
	case "show":
		var result Result
		switch s.mode {
		case projectMode, taskMode, workTaskMode:
			if len(words) != 1 {
				return Result{}, fmt.Errorf("usage: show")
			}
			if s.mode == projectMode {
				result, err = s.show([]string{"project", s.name})
			} else {
				result, err = s.show([]string{"task", fmt.Sprint(s.taskID)})
			}
		case workProjectMode:
			result, err = s.showWorkProject(words[1:])
		default:
			result, err = s.show(words[1:])
		}
		result.PageOutput = err == nil && result.Output != ""
		return result, err
	case "use":
		return Result{}, s.useProject(words[1:])
	case "configure":
		if len(words) != 2 {
			return Result{}, fmt.Errorf(usageConfigure)
		}
		if _, err := resolve(words[1], []string{"terminal"}); err != nil {
			return Result{}, err
		}
		s.mode = configMode
		return Result{}, nil
	case "exit", "quit":
		if len(words) != 1 {
			return Result{}, fmt.Errorf(usageExit)
		}
		switch s.mode {
		case execMode:
			return Result{Exit: true}, nil
		case configMode, workProjectMode:
			s.mode = execMode
		case workTaskMode:
			s.mode = workProjectMode
		default:
			s.mode = configMode
		}
		return Result{}, nil
	case "end":
		if len(words) != 1 {
			return Result{}, fmt.Errorf(usageEnd)
		}
		s.mode = execMode
		return Result{}, nil
	case "write":
		if len(words) < 2 {
			return Result{}, fmt.Errorf(usageWrite)
		}
		kind, err := resolve(words[1], []string{"memory", "theme"})
		if err != nil {
			return Result{}, err
		}
		if kind == "theme" {
			return s.writeTheme(words[2:])
		}
		if len(words) != 2 {
			return Result{}, fmt.Errorf(usageWrite)
		}
		return s.writeMemory()
	case "reload":
		if len(words) != 1 {
			return Result{}, fmt.Errorf(usageReload)
		}
		if s.runtime.Dirty() {
			return Result{ConfirmReload: true}, nil
		}
		skipChanges = true
		return s.ConfirmReload()
	case "task":
		if s.mode == configMode || s.mode == workProjectMode {
			return s.taskCommand(words[1:])
		}
	case "no":
		if s.mode == configMode && len(words) >= 2 {
			kind, err := resolve(words[1], []string{"project", "tag", "task", "user", "logging", "theme", "color"})
			if err != nil {
				return Result{}, err
			}
			if kind != "task" && s.readOnly() {
				return Result{}, fmt.Errorf("%w: administrator privilege required", errPermission)
			}
			if kind == "task" {
				return s.requestDeleteTask(words[2:])
			}
			if kind == "project" {
				return s.requestDeleteProject(words[2:])
			}
			if kind == "logging" {
				if len(words) != 3 {
					return Result{}, fmt.Errorf("usage: no logging on")
				}
				if _, err := resolve(words[2], []string{"on"}); err != nil {
					return Result{}, err
				}
				return Result{}, s.runtime.Update(func(c *model.Config) error { c.Logging.Disabled = true; return nil })
			}
			if kind == "theme" {
				if len(words) != 2 {
					return Result{}, fmt.Errorf("usage: no theme")
				}
				s.runtime.SetTheme("", nil)
				return Result{}, nil
			}
			if kind == "color" && !s.loading {
				return Result{}, s.clearPreviewColor(words[2:])
			}
		}
	case "logging":
		return Result{}, s.configureLogging(words[1:])
	case "theme":
		if s.mode == configMode {
			return Result{}, s.configureTheme(words[1:])
		}
	case "color":
		if s.mode == configMode && !s.loading {
			return Result{}, s.previewColor(words[1:])
		}
	case "password":
		if s.mode == userMode && len(words) == 1 && !s.loading {
			return Result{RequestPassword: true}, nil
		}
	case "notes":
		if !s.loading && (s.mode == taskMode || s.mode == workTaskMode) && len(words) >= 2 && strings.EqualFold(words[1], "edit") {
			if len(words) != 2 {
				return Result{}, fmt.Errorf("usage: notes edit")
			}
			cfg := s.runtime.Running()
			if findTask(&cfg, s.taskID) == nil {
				return Result{}, fmt.Errorf("task %d not found", s.taskID)
			}
			return Result{RequestNotes: true}, nil
		}
	case "rename":
		return Result{}, s.renameProject(words[1:])
	}
	return Result{}, s.configure(words)
}

// ConfirmReload reloads startup-config after the caller has confirmed.
func (s *Session) ConfirmReload() (Result, error) {
	if s.readOnly() {
		return Result{}, fmt.Errorf("permission denied")
	}
	if s.store == nil {
		return Result{}, fmt.Errorf("startup-config storage is unavailable")
	}
	cfg, err := s.store.Load()
	if err != nil {
		return Result{}, err
	}
	palette, err := s.themePalette(cfg.Theme)
	if err != nil {
		return Result{}, err
	}
	s.runtime.Reload(cfg, palette)
	if err := s.runtime.ResizeLog(s.runtime.Running().Logging.Size); err != nil {
		return Result{}, fmt.Errorf("configuration reloaded but resizing the log failed: %w", err)
	}
	if err := s.event("RELOAD", "Startup configuration reloaded"); err != nil {
		return Result{}, fmt.Errorf("configuration reloaded but logging failed: %w", err)
	}
	return Result{Output: "Configuration reloaded.\n"}, nil
}

func resolve(word string, choices []string) (string, error) {
	match := ""
	word = strings.ToLower(word)
	for _, choice := range choices {
		if choice == word {
			return choice, nil
		}
		if word != "" && strings.HasPrefix(choice, word) {
			if match != "" {
				return "", fmt.Errorf("ambiguous command %q", word)
			}
			match = choice
		}
	}
	if match == "" {
		return "", fmt.Errorf("unknown command %q", word)
	}
	return match, nil
}

func (s *Session) keywords() []string {
	if s.readOnly() {
		if s.canWorkOnTasks() {
			return s.userKeywords()
		}
		return []string{"show", "exit", "quit"}
	}
	common := []string{"exit", "end"}
	if s.mode != execMode && !s.loading {
		common = append(common, "do")
	}
	switch s.mode {
	case execMode:
		return append(common, "show", "configure", "use", "write", "reload", "quit", "copy", "dir", "delete", "more")
	case configMode:
		if !s.loading {
			common = append(common, "color")
		}
		return append(common, "project", "tag", "task", "user", "rename", "hostname", "logging", "theme", "no")
	case projectMode:
		if !s.loading {
			common = append(common, "show")
		}
		return append(common, "description", "status", "color", "no")
	case tagMode:
		return append(common, "description", "no")
	case userMode:
		return append(common, "privilege", "password", "ssh-key", "theme", "no")
	case taskMode, workTaskMode:
		if !s.loading {
			common = append(common, "show")
		}
		return append(common, "title", "project", "tag", "status", "priority", "due", "completed-date", "url", "ticket-id", "notes", "assign", "owner", "no")
	case workProjectMode:
		if strings.EqualFold(s.name, "default") {
			return append(common, "show", "task")
		}
		return append(common, "show", "task", "description", "status", "color", "no")
	}
	return common
}

// userKeywords returns the commands for users who may only work on tasks.
func (s *Session) userKeywords() []string {
	common := []string{"exit", "end"}
	if s.mode != execMode {
		common = append(common, "do")
	}
	switch s.mode {
	case execMode:
		return append(common, "show", "configure", "use", "quit")
	case configMode:
		return append(common, "task", "user", "no")
	case userMode:
		return append(common, "theme", "no")
	case taskMode, workTaskMode:
		return append(common, "show", "title", "project", "tag", "status", "priority", "due", "completed-date", "url", "ticket-id", "notes", "assign", "no")
	case workProjectMode:
		return append(common, "show", "task")
	}
	return common
}

// logDenied records permission failures without altering the command result.
func (s *Session) logDenied(err error) {
	if errors.Is(err, errPermission) && !s.loading {
		_ = s.event("DENIED", err.Error())
	}
}
