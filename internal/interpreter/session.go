package interpreter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	"github.com/bitcanon/natt/internal/notify"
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
	aclMode
	notifyMode
	smtpMode
	mindMode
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
	id             uint64
	runtime        *nruntime.Runtime
	mode           mode
	name           string
	taskID         int
	version        string
	build          string
	started        time.Time
	principal      string
	localUser      string
	sessionLabel   string
	authorize      func() bool
	chatInbox      <-chan nruntime.ChatMessage
	chatRecipient  string
	userTheme      string
	userPalette    map[string]string
	store          Store
	flash          FlashStore
	loading        bool
	server         func() ServerStatus
	presentProject string
	presentTask    int
	preview        bool
	manualSave     bool
	notifySender   notify.Sender
	mind           MindStore
	pending        *pendingInput
}

var nextSessionID atomic.Uint64

// New creates a command session.
func New(r *nruntime.Runtime, version string) *Session {
	return &Session{id: nextSessionID.Add(1), runtime: r, version: version, started: time.Now(), notifySender: notify.SMTPSender{}}
}

// SetBuildNumber supplies the build identifier displayed by show version.
func (s *Session) SetBuildNumber(build string) { s.build = build }

// SetStore supplies startup-config persistence for this session.
func (s *Session) SetStore(store Store) { s.store = store }

// SetManualSave disables automatic persistence of user changes in this session.
func (s *Session) SetManualSave() { s.manualSave = true }

// SetFlashStore supplies virtual flash storage for configuration backups.
func (s *Session) SetFlashStore(flash FlashStore) { s.flash = flash }

// StartInteractive reserves a slot for an interactive shell.
func (s *Session) StartInteractive() error {
	return s.StartInteractiveAuthorized(nil)
}

// StartInteractiveAuthorized validates admission while holding the command lock.
func (s *Session) StartInteractiveAuthorized(authorize func() bool) error {
	defer s.runtime.LockCommands()()
	if authorize != nil && !authorize() {
		return fmt.Errorf("SSH credentials are no longer valid")
	}
	name := s.actor()
	if s.principal == "" && s.localUser != "" {
		name = s.localUser
	}
	inbox, err := s.runtime.RegisterInteractive(s.id, nruntime.ResourceVisitor{Name: name, Label: s.sessionLabel})
	if err != nil {
		return err
	}
	s.chatInbox = inbox
	s.authorize = authorize
	return nil
}

// ChatMessages returns incoming messages for the interactive session.
func (s *Session) ChatMessages() <-chan nruntime.ChatMessage { return s.chatInbox }

// AbortInteractive releases a slot that did not become an active shell.
func (s *Session) AbortInteractive() {
	defer s.runtime.LockCommands()()
	s.runtime.UnregisterSession(s.id)
}

// Close releases the session's resources and clears shared color previews.
func (s *Session) Close() {
	defer s.runtime.LockCommands()()
	s.runtime.UnregisterSession(s.id)
	s.runtime.ClearColorOverrides("")
}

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

// SetLocalUser supplies the local account name for display without changing authorization.
func (s *Session) SetLocalUser(name string) { s.localUser = name }

// SetSessionLabel identifies this session to other resource visitors.
func (s *Session) SetSessionLabel(label string) { s.sessionLabel = label }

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
	if s.pending != nil {
		var out outputBuilder
		out.styled(strings.TrimRight(s.pending.prompt, " "), model.RoleNotesPrompt)
		out.WriteString(s.pending.prompt[len(strings.TrimRight(s.pending.prompt, " ")):])
		return out.String(), out.spans
	}
	label := ""
	suffix := ""
	suffixRole := model.RolePromptSubmode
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
		suffixRole = model.RolePromptProjectName
	case userMode:
		label, suffix, hasSuffix = "config", "user", true
	case aclMode:
		label, suffix, hasSuffix = "config", "acl", true
	case notifyMode:
		label, suffix, hasSuffix = "config", "notify", true
	case smtpMode:
		label, suffix, hasSuffix = "config", "notify-smtp", true
	case mindMode:
		label = "mind"
	}
	if s.InChat() {
		label, suffix, hasSuffix = "chat", s.chatRecipient, true
		suffixRole = model.RolePromptChatRecipient
	}
	dirty := ""
	if s.runtime.Dirty() {
		dirty = "*"
	}
	var out outputBuilder
	out.styled(s.runtime.Running().Hostname, model.RolePromptHostname)
	if label != "" {
		out.styled("(", model.RolePromptParentheses)
		out.styled(label, model.RolePromptMode)
		if hasSuffix {
			out.styled("-", model.RolePromptSeparator)
			out.styled(suffix, suffixRole)
		}
		if s.mode == workTaskMode && !s.InChat() {
			out.styled("-", model.RolePromptSeparator)
			out.styled("task", model.RolePromptTaskLabel)
			out.styled("-", model.RolePromptSeparator)
			out.styled(fmt.Sprint(s.taskID), model.RolePromptTaskID)
		}
		out.styled(")", model.RolePromptParentheses)
	}
	out.styled(dirty, model.RolePromptUnsaved)
	out.styled("#", model.RolePromptSymbol)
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
	// Data is the structured form of Output for machine-readable callers.
	Data             any
	testNotification *testNotificationRequest
}

