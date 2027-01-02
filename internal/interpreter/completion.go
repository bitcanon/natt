package interpreter

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/theme"
)

// Completion is a command keyword or resource name and its contextual help.
type Completion struct {
	Value       string
	Description string
}

var smtpSettingChoices = []Completion{
	{"enable", "Enable SMTP delivery"}, {"host", "Set the SMTP server"},
	{"port", "Set the SMTP port"}, {"security", "Set connection security"},
	{"username", "Set the SMTP username"}, {"from", "Set the sender address"},
	{"from-name", "Set the sender display name"},
}

var smtpResetChoices = []Completion{
	{"enable", "Disable SMTP delivery"}, {"host", "Remove the SMTP server"},
	{"port", "Reset the SMTP port"}, {"security", "Reset connection security"},
	{"username", "Remove the SMTP username"}, {"from", "Remove the sender address"},
	{"from-name", "Reset the sender display name"},
}

func (s *Session) doShowCompletion(line string) (*Session, string, bool) {
	line = strings.TrimLeft(line, " \t")
	firstSpace := strings.IndexAny(line, " \t")
	if firstSpace < 0 {
		return nil, "", false
	}
	command, err := resolve(line[:firstSpace], s.keywords())
	if err != nil || command != "do" {
		return nil, "", false
	}
	rest := strings.TrimLeft(line[firstSpace:], " \t")
	words := strings.Fields(rest)
	if len(words) == 0 || !matchesKeyword(words[0], "show") {
		return nil, "", false
	}
	privileged := *s
	privileged.mode = execMode
	return &privileged, rest, true
}

// Complete returns command keywords and known resource names for the input.
func (s *Session) Complete(line string) []string {
	var matches []string
	for _, choice := range s.CompletionHelp(line) {
		matches = append(matches, choice.Value)
	}
	return matches
}

// CompletionUsage returns the usage hint for a contextual help request.
func (s *Session) CompletionUsage(line string) string {
	if s.pending != nil {
		return ""
	}
	if !s.InChat() && pipeIndex(line) >= 0 {
		return ""
	}
	if privileged, rest, ok := s.doShowCompletion(line); ok {
		return privileged.CompletionUsage(rest)
	}
	if !strings.HasSuffix(line, " ") && !strings.HasSuffix(line, "\t") {
		return ""
	}
	words := strings.Fields(line)
	if len(words) == 1 {
		command, err := resolve(words[0], s.keywords())
		if err != nil {
			return ""
		}
		if grammar := s.interactiveGrammar(command); grammar != nil && grammar.argumentHelp && !grammar.suppressUsage {
			return grammar.usage
		}
		if s.mode == configMode && command == "task" {
			return usageTask
		}
		if s.mode == workProjectMode && command == "task" {
			return usageWorkTask
		}
		if (s.mode == taskMode || s.mode == workTaskMode) && command == "notes" {
			return usageNotes
		}
	}
	if len(words) == 2 && s.mode == execMode {
		if command, err := resolve(words[0], s.keywords()); err == nil && command == "use" {
			if _, err := resolve(words[1], []string{"project"}); err == nil {
				return usageUseProject
			}
		}
	}
	if len(words) == 2 && s.mode == configMode {
		command, err := resolve(words[0], s.keywords())
		if err == nil && command == "task" && words[1] != "" && strings.HasPrefix("new", strings.ToLower(words[1])) {
			return usageTaskNew
		}
	}
	if len(words) == 2 && s.mode == workProjectMode {
		command, err := resolve(words[0], s.keywords())
		if err == nil && command == "task" && matchesKeyword(words[1], "add") {
			return usageWorkTaskAdd
		}
	}
	return ""
}