// Execute parses and executes one command.
func (s *Session) Execute(line string) (Result, error) {
	result, err := s.execute(line)
	if err != nil || result.testNotification == nil || s.preview {
		return result, err
	}
	request := result.testNotification
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := notify.SendTest(ctx, s.notifySender, request.config, os.Getenv("NATT_SMTP_PASSWORD"), request.user, time.Now()); err != nil {
		return Result{}, err
	}
	result = messageResult(fmt.Sprintf("Test notification sent to %s.\n", request.user.Name), model.RoleMessageSuccess)
	_, filter, err := splitPipe(line)
	if err != nil {
		return Result{}, err
	}
	if filter != nil {
		result = filter.apply(result)
	}
	return result, nil
}

func (s *Session) execute(line string) (result Result, resultErr error) {
	defer s.runtime.LockCommands()()
	before := s.runtime.Running()
	skipChanges := false
	previousMode := s.mode
	defer func() {
		if resultErr == nil && !s.loading && !s.preview {
			notice := s.syncResources(previousMode)
			for _, span := range notice.spans {
				result.Spans = append(result.Spans, OutputSpan{Start: len(result.Output) + span.Start, End: len(result.Output) + span.End, Role: span.Role})
			}
			result.Output += notice.String()
		}
		if resultErr == nil && !s.loading && !skipChanges {
			resultErr = s.changed(before, line)
		}
		s.logDenied(resultErr)
	}()
	if s.principal != "" && auth.FindUser(s.runtime.Running(), s.principal) == nil {
		return Result{}, fmt.Errorf("authenticated user is no longer available")
	}
	if s.pending != nil && !s.loading {
		return s.pending.handle(line)
	}
	if s.InChat() {
		return s.chatLine(line)
	}
	if text, ok := s.rawMindCapture(line); ok {
		return s.capture(text)
	}
	line, filter, err := splitPipe(line)
	if err != nil {
		return Result{}, err
	}
	if filter != nil {
		defer func() {
			if resultErr == nil {
				if result.ConfirmFlash != nil && result.ConfirmFlash.action == flashEraseStartup {
					return
				}
				result = filter.apply(result)
				result.Data = nil
			}
		}()
	}
	words, err := tokenize(line)
	if err != nil {
		return Result{}, err
	}
	if len(words) == 0 {
		return Result{}, nil
	}
	if s.mode == aclMode && isNumber(words[0]) {
		if !s.loading {
			return aclPermitGrammar.execute(s, words)
		}
		return Result{}, s.configureACL(words)
	}
	words[0], err = resolve(words[0], s.keywords())
	if err != nil {
		return Result{}, err
	}
	if grammar := s.interactiveGrammar(words[0]); grammar != nil && grammar.execute != nil {
		return grammar.execute(s, words)
	}
	switch words[0] {
	case "notify":
		if s.mode == execMode {
			return s.testNotification(words[1:])
		}
		return Result{}, s.configure(words)
	case "mind":
		return s.enterMind(words[1:])
	case "dump", "inbox":
		if s.mode == mindMode {
			return s.mindCommand(words[0], words)
		}
	case "process":
		if s.mode == mindMode {
			return s.process(words[1:])
		}
	case "today", "focus", "next", "defer", "done":
		if s.mode == mindMode {
			return s.mindDaily(words[0], words[1:])
		}
	case "checkin":
		if s.mode == mindMode {
			return s.checkin(words[1:])
		}
	case "recovery":
		if s.mode == mindMode {
			return s.recoveryCommand(words[1:])
		}
	case "worries":
		if s.mode == mindMode {
			return s.worriesCommand(words[1:])
		}
	case "chat":
		return s.chat(words[1:], chatQuotedRecipient(line))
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
	case "export":
		return s.exportTasks(words[1:])
	case "import":
		return s.importTasks(words[1:])
	case "dir":
		return s.dirFlash(words[1:])
	case "more":
		return s.moreFlash(words[1:])
	case "delete":
		return s.deleteFlash(words[1:])
	case "show":
		var result Result
		switch s.mode {
		case projectMode, tagMode, userMode, aclMode, taskMode, workTaskMode:
			if len(words) != 1 {
				return Result{}, fmt.Errorf("usage: show")
			}
			switch s.mode {
			case projectMode:
				result, err = s.showCurrentProject()
			case tagMode:
				result, err = s.showCurrentTag()
			case userMode:
				result, err = s.showRunningSection(s.visible(s.runtime.Running()), []string{"user", s.name})
			case aclMode:
				result, err = s.showCurrentAccessList()
			default:
				result, err = s.show([]string{"task", fmt.Sprint(s.taskID)})
			}
		case workProjectMode:
			if len(words) == 1 {
				result, err = s.showCurrentProject()
			} else {
				result, err = s.showWorkProject(words[1:])
			}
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
		case configMode, workProjectMode, mindMode:
			s.mode = execMode
		case workTaskMode:
			s.mode = workProjectMode
		case smtpMode:
			s.mode = notifyMode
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
		kind, err := resolve(words[1], []string{"memory", "erase", "theme"})
		if err != nil {
			return Result{}, err
		}
		if kind == "theme" {
			return s.writeTheme(words[2:])
		}
		if kind == "erase" {
			return s.eraseStartup(words[2:])
		}
		if len(words) != 2 {
			return Result{}, fmt.Errorf(usageWrite)
		}
		return s.writeMemory()
	case "reload":
		if len(words) != 1 {
			return Result{}, fmt.Errorf(usageReload)
		}
		if s.runtime.OtherInteractive(s.id) {
			return Result{}, fmt.Errorf("reload is unavailable while other sessions are active")
		}
		if s.runtime.Dirty() {
			return Result{ConfirmReload: true}, nil
		}
		skipChanges = true
		return s.confirmReload()
	case "task":
		if s.mode == configMode || s.mode == workProjectMode {
			return s.taskCommand(words[1:])
		}
	case "no":
		if s.mode == configMode && len(words) >= 2 {
			kind, err := resolve(words[1], []string{"project", "tag", "task", "user", "access-list", "logging", "ssh", "notify", "theme", "infobar", "color"})
			if err != nil {
				return Result{}, err
			}
			if kind == "infobar" {
				return Result{}, s.configureInfobarDue(words[2:], s.principal, false)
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
			if kind == "ssh" {
				if len(words) != 3 {
					return Result{}, fmt.Errorf("usage: no ssh max-sessions")
				}
				if _, err := resolve(words[2], []string{"max-sessions"}); err != nil {
					return Result{}, err
				}
				return Result{}, s.runtime.Update(func(c *model.Config) error { c.SSHMaxSessions = model.DefaultSSHMaxSessions; return nil })
			}
			if kind == "notify" {
				return Result{}, s.removeNotify(words[2:])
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
	case "ssh":
		if len(words) != 3 {
			return Result{}, fmt.Errorf("usage: ssh max-sessions <1-64>")
		}
		if _, err := resolve(words[1], []string{"max-sessions"}); err != nil {
			return Result{}, err
		}
		limit, err := strconv.Atoi(words[2])
		if err != nil || limit < 1 || limit > model.MaxSSHMaxSessions {
			return Result{}, fmt.Errorf("SSH max-sessions must be between 1 and %d", model.MaxSSHMaxSessions)
		}
		return Result{}, s.runtime.Update(func(c *model.Config) error { c.SSHMaxSessions = limit; return nil })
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
			if err := s.requireTaskEdit(s.taskID); err != nil {
				return Result{}, err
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
	defer s.runtime.LockCommands()()
	return s.confirmReload()
}

func (s *Session) confirmReload() (Result, error) {
	if s.readOnly() {
		return Result{}, fmt.Errorf("permission denied")
	}
	if s.store == nil {
		return Result{}, fmt.Errorf("startup-config storage is unavailable")
	}
	if s.runtime.OtherInteractive(s.id) {
		return Result{}, fmt.Errorf("reload is unavailable while other sessions are active")
	}
	err := s.runtime.WithSaveLock(func() error {
		cfg, err := s.store.Load()
		if err != nil {
			return err
		}
		palette, err := s.themePalette(cfg.Theme)
		if err != nil {
			return err
		}
		s.runtime.Reload(cfg, palette)
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	if err := s.runtime.ResizeLog(s.runtime.Running().Logging.Size); err != nil {
		return Result{}, fmt.Errorf("configuration reloaded but resizing the log failed: %w", err)
	}
	if err := s.event("RELOAD", "Startup configuration reloaded"); err != nil {
		return Result{}, fmt.Errorf("configuration reloaded but logging failed: %w", err)
	}
	return messageResult("Configuration reloaded.\n", model.RoleMessageSuccess), nil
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
	commands := s.availableCommands()
	words := make([]string, 0, len(commands))
	for _, command := range commands {
		words = append(words, command.name)
	}
	return words
}

// logDenied records permission failures without altering the command result.
func (s *Session) logDenied(err error) {
	if errors.Is(err, errPermission) && !s.loading {
		_ = s.event("DENIED", err.Error())
	}
}