// ArgumentHelp describes a free-form argument without offering it as a completion.
func (s *Session) ArgumentHelp(line string) []Completion {
	if s.pending != nil {
		return nil
	}
	if privileged, rest, ok := s.doShowCompletion(line); ok {
		return privileged.ArgumentHelp(rest)
	}
	if !strings.HasSuffix(line, " ") && !strings.HasSuffix(line, "\t") {
		return nil
	}
	words := strings.Fields(line)
	if len(words) == 2 && matchesKeyword(words[0], "chat") {
		if _, err := resolve(words[0], s.keywords()); err == nil {
			if !chatQuotedRecipient(line) && (strings.EqualFold(words[1], "mute") || strings.EqualFold(words[1], "unmute")) {
				return []Completion{{"<user>", "User to mute or unmute"}}
			}
			return []Completion{{"<message>", "Message to send (omit to enter chat mode)"}}
		}
	}
	if len(words) == 2 && s.mode == configMode &&
		matchesKeyword(words[0], "ssh") && matchesKeyword(words[1], "max-sessions") {
		return []Completion{{"<1-64>", "Maximum simultaneous SSH sessions"}}
	}
	if len(words) == 2 && s.mode == configMode &&
		matchesKeyword(words[0], "color") {
		return []Completion{{"<#RRGGBB>", "Preview a custom hexadecimal color"}}
	}
	if len(words) == 2 && s.mode == execMode && !s.readOnly() &&
		matchesKeyword(words[0], "write") && matchesKeyword(words[1], "theme") {
		return []Completion{{"flash:themes/<name>.theme", "New theme file (existing files are not overwritten)"}}
	}
	if len(words) == 2 && s.mode == execMode && !s.readOnly() {
		if command, err := resolve(words[0], s.keywords()); err == nil && command == "delete" {
			prefix := strings.ToLower(words[1])
			if len(prefix) > len("flash:") && strings.HasPrefix(theme.Prefix, prefix) {
				return []Completion{{"flash:themes/<name>.theme", "Delete a theme file (without a space in the path)"}}
			}
		}
	}
	if len(words) >= 3 && s.mode == execMode && !s.readOnly() &&
		matchesKeyword(words[0], "show") && matchesKeyword(words[1], "logging") && matchesKeyword(words[len(words)-1], "last") {
		return []Completion{{"<count>", "Number of recent messages"}}
	}
	if len(words) == 3 && s.mode == configMode &&
		matchesKeyword(words[0], "logging") && matchesKeyword(words[1], "buffered") && matchesKeyword(words[2], "size") {
		return []Completion{{"<bytes>", "Buffer size from 4096 to 16777216 bytes"}}
	}
	if len(words) == 2 {
		command, err := resolve(words[0], s.keywords())
		if err == nil && command == "copy" {
			if _, err := resolve(words[1], []string{"running-config"}); err == nil {
				return []Completion{{"<name>", "Save to flash with this name"}}
			}
			if _, err := flashReadArgument(words[1]); err == nil {
				return []Completion{{"<name>", "Copy to flash with this name"}}
			}
		}
	}
	if len(words) != 1 {
		return nil
	}
	if command, err := resolve(words[0], s.keywords()); err == nil {
		if grammar := s.interactiveGrammar(command); grammar != nil && grammar.argumentHelp {
			return []Completion{{command, s.commandDescription(command)}}
		}
		if command == "no" && s.mode == aclMode {
			return []Completion{{"<sequence>", "Remove an access list entry"}}
		}
		if command == "task" && s.mode == configMode ||
			command == "task" && s.mode == workProjectMode ||
			command == "notes" && (s.mode == taskMode || s.mode == workTaskMode) {
			description := s.commandDescription(command)
			if command == "task" && s.mode == workProjectMode {
				description = workTaskDescription
			}
			if (s.mode == taskMode || s.mode == workTaskMode) && taskFieldDescriptions[command] != "" {
				description = taskFieldDescriptions[command]
			}
			return []Completion{{command, description}}
		}
	}
	return nil
}

// FallbackCompletionUsage describes a recognized command when no specific
// completion or executable form is available at the cursor.
func (s *Session) FallbackCompletionUsage(line string) string {
	if s.pending != nil {
		return ""
	}
	if !s.InChat() && pipeIndex(line) >= 0 {
		return usagePipe
	}
	if privileged, rest, ok := s.doShowCompletion(line); ok {
		return privileged.FallbackCompletionUsage(rest)
	}
	if !strings.HasSuffix(line, " ") && !strings.HasSuffix(line, "\t") {
		return ""
	}
	words := strings.Fields(line)
	if len(words) == 0 {
		return ""
	}
	if s.mode == aclMode && isNumber(words[0]) {
		return usageACLEntry
	}
	command, err := resolve(words[0], s.keywords())
	if err != nil {
		return ""
	}
	if grammar := s.interactiveGrammar(command); grammar != nil {
		if grammar.fallbackUsage != "" {
			return grammar.fallbackUsage
		}
		return grammar.usage
	}
	switch command {
	case "show":
		switch s.mode {
		case projectMode, tagMode, userMode, aclMode, taskMode, workTaskMode:
			return "usage: show"
		case workProjectMode:
			return "usage: show | " + strings.TrimPrefix(usageWorkShowTask, "usage: ")
		}
		if len(words) > 1 {
			switch {
			case matchesKeyword(words[1], "access-list") && s.mode == execMode && !s.readOnly():
				return usageShowACL
			case matchesKeyword(words[1], "project"):
				return usageShowProject
			case matchesKeyword(words[1], "tag"):
				return usageShowTag
			case matchesKeyword(words[1], "task"):
				return usageShowTaskStatus
			case matchesKeyword(words[1], "logging") && !s.readOnly():
				return "usage: show logging [last <count>] [reverse]"
			case matchesKeyword(words[1], "running-config") && !s.readOnly():
				return "usage: show running-config <section> [<name>|<id>]"
			}
		}
		return strings.TrimSuffix(showHelp, "\n")
	case "do":
		return "usage: do show [<arguments>]"
	case "configure":
		return usageConfigure
	case "exit", "quit":
		return usageExit
	case "end":
		return usageEnd
	case "reload":
		return usageReload
	case "write":
		return usageWrite
	case "copy":
		return "usage: copy running-config startup-config|[flash:]<name> | copy flash:<name> startup-config|running-config|[flash:]<name>"
	case "export":
		return usageExport
	case "import":
		return usageImport
	case "dir":
		return "usage: dir flash:[<directory>/]"
	case "more":
		return "usage: more flash:<name>"
	case "delete":
		return usageDeleteFlash
	case "logging":
		return "usage: logging on | logging buffered <level> | logging buffered size <bytes>"
	case "ssh":
		return "usage: ssh max-sessions <1-64>"
	case "infobar":
		return usageInfobar
	case "notify":
		if s.mode == execMode {
			return usageTestNotify
		}
		if s.mode == userMode {
			return usageUserNotify
		}
		return usageNotify
	case "email":
		return usageEmail
	case "task":
		if s.mode == workProjectMode {
			return usageWorkTask
		}
		return usageTask
	case "notes":
		return usageNotes
	case "password":
		return "usage: password | password encrypted <hash>"
	case "theme":
		return "usage: theme flash:themes/<name>.theme"
	case "color":
		if s.mode == configMode {
			return "usage: color <role> <color|#RRGGBB>"
		}
		return fmt.Sprintf(usageValue, command)
	case "rename":
		return usageRenameProject
	case "use":
		return usageUseProject
	case "chat":
		return usageChat
	case "no":
		switch s.mode {
		case notifyMode:
			return "usage: no enable | smtp <setting> | time | timezone"
		case smtpMode:
			return "usage: no enable|host|port|security|username|from|from-name"
		case configMode:
			return usageNoResource
		case aclMode:
			return usageNoACLEntry
		case userMode:
			return "usage: no password | ssh-key <public-key> | access-group [<name>] | theme | infobar due"
		case taskMode, workTaskMode:
			return usageNoTaskField
		default:
			return usageNoSetting
		}
	}
	return ""
}

// ContextHelp returns concise syntax help while preserving dynamic Tab completion.
func (s *Session) ContextHelp(line string) []Completion {
	if s.pending != nil {
		return nil
	}
	if !s.InChat() && pipeIndex(line) >= 0 {
		return s.CompletionHelp(line)
	}
	if privileged, rest, ok := s.doShowCompletion(line); ok {
		return privileged.ContextHelp(rest)
	}
	if strings.HasSuffix(line, " ") || strings.HasSuffix(line, "\t") {
		words := strings.Fields(line)
		if len(words) == 2 && (s.mode == taskMode || s.mode == workTaskMode) &&
			matchesKeyword(words[0], "no") && matchesKeyword(words[1], "notes") {
			return []Completion{{"<line>", "Remove a note line"}}
		}
		if len(words) == 2 && s.mode == execMode && matchesKeyword(words[0], "use") &&
			matchesKeyword(words[1], "project") {
			choices := make([]Completion, 0, 2)
			if !hasDefaultProject(s.runtime.Running()) {
				choices = append(choices, Completion{"default", workDefaultDescription})
			}
			return append(choices, Completion{"<name>", "Select a project by name"})
		}
		if len(words) == 2 && matchesKeyword(words[0], "show") {
			if s.mode == execMode && !s.readOnly() && matchesKeyword(words[1], "access-list") {
				return []Completion{{"check", "Check project access"}, {"<name>", "Show an access list"}}
			}
			sub, err := resolve(words[1], []string{"project", "tag", "task"})
			if err == nil && (s.mode == execMode || s.mode == workProjectMode && sub == "task") {
				switch sub {
				case "project":
					return []Completion{
						{"status", "Show projects by status"},
						{"<name>", "Show project details"},
					}
				case "tag":
					return []Completion{
						{"summary", "Show all tags"},
						{"<name>", "Show tag details"},
					}
				case "task":
					return []Completion{
						{"status", "Show tasks by status"},
						{"<id>", "Show task details by ID"},
					}
				}
			}
		}
	}
	return append(s.ArgumentHelp(line), s.CompletionHelp(line)...)
}

// CanExecute checks a command without modifying the session or its store.
func (s *Session) CanExecute(line string) bool {
	if s.pending != nil {
		return false
	}
	if privileged, rest, ok := s.doShowCompletion(line); ok {
		return privileged.CanExecute(rest)
	}
	if strings.TrimSpace(line) == "" {
		return false
	}
	words := strings.Fields(line)
	if !s.loading && s.mode == aclMode && isNumber(words[0]) {
		parsed, err := tokenize(line)
		return err == nil && aclPermitGrammar.canExecute(s, parsed)
	}
	if command, err := resolve(words[0], s.keywords()); err == nil {
		if grammar := s.interactiveGrammar(command); grammar != nil && grammar.canExecute != nil {
			parsed, err := tokenize(line)
			if err != nil {
				return false
			}
			parsed[0] = command
			return grammar.canExecute(s, parsed)
		}
		switch command {
		case "chat":
			parsed, err := tokenize(line)
			if err != nil {
				return false
			}
			_, _, action, err := parseChatMute(parsed[1:], chatQuotedRecipient(line))
			if action || err != nil {
				return err == nil
			}
			recipient, _, list, err := parseChat(parsed[1:], chatQuotedRecipient(line))
			if err != nil {
				return false
			}
			if list {
				return true
			}
			_, err = s.runtime.ChatRecipient(s.id, recipient)
			return !errors.Is(err, nruntime.ErrChatSelf)
		case "write":
			if len(words) == 2 && matchesKeyword(words[1], "erase") {
				return !s.readOnly()
			}
			if len(words) == 3 && matchesKeyword(words[1], "erase") {
				_, err := resolve(words[2], []string{"example", "full"})
				return err == nil && s.principal == ""
			}
			if len(words) >= 2 && matchesKeyword(words[1], "theme") {
				if len(words) != 3 {
					return false
				}
				_, err := theme.Path(words[2])
				return err == nil
			}
		case "show":
			if len(words) >= 2 && words[1] != "" && (strings.HasPrefix("flash:", strings.ToLower(words[1])) || strings.HasPrefix(strings.ToLower(words[1]), "flash:")) {
				_, err := FlashDirectory(words[1])
				return len(words) == 2 && s.mode == execMode && !s.readOnly() &&
					(strings.HasPrefix("flash:", strings.ToLower(words[1])) || err == nil)
			}
		case "copy":
			_, err := parseConfigCopy(words[1:])
			return err == nil
		case "dir":
			if len(words) != 2 {
				return false
			}
			_, err := FlashDirectory(words[1])
			return err == nil
		case "delete":
			if len(words) == 2 {
				if strings.HasPrefix(strings.ToLower(words[1]), theme.Prefix) {
					_, err := theme.Path(words[1])
					return err == nil
				}
				_, err := flashArgument(words[1], true)
				return err == nil
			}
			return false
		case "more":
			if len(words) == 2 {
				if strings.HasPrefix(strings.ToLower(words[1]), theme.Prefix) {
					_, err := theme.Path(words[1])
					return err == nil
				}
				_, err := flashReadArgument(words[1])
				return err == nil
			}
			return false
		}
	}
	preview := *s
	preview.runtime = nruntime.New(s.runtime.Running())
	preview.store = completionStore{startup: s.runtime.Startup()}
	preview.preview = true
	_, err := preview.Execute(line)
	return err == nil
}

type completionStore struct {
	startup model.Config
}

func (s completionStore) Load() (model.Config, error) { return s.startup.Clone(), nil }
func (completionStore) Save(model.Config) error       { return nil }

// CompletionHelp returns matching choices and their contextual descriptions.
func (s *Session) CompletionHelp(line string) []Completion {
	if s.pending != nil {
		return nil
	}
	if i := pipeIndex(line); i >= 0 && !s.InChat() {
		if strings.TrimSpace(line[:i]) == "" {
			return nil
		}
		suffix := strings.TrimLeft(line[i+1:], " \t")
		if strings.IndexAny(suffix, " \t\r\n") >= 0 {
			return nil
		}
		var matches []Completion
		for _, choice := range pipeFilterChoices {
			if strings.HasPrefix(choice.Value, strings.ToLower(suffix)) {
				matches = append(matches, choice)
			}
		}
		return matches
	}
	if privileged, rest, ok := s.doShowCompletion(line); ok {
		return privileged.CompletionHelp(rest)
	}
	words := strings.Fields(line)
	if len(words) == 0 || strings.HasSuffix(line, " ") || strings.HasSuffix(line, "\t") {
		words = append(words, "")
	}
	sequencedACL := s.mode == aclMode && len(words) > 1 && isNumber(words[0])
	if sequencedACL {
		words = words[1:]
	}
	var choices []Completion
	if len(words) == 1 {
		keywords := s.keywords()
		if sequencedACL {
			keywords = []string{"permit", "deny"}
		}
		for _, keyword := range keywords {
			description := s.commandDescription(keyword)
			choices = append(choices, Completion{keyword, description})
		}
	} else {
		command, _ := resolve(words[0], s.keywords())
		if grammar := s.interactiveGrammar(command); grammar != nil {
			choices = grammar.complete(s, words[1:])
		} else {
			switch {
			case len(words) == 2 && command == "chat":
				choices = append(choices, Completion{"users", "List online sessions"},
					Completion{"mute", "Mute a user"}, Completion{"unmute", "Unmute a user"})
				for _, user := range s.runtime.ChatUsers() {
					if _, err := s.runtime.ChatRecipient(s.id, user.Name); errors.Is(err, nruntime.ErrChatSelf) {
						continue
					}
					exists := false
					for _, choice := range choices {
						if strings.EqualFold(choice.Value, user.Name) {
							exists = true
							break
						}
					}
					if !exists {
						choices = append(choices, Completion{user.Name, "Chat with this user"})
					}
				}
			case len(words) == 3 && command == "chat" && !chatQuotedRecipient(line) &&
				(strings.EqualFold(words[1], "mute") || strings.EqualFold(words[1], "unmute")):
				choices = s.resourceChoices("user", "Select this user")
				for _, user := range s.runtime.ChatUsers() {
					found := false
					for _, choice := range choices {
						if strings.EqualFold(choice.Value, user.Name) {
							found = true
							break
						}
					}
					if !found {
						choices = append(choices, Completion{user.Name, "Select this user"})
					}
				}
			case len(words) == 2 && command == "do":
				choices = []Completion{{"show", commandByName("show").description}}
			case len(words) == 2 && command == "copy":
				choices = copySourceChoices
			case len(words) == 2 && command == "dir":
				choices = []Completion{flashChoice, {theme.Prefix, "List theme files"}}
			case len(words) == 2 && (command == "delete" || command == "more"):
				choices = []Completion{flashChoice}
			case len(words) == 3 && command == "copy":
				if _, err := resolve(words[1], []string{"running-config"}); err == nil {
					choices = copyDestinationChoices
				} else if strings.HasPrefix(strings.ToLower(words[1]), "flash:") {
					choices = copyRestoreChoices
				}
			case len(words) == 2 && command == "show":
				if s.mode == workProjectMode {
					choices = []Completion{workShowTaskChoice}
				} else if s.mode == execMode {
					choices = showChoices
					if !s.readOnly() {
						choices = append(append([]Completion(nil), choices...), Completion{"flash:", "List files in flash"}, Completion{theme.Prefix, "List theme files"}, Completion{"logging", "Show event log"}, Completion{"access-list", "Show project access lists"})
					}
				}
			case len(words) == 2 && command == "use":
				choices = []Completion{useProjectChoice}
			case len(words) == 2 && command == "configure":
				choices = configureChoices
			case len(words) == 2 && command == "logging" && s.mode == configMode:
				choices = []Completion{{"on", "Enable logging"}, {"buffered", "Configure the log buffer"}}
			case len(words) == 2 && command == "ssh" && s.mode == configMode:
				choices = []Completion{{"max-sessions", "Set the simultaneous SSH session limit"}}
			case len(words) == 2 && command == "infobar" && (s.mode == configMode || s.mode == userMode):
				choices = []Completion{{"top", "Show the infobar above the prompt"}, {"bottom", "Show the infobar below the prompt"}, {"due", "Show overdue and due-today tasks in the infobar"}}
			case len(words) == 2 && command == "notify" && s.mode == execMode:
				choices = []Completion{{"test", "Send a test notification"}}
			case len(words) == 3 && command == "notify" && s.mode == execMode && matchesKeyword(words[1], "test"):
				if s.role() == model.PrivilegeAdmin {
					choices = s.resourceChoices("user", "Send a test notification to this user")
				} else if s.principal != "" {
					choices = []Completion{{s.principal, "Send a test notification to yourself"}}
				}
			case len(words) == 2 && command == "notify" && s.mode == configMode:
				choices = []Completion{{"enable", "Enable the daily digest"}, {"smtp", "Configure the SMTP server"}, {"time", "Set the send time"}, {"timezone", "Set the send timezone"}}
			case len(words) == 2 && command == "notify" && s.mode == userMode:
				choices = []Completion{{"enable", "Receive the daily digest"}, {"time", "Override the send time"}, {"timezone", "Override the send timezone"}}
			case len(words) == 3 && command == "notify" && s.mode == configMode && matchesKeyword(words[1], "smtp"):
				choices = smtpSettingChoices
			case len(words) == 2 && command == "smtp" && s.mode == notifyMode:
				choices = smtpSettingChoices
			case len(words) == 3 && command == "smtp" && s.mode == notifyMode && matchesKeyword(words[1], "security"):
				choices = []Completion{{"starttls", "Upgrade a plain connection with STARTTLS"}, {"tls", "Use implicit TLS"}, {"none", "No encryption"}}
			case len(words) == 4 && command == "notify" && s.mode == configMode && matchesKeyword(words[1], "smtp") && matchesKeyword(words[2], "security"):
				choices = []Completion{{"starttls", "Upgrade a plain connection with STARTTLS"}, {"tls", "Use implicit TLS"}, {"none", "No encryption"}}
			case len(words) == 3 && command == "logging" && s.mode == configMode && matchesKeyword(words[1], "buffered"):
				choices = []Completion{{"size", "Set buffer size in bytes"}}
				for _, level := range model.LoggingLevels() {
					choices = append(choices, Completion{level, "Set logging severity"})
				}
			case command == "show" && s.mode == execMode && !s.readOnly() && len(words) >= 3 && matchesKeyword(words[1], "logging"):
				if len(words) == 3 {
					choices = []Completion{{"last", "Show the most recent entries"}, {"reverse", "Show newest entries first"}}
				} else if len(words) == 4 && matchesKeyword(words[2], "reverse") {
					choices = []Completion{{"last", "Show the most recent entries"}}
				} else if len(words) == 5 && matchesKeyword(words[2], "last") {
					choices = []Completion{{"reverse", "Show newest entries first"}}
				}
			case len(words) == 2 && (command == "export" || command == "import"):
				choices = []Completion{{"tasks", "Exchange tasks"}}
			case len(words) == 3 && (command == "export" || command == "import"):
				choices = transferFormatChoices
			case len(words) == 2 && command == "write":
				choices = writeChoices
			case len(words) == 3 && command == "write" && matchesKeyword(words[1], "theme"):
				choices = []Completion{{theme.Prefix, "New theme in flash"}}
			case len(words) == 3 && command == "write" && matchesKeyword(words[1], "erase") && s.principal == "":
				choices = []Completion{{"example", "Restore the example configuration"}, {"full", "Remove backups, themes, logs, examples, and the SSH host key"}}
			case len(words) == 2 && command == "color" && s.mode == configMode:
				for _, role := range model.ColorRoles() {
					choices = append(choices, Completion{role, "Color role to preview"})
				}
			case len(words) == 3 && command == "color" && s.mode == configMode:
				for _, color := range model.ColorNames() {
					choices = append(choices, Completion{color, "Preview this color"})
				}
			case len(words) == 2 && command == "notes" && !s.loading && (s.mode == taskMode || s.mode == workTaskMode):
				choices = []Completion{{"edit", "Replace notes using multiline input"}}
			case len(words) == 2 && command == "task" && s.mode == configMode:
				choices = append([]Completion{taskNewChoice}, s.taskChoices(taskEditDescription)...)
			case len(words) == 2 && command == "task" && s.mode == workProjectMode:
				choices = append([]Completion{taskAddChoice}, s.taskChoices(taskEditDescription)...)
			case len(words) == 2 && command == "rename" && s.mode == configMode:
				choices = []Completion{renameProjectChoice}
			case len(words) == 2 && command == "no":
				switch s.mode {
				case configMode:
					choices = append(append([]Completion(nil), removeResourceChoices...), Completion{"logging", "Disable logging"}, Completion{"ssh", "Reset SSH settings"}, Completion{"notify", "Reset notification settings"}, Completion{"theme", "Disable the color theme"}, Completion{"infobar", "Hide the due notice from the infobar"}, Completion{"color", "Clear temporary color previews"})
				case notifyMode:
					choices = []Completion{{"enable", "Disable the daily digest"}, {"smtp", "Reset SMTP settings"}, {"time", "Reset the send time"}, {"timezone", "Reset the send timezone"}}
				case smtpMode:
					choices = smtpResetChoices
				case projectMode, workProjectMode:
					choices = removeProjectFieldChoices
				case tagMode:
					choices = removeTagFieldChoices
				case aclMode:
					choices = []Completion{{"remark", "Remove the remark"}}
					if list := auth.FindAccessList(s.runtime.Running(), s.name); list != nil {
						for _, entry := range list.Entries {
							choices = append(choices, Completion{strconv.Itoa(entry.Seq), "Remove this access list entry"})
						}
					}
				case userMode:
					choices = []Completion{{"access-group", "Remove an access list"}, {"password", "Remove the password"}, {"ssh-key", "Remove an SSH public key"}, {"theme", "Use the shared theme"}, {"infobar", "Hide the due notice from the infobar"}, {"email", "Remove the email address"}, {"notify", "Reset notification settings"}}
					if s.readOnly() {
						choices = choices[3:5]
					}
				case taskMode, workTaskMode:
					choices = taskRemoveChoices
				}
			case len(words) == 3 && command == "no" && s.mode == configMode:
				kind, _ := resolve(words[1], []string{"project", "tag", "task", "user", "access-list", "logging", "ssh", "notify", "theme", "infobar", "color"})
				if kind == "access-list" {
					for _, list := range s.runtime.Running().AccessLists {
						choices = append(choices, Completion{list.Name, "Delete this access list"})
					}
				} else if kind == "task" {
					choices = s.taskChoices(taskDeleteDescription)
				} else if kind == "logging" {
					choices = []Completion{{"on", "Disable logging"}}
				} else if kind == "notify" {
					choices = []Completion{{"enable", "Disable the daily digest"}, {"smtp", "Reset SMTP settings"}, {"time", "Reset the send time"}, {"timezone", "Reset the send timezone"}}
				} else if kind == "ssh" {
					choices = []Completion{{"max-sessions", "Reset the SSH session limit"}}
				} else if kind == "color" {
					for _, role := range model.ColorRoles() {
						choices = append(choices, Completion{role, "Clear this temporary color preview"})
					}
				} else {
					choices = s.resourceChoices(kind, deleteResourceDescriptions[kind])
				}
			case len(words) == 3 && command == "no" && s.mode == notifyMode && matchesKeyword(words[1], "smtp"):
				choices = smtpResetChoices
			case len(words) == 4 && command == "no" && s.mode == configMode && matchesKeyword(words[1], "notify") && matchesKeyword(words[2], "smtp"):
				choices = smtpResetChoices
			case len(words) == 3 && command == "no" && s.mode == userMode && matchesKeyword(words[1], "notify") && !s.readOnly():
				choices = []Completion{{"enable", "Disable the daily digest"}, {"time", "Reset the send time"}, {"timezone", "Reset the send timezone"}}
			case len(words) == 3 && command == "no" && (s.mode == taskMode || s.mode == workTaskMode):
				kind, _ := resolve(words[1], []string{"project", "tag", "priority", "due", "url", "ticket-id", "notes"})
				if kind == "tag" {
					cfg := s.runtime.Running()
					if task := findTask(&cfg, s.taskID); task != nil {
						for _, tag := range task.Tags {
							choices = append(choices, Completion{tag, taskRemoveTagDescription})
						}
					}
				}
				if kind == "notes" {
					cfg := s.runtime.Running()
					if task := findTask(&cfg, s.taskID); task != nil {
						for i := range task.Notes {
							choices = append(choices, Completion{strconv.Itoa(i + 1), "Remove this note line"})
						}
					}
				}
			case len(words) == 3 && command == "rename" && s.mode == configMode:
				if kind, err := resolve(words[1], []string{"project"}); err == nil && kind == "project" {
					choices = s.resourceChoices("project", renameProjectDescription)
				}
			case len(words) == 3 && command == "use":
				if _, err := resolve(words[1], []string{"project"}); err == nil {
					if !hasDefaultProject(s.runtime.Running()) {
						choices = append(choices, Completion{"default", workDefaultDescription})
					}
					for _, choice := range s.resourceChoices("project", workProjectDescription) {
						if !strings.EqualFold(choice.Value, "default") {
							choices = append(choices, choice)
						}
					}
				}
			case len(words) == 3 && command == "show" && (s.mode == execMode || s.mode == workProjectMode):
				if s.mode == execMode && matchesKeyword(words[1], "mind") {
					choices = append(choices, Completion{"inbox", "Show captured items"}, Completion{"focus", "Show today's focus"}, Completion{"checkin", "Show the daily check-in"}, Completion{"recovery", "Show breaks and downtime"}, Completion{"worries", "Show open worries"})
					break
				}
				if s.mode == execMode && !s.readOnly() && matchesKeyword(words[1], "access-list") {
					choices = append(choices, Completion{"check", "Check project access"})
					for _, list := range s.runtime.Running().AccessLists {
						choices = append(choices, Completion{list.Name, "Show this access list"})
					}
					break
				}
				sub, _ := resolve(words[1], []string{"project", "tag", "task", "version", "status", "running-config", "startup-config"})
				if sub == "task" {
					choices = append([]Completion{{"status", "Show tasks by status"}}, s.taskChoices(taskShowDescription)...)
				} else if s.mode == execMode {
					switch sub {
					case "running-config":
						choices = runningConfigSections
					case "project":
						choices = []Completion{{"status", "Show projects by status"}}
						for _, choice := range s.resourceChoices(sub, showResourceDescriptions[sub]) {
							if !strings.EqualFold(choice.Value, "status") {
								choices = append(choices, choice)
							}
						}
					case "tag":
						choices = []Completion{showTagSummaryChoice}
						for _, choice := range s.resourceChoices(sub, showResourceDescriptions[sub]) {
							if !strings.EqualFold(choice.Value, "summary") {
								choices = append(choices, choice)
							}
						}
					}
				}
			case len(words) == 4 && command == "show" && (s.mode == execMode || s.mode == workProjectMode):
				if s.mode == execMode && !s.readOnly() && matchesKeyword(words[1], "access-list") && matchesKeyword(words[2], "check") {
					choices = s.resourceChoices("user", "Check this user's access")
					break
				}
				sub, _ := resolve(words[1], []string{"project", "tag", "task", "version", "status", "running-config", "startup-config"})
				switch sub {
				case "running-config":
					if s.mode == execMode {
						section, _ := resolveRunningConfigSection(words[2])
						switch section {
						case "task":
							choices = s.taskChoices(taskShowDescription)
						case "project", "tag", "user":
							choices = s.resourceChoices(section, "Show this configuration")
						case "access-list":
							for _, list := range s.runtime.Running().AccessLists {
								choices = append(choices, Completion{list.Name, "Show this access list configuration"})
							}
						}
					}
				case "project":
					if s.mode == execMode && matchesKeyword(words[2], "status") {
						choices = projectStatusFilterChoices
					}
				case "task":
					if matchesKeyword(words[2], "status") {
						choices = taskStatusFilterChoices
					}
				}
			case len(words) == 5 && command == "show" && (s.mode == execMode || s.mode == workProjectMode):
				if s.mode == execMode && !s.readOnly() && matchesKeyword(words[1], "access-list") && matchesKeyword(words[2], "check") {
					choices = []Completion{{"project", "Check project access"}}
					break
				}
				sub, _ := resolve(words[1], []string{"project", "tag", "task", "version", "status", "running-config", "startup-config"})
				if sub == "task" && matchesKeyword(words[2], "status") {
					filter, _ := resolve(words[3], []string{"all", "pending", "in-progress", "completed", "overdue", "today", "week", "project", "tag", "mine", "user"})
					switch filter {
					case "mine":
						choices = []Completion{{"today", "Show only tasks due today"}, {"week", "Show only tasks due in the next 7 days"}}
					case "project":
						choices = append([]Completion{{"default", taskFilterProjectDescription}}, s.resourceChoices("project", taskFilterProjectDescription)...)
					case "tag":
						choices = s.resourceChoices("tag", taskFilterTagDescription)
					case "user":
						choices = s.resourceChoices("user", "Filter by this user")
					}
				}
			case len(words) == 6 && command == "show" && s.mode == execMode && !s.readOnly() &&
				matchesKeyword(words[1], "access-list") && matchesKeyword(words[2], "check") && matchesKeyword(words[4], "project"):
				choices = s.resourceChoices("project", "Check access to this project")
				if !hasDefaultProject(s.runtime.Running()) {
					choices = append(choices, Completion{"default", "Check access to the default project"})
				}
			}
		}
	}
	var matches []Completion
	prefix := strings.ToLower(words[len(words)-1])
	command, _ := resolve(words[0], s.keywords())
	for _, choice := range choices {
		if choice.Value == "flash:" && prefix == "flash:" && (command == "copy" || command == "delete" || command == "more") {
			continue
		}
		if strings.HasPrefix(strings.ToLower(choice.Value), prefix) {
			matches = append(matches, choice)
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].Value < matches[j].Value })
	return matches
}

func matchesKeyword(word, keyword string) bool {
	_, err := resolve(word, []string{keyword})
	return err == nil
}

// FlashCompletion returns matching flash filenames without changing storage.
func (s *Session) FlashCompletion(line string) ([]Completion, error) {
	if s.pending != nil {
		return nil, nil
	}
	if privileged, rest, ok := s.doShowCompletion(line); ok {
		return privileged.FlashCompletion(rest)
	}
	if s.readOnly() && !(s.mode == userMode && s.role() == model.PrivilegeUser) {
		return nil, nil
	}
	words := strings.Fields(line)
	trailing := strings.HasSuffix(line, " ") || strings.HasSuffix(line, "\t")
	command := ""
	if len(words) > 0 {
		command, _ = resolve(words[0], s.keywords())
	}
	if s.mode == execMode && (command == "show" || command == "dir") &&
		len(words) == 2 && !trailing && strings.HasPrefix(strings.ToLower(words[1]), "flash:") {
		prefix := words[1]
		relative := prefix[len("flash:"):]
		parent := ""
		if index := strings.LastIndex(relative, "/"); index >= 0 {
			parent = relative[:index]
		}
		if _, err := FlashDirectory("flash:" + parent); err != nil {
			return nil, nil
		}
		if s.flash == nil {
			return nil, fmt.Errorf("flash storage is unavailable")
		}
		var entries []FlashEntry
		var err error
		if parent == "" {
			entries, err = s.flash.List()
		} else {
			entries, err = s.flash.ListDirectory("flash:" + parent)
		}
		if err != nil {
			return nil, err
		}
		var choices []Completion
		for _, entry := range entries {
			if !entry.IsDir {
				continue
			}
			directory := "flash:"
			if parent != "" {
				directory += parent + "/"
			}
			directory += entry.Name + "/"
			if _, err := FlashDirectory(directory); err != nil || directory == theme.Prefix {
				continue
			}
			if strings.HasPrefix(strings.ToLower(directory), strings.ToLower(prefix)) {
				choices = append(choices, Completion{directory, "Flash directory"})
			}
		}
		return choices, nil
	}
	if ((s.mode == configMode || s.mode == userMode) && command == "theme" || s.mode == execMode && (command == "more" || command == "delete")) &&
		len(words) >= 1 && len(words) <= 2 && (len(words) == 2 && !trailing || len(words) == 1 && trailing) {
		prefix := ""
		if len(words) == 2 {
			prefix = words[1]
		}
		if (command == "more" || command == "delete") && !strings.HasPrefix(strings.ToLower(prefix), theme.Prefix) {
			// Other flash files are completed below.
		} else if !strings.HasPrefix(theme.Prefix, strings.ToLower(prefix)) && !strings.HasPrefix(strings.ToLower(prefix), theme.Prefix) {
			return nil, nil
		} else {
			if s.flash == nil {
				return nil, fmt.Errorf("flash storage is unavailable")
			}
			entries, err := s.flash.ListThemes()
			if err != nil {
				return nil, err
			}
			var choices []Completion
			for _, entry := range entries {
				path := theme.Prefix + entry.Name
				if strings.HasPrefix(strings.ToLower(path), strings.ToLower(prefix)) {
					choices = append(choices, Completion{path, "Theme file"})
				}
			}
			return choices, nil
		}
	}
	if trailing {
		return nil, nil
	}
	if len(words) < 2 {
		return nil, nil
	}
	command, err := resolve(words[0], s.keywords())
	if err != nil {
		return nil, nil
	}
	valid := len(words) == 2 && (command == "copy" || command == "delete" || command == "more")
	if len(words) == 3 && command == "copy" {
		_, err := resolve(words[1], []string{"running-config"})
		if err == nil {
			valid = true
		} else {
			_, err = flashReadArgument(words[1])
			valid = err == nil
		}
	}
	prefix := words[len(words)-1]
	if !valid || !strings.HasPrefix(strings.ToLower(prefix), "flash:") {
		return nil, nil
	}
	if s.flash == nil {
		return nil, fmt.Errorf("flash storage is unavailable")
	}
	entries, err := s.flash.List()
	if err != nil {
		return nil, err
	}
	var choices []Completion
	for _, entry := range entries {
		if entry.IsDir {
			if (command == "more" || command == "delete") && entry.Name == "themes" && strings.HasPrefix(theme.Prefix, strings.ToLower(prefix)) {
				choices = append(choices, Completion{theme.Prefix, "Theme directory"})
			}
			continue
		}
		if entry.Name == "logging" {
			continue
		}
		if entry.Name == StartupFlashName && command != "more" && !(command == "copy" && len(words) == 2) {
			continue
		}
		name := "flash:" + entry.Name
		if strings.HasPrefix(strings.ToLower(name), strings.ToLower(prefix)) {
			description := "Configuration backup"
			if command == "more" || entry.Name == StartupFlashName {
				description = "Configuration file"
			}
			choices = append(choices, Completion{name, description})
		}
	}
	return choices, nil
}

func (s *Session) taskChoices(description string) []Completion {
	var choices []Completion
	cfg := s.runtime.Running()
	for _, task := range cfg.Tasks {
		if s.projectAccess(cfg, task.Project) == auth.AccessNone {
			continue
		}
		if s.mode == workProjectMode && !strings.EqualFold(taskProject(task), s.name) {
			continue
		}
		choices = append(choices, Completion{strconv.Itoa(task.ID), description})
	}
	return choices
}

func (s *Session) resourceChoices(kind, description string) []Completion {
	var choices []Completion
	cfg := s.runtime.Running()
	if kind == "project" {
		for _, project := range cfg.Projects {
			if s.projectAccess(cfg, project.Name) == auth.AccessNone {
				continue
			}
			choices = append(choices, Completion{project.Name, description})
		}
	} else if kind == "tag" {
		for _, tag := range cfg.Tags {
			choices = append(choices, Completion{tag.Name, description})
		}
	} else if kind == "user" {
		for _, user := range cfg.Users {
			choices = append(choices, Completion{user.Name, description})
		}
	}
	return choices
}
