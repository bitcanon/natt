package interpreter

import (
	"fmt"
	"strings"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

type modeSet uint16

const (
	modeExec        modeSet = 1 << execMode
	modeConfig      modeSet = 1 << configMode
	modeProject     modeSet = 1 << projectMode
	modeTag         modeSet = 1 << tagMode
	modeTask        modeSet = 1 << taskMode
	modeWorkProject modeSet = 1 << workProjectMode
	modeWorkTask    modeSet = 1 << workTaskMode
	modeUser        modeSet = 1 << userMode
	modeACL         modeSet = 1 << aclMode
	modeNotify      modeSet = 1 << notifyMode
	modeSMTP        modeSet = 1 << smtpMode
	modeMind        modeSet = 1 << mindMode
	modeAll                 = modeExec | modeConfig | modeProject | modeTag | modeTask | modeWorkProject | modeWorkTask | modeUser | modeACL | modeNotify | modeSMTP | modeMind
)

type commandArgument struct {
	choices func(*Session) []Completion
	accept  func(string) bool
}

type commandGrammar struct {
	usage         string
	fallbackUsage string
	argumentHelp  bool
	suppressUsage bool
	repeatLast    bool
	arguments     []commandArgument
	completeArgs  func(*Session, []string) []Completion
	execute       func(*Session, []string) (Result, error)
	canExecute    func(*Session, []string) bool
}

type modeGrammar struct {
	modes   modeSet
	grammar *commandGrammar
}

type commandDefinition struct {
	name, description string
	admin, user, view modeSet
	grammar           *commandGrammar
	grammars          []modeGrammar
}

func aclLists(description string) func(*Session) []Completion {
	return func(s *Session) []Completion {
		var choices []Completion
		for _, list := range s.runtime.Running().AccessLists {
			choices = append(choices, Completion{list.Name, description})
		}
		return choices
	}
}

func aclEntryProjects(s *Session) []Completion {
	return append([]Completion{{model.AnyProject, "Match every project"}}, s.resourceChoices("project", "Match this project")...)
}

func executeConfiguredCommand(s *Session, words []string) (Result, error) {
	return Result{}, s.configure(words)
}

func canExecuteConfigured(s *Session, words []string) bool {
	if s.principal != "" && auth.FindUser(s.runtime.Running(), s.principal) == nil {
		return false
	}
	preview := *s
	preview.runtime = nruntime.New(s.runtime.Running())
	preview.preview = true
	return preview.configure(words) == nil
}

func configuredGrammar(usage string, argumentHelp, suppressUsage, repeatLast bool, choices func(*Session) []Completion) *commandGrammar {
	g := &commandGrammar{
		usage: usage, argumentHelp: argumentHelp, suppressUsage: suppressUsage, repeatLast: repeatLast,
		execute: executeConfiguredCommand, canExecute: canExecuteConfigured,
	}
	if choices != nil {
		g.arguments = []commandArgument{{choices: choices}}
	}
	return g
}

var weekdayChoices = []Completion{
	{"monday", "Next Monday"}, {"tuesday", "Next Tuesday"}, {"wednesday", "Next Wednesday"},
	{"thursday", "Next Thursday"}, {"friday", "Next Friday"}, {"saturday", "Next Saturday"}, {"sunday", "Next Sunday"},
}

func dueGrammar() *commandGrammar {
	g := configuredGrammar(usageDue, true, false, false, nil)
	g.completeArgs = func(_ *Session, args []string) []Completion {
		if len(args) == 2 && strings.EqualFold(args[0], "on") {
			return weekdayChoices
		}
		return nil
	}
	return g
}

func namedResources(kind, description string) func(*Session) []Completion {
	return func(s *Session) []Completion { return s.resourceChoices(kind, description) }
}

func projectEditChoices(s *Session) []Completion {
	choices := s.resourceChoices("project", "")
	for i := range choices {
		choices[i].Description = "Edit the " + choices[i].Value + " project"
	}
	return choices
}

func taskProjectChoices(s *Session) []Completion {
	return append([]Completion{{"default", taskDefaultProjectDescription}}, s.resourceChoices("project", taskProjectDescription)...)
}

func taskTagGrammar() *commandGrammar {
	g := configuredGrammar(usageTaskTags, true, false, true, namedResources("tag", taskTagDescription))
	g.fallbackUsage = fmt.Sprintf(usageName, "tag")
	return g
}

func statusChoices(s *Session) []Completion {
	if s.mode == taskMode || s.mode == workTaskMode {
		return taskStatusChoices
	}
	return projectStatusChoices
}

func priorityChoices(s *Session) []Completion {
	if s.mode == projectMode || s.mode == workProjectMode {
		return projectPriorityChoices
	}
	return taskPriorityChoices
}

var (
	aclListGrammar = &commandGrammar{
		usage: usageAccessList, argumentHelp: true,
		arguments:  []commandArgument{{choices: aclLists("Edit this access list")}},
		execute:    executeConfiguredCommand,
		canExecute: canExecuteConfigured,
	}
	aclGroupGrammar = &commandGrammar{
		usage: usageAccessGroup, argumentHelp: true,
		arguments:  []commandArgument{{choices: aclLists("Use this access list")}},
		execute:    executeConfiguredCommand,
		canExecute: canExecuteConfigured,
	}
	aclRemarkGrammar = &commandGrammar{
		usage: usageACLRemark, argumentHelp: true,
		execute: executeConfiguredCommand, canExecute: canExecuteConfigured,
	}
	aclPermitGrammar = &commandGrammar{
		usage: usageACLEntry,
		arguments: []commandArgument{
			{choices: func(*Session) []Completion { return []Completion{{"project", "Match a project"}} }, accept: func(word string) bool { return matchesKeyword(word, "project") }},
			{choices: aclEntryProjects},
			{choices: func(*Session) []Completion { return []Completion{{"read-only", "Allow viewing only"}} }},
		},
		execute: executeConfiguredCommand, canExecute: canExecuteConfigured,
	}
	aclDenyGrammar = &commandGrammar{
		usage: usageACLEntry,
		arguments: []commandArgument{
			{choices: func(*Session) []Completion { return []Completion{{"project", "Match a project"}} }, accept: func(word string) bool { return matchesKeyword(word, "project") }},
			{choices: aclEntryProjects},
		},
		execute: executeConfiguredCommand, canExecute: canExecuteConfigured,
	}
)

var commandDefinitions = []commandDefinition{
	{name: "show", description: "Show application information", admin: modeExec | modeProject | modeTag | modeUser | modeACL | modeTask | modeWorkProject | modeWorkTask, user: modeExec | modeUser | modeTask | modeWorkProject | modeWorkTask, view: modeAll &^ modeMind},
	{name: "chat", description: "Chat with users, list sessions, or manage mutes", admin: modeAll, user: modeAll, view: modeAll},
	{name: "do", description: "Run a privileged show command", admin: modeAll &^ modeExec, user: modeAll &^ modeExec},
	{name: "exit", description: "Leave the current mode", admin: modeAll, user: modeAll, view: modeAll},
	{name: "end", description: "Return to privileged mode", admin: modeAll, user: modeAll},
	{name: "mind", description: "Enter Mind Management mode", admin: modeExec, user: modeExec, view: modeExec},
	{name: "capture", description: "Capture something on your mind", admin: modeMind, user: modeMind, view: modeMind},
	{name: "dump", description: "Perform a brain dump", admin: modeMind, user: modeMind, view: modeMind},
	{name: "inbox", description: "Review captured items", admin: modeMind, user: modeMind, view: modeMind},
	{name: "process", description: "Process inbox items", admin: modeMind, user: modeMind, view: modeMind},
	{name: "today", description: "Show today's overview", admin: modeMind, user: modeMind, view: modeMind},
	{name: "focus", description: "Manage daily priorities", admin: modeMind, user: modeMind, view: modeMind},
	{name: "next", description: "Show the next step", admin: modeMind, user: modeMind, view: modeMind},
	{name: "defer", description: "Move an item to a later date", admin: modeMind, user: modeMind, view: modeMind},
	{name: "done", description: "Mark an item as done", admin: modeMind, user: modeMind, view: modeMind},
	{name: "checkin", description: "Record a daily check-in", admin: modeMind, user: modeMind, view: modeMind},
	{name: "recovery", description: "Manage breaks and downtime", admin: modeMind, user: modeMind, view: modeMind},
	{name: "worries", description: "Manage worries and concerns", admin: modeMind, user: modeMind, view: modeMind},
	{name: "configure", description: "Enter configuration mode", admin: modeExec, user: modeExec},
	{name: "use", description: "Select a project context", admin: modeExec, user: modeExec},
	{name: "write", description: "Save the configuration", admin: modeExec},
	{name: "reload", description: "Reload the startup configuration", admin: modeExec},
	{name: "quit", description: "Exit the interactive shell", admin: modeExec, user: modeExec, view: modeAll},
	{name: "copy", description: "Copy a configuration", admin: modeExec},
	{name: "export", description: "Export tasks to JSON, CSV or Markdown", admin: modeExec},
	{name: "import", description: "Import tasks from JSON, CSV or Markdown", admin: modeExec},
	{name: "dir", description: "List files in flash", admin: modeExec},
	{name: "delete", description: "Delete a file from flash", admin: modeExec},
	{name: "more", description: "Display a file from flash", admin: modeExec},
	{name: "project", description: "Create or edit a project", admin: modeConfig | modeTask | modeWorkTask, user: modeTask | modeWorkTask, grammars: []modeGrammar{
		{modeConfig, configuredGrammar(fmt.Sprintf(usageName, "project"), true, false, false, projectEditChoices)},
		{modeTask | modeWorkTask, configuredGrammar(fmt.Sprintf(usageName, "project"), true, false, false, taskProjectChoices)},
	}},
	{name: "tag", description: "Create or edit a tag", admin: modeConfig | modeTask | modeWorkTask, user: modeTask | modeWorkTask, grammars: []modeGrammar{
		{modeConfig, configuredGrammar(fmt.Sprintf(usageName, "tag"), true, false, false, namedResources("tag", editResourceDescriptions["tag"]))},
		{modeTask | modeWorkTask, taskTagGrammar()},
	}},
	{name: "hostname", description: "Set the hostname", admin: modeConfig, grammar: configuredGrammar(fmt.Sprintf(usageName, "hostname"), true, false, false, nil)},
	{name: "no", description: "Remove a configuration setting", admin: modeAll &^ modeExec &^ modeMind, user: modeConfig | modeUser | modeTask | modeWorkTask},
	{name: "description", description: "Set the description", admin: modeProject | modeTag | modeWorkProject, grammar: configuredGrammar(fmt.Sprintf(usageValue, "description"), true, true, false, nil)},
	{name: "status", description: "Set the project status", admin: modeProject | modeWorkProject | modeTask | modeWorkTask, user: modeTask | modeWorkTask, grammar: configuredGrammar(fmt.Sprintf(usageValue, "status"), false, false, false, statusChoices)},
	{name: "color", description: "Set the project color", admin: modeConfig | modeProject | modeWorkProject},
	{name: "theme", description: "Select a theme file from flash", admin: modeConfig | modeUser, user: modeUser},
	{name: "infobar", description: "Set the personal infobar position or due notice", admin: modeConfig | modeUser, user: modeConfig},
	{name: "task", description: "Create or edit a task", admin: modeConfig | modeWorkProject, user: modeConfig | modeWorkProject},
	{name: "rename", description: "Rename a project", admin: modeConfig},
	{name: "user", description: "Create or edit a user", admin: modeConfig, user: modeConfig, grammar: configuredGrammar(fmt.Sprintf(usageName, "user"), true, false, false, namedResources("user", editResourceDescriptions["user"]))},
	{name: "access-list", description: "Create or edit a project access list", admin: modeConfig, grammar: aclListGrammar},
	{name: "access-group", description: "Apply an access list to the user", admin: modeUser, grammar: aclGroupGrammar},
	{name: "remark", description: "Set the access list remark", admin: modeACL, grammar: aclRemarkGrammar},
	{name: "permit", description: "Permit access to a project", admin: modeACL, grammar: aclPermitGrammar},
	{name: "deny", description: "Deny access to a project", admin: modeACL, grammar: aclDenyGrammar},
	{name: "privilege", description: "Set the user's privilege", admin: modeUser, grammar: configuredGrammar("", false, false, false, func(*Session) []Completion {
		return []Completion{{"admin", "Full access"}, {"user", "Create and edit tasks"}, {"read-only", "Read-only access"}}
	})},
	{name: "password", description: "Set the user's password", admin: modeUser},
	{name: "ssh-key", description: "Add an SSH public key", admin: modeUser, grammar: configuredGrammar("usage: ssh-key <public-key>", true, false, false, nil)},
	{name: "ssh", description: "Configure the SSH server", admin: modeConfig},
	{name: "logging", description: "Configure event logging", admin: modeConfig},
	{name: "notify", description: "Configure or test e-mail notifications", admin: modeExec | modeConfig | modeUser, user: modeExec, view: modeExec},
	{name: "smtp", description: "Configure SMTP delivery", admin: modeNotify},
	{name: "enable", description: "Enable notifications or SMTP delivery", admin: modeNotify | modeSMTP, grammar: configuredGrammar("usage: enable", false, false, false, nil)},
	{name: "time", description: "Set the notification time", admin: modeNotify, grammar: configuredGrammar("usage: time <HH:MM>", true, false, false, nil)},
	{name: "timezone", description: "Set the notification timezone", admin: modeNotify, grammar: configuredGrammar("usage: timezone <zone>", true, false, false, nil)},
	{name: "host", description: "Set the SMTP host", admin: modeSMTP, grammar: configuredGrammar("usage: host <host>", true, false, false, nil)},
	{name: "port", description: "Set the SMTP port", admin: modeSMTP, grammar: configuredGrammar("usage: port <port>", true, false, false, nil)},
	{name: "security", description: "Set SMTP connection security", admin: modeSMTP, grammar: configuredGrammar("usage: security starttls|tls|none", false, false, false, func(*Session) []Completion {
		return []Completion{{"starttls", "Upgrade a plain connection with STARTTLS"}, {"tls", "Use implicit TLS"}, {"none", "No encryption"}}
	})},
	{name: "username", description: "Set the SMTP username", admin: modeSMTP, grammar: configuredGrammar("usage: username <name>", true, false, false, nil)},
	{name: "from", description: "Set the sender address", admin: modeSMTP, grammar: configuredGrammar("usage: from <address>", true, false, false, nil)},
	{name: "from-name", description: "Set the sender display name", admin: modeSMTP, grammar: configuredGrammar("usage: from-name <name>", true, false, false, nil)},
	{name: "email", description: "Set the user's e-mail address", admin: modeUser},
	{name: "title", description: "Set the task title", admin: modeTask | modeWorkTask, user: modeTask | modeWorkTask, grammar: configuredGrammar(fmt.Sprintf(usageValue, "title"), true, true, false, nil)},
	{name: "priority", description: "Set the task priority", admin: modeProject | modeWorkProject | modeTask | modeWorkTask, user: modeTask | modeWorkTask, grammar: configuredGrammar(fmt.Sprintf(usageValue, "priority"), false, false, false, priorityChoices)},
	{name: "due", description: "Set the due date", admin: modeProject | modeWorkProject | modeTask | modeWorkTask, user: modeTask | modeWorkTask, grammar: dueGrammar()},
	{name: "completed-date", description: "Set the completion date", admin: modeTask | modeWorkTask, user: modeTask | modeWorkTask, grammar: configuredGrammar(usageCompletedDate, true, false, false, nil)},
	{name: "url", description: "Set the task URL", admin: modeProject | modeWorkProject | modeTask | modeWorkTask, user: modeTask | modeWorkTask, grammar: configuredGrammar(fmt.Sprintf(usageValue, "url"), true, false, false, nil)},
	{name: "ticket-id", description: "Set the ticket ID", admin: modeTask | modeWorkTask, user: modeTask | modeWorkTask, grammar: configuredGrammar(fmt.Sprintf(usageValue, "ticket-id"), true, false, false, nil)},
	{name: "notes", description: "Set the task notes", admin: modeTask | modeWorkTask, user: modeTask | modeWorkTask},
	{name: "assign", description: "Assign the task to a user", admin: modeTask | modeWorkTask, user: modeTask | modeWorkTask, grammar: configuredGrammar(fmt.Sprintf(usageValue, "assign"), false, false, false, namedResources("user", "Select this user"))},
	{name: "owner", description: "Set the task owner", admin: modeProject | modeWorkProject | modeTask | modeWorkTask, grammar: configuredGrammar(fmt.Sprintf(usageValue, "owner"), false, false, false, namedResources("user", "Select this user"))},
}

func commandByName(name string) *commandDefinition {
	for i := range commandDefinitions {
		if commandDefinitions[i].name == name {
			return &commandDefinitions[i]
		}
	}
	return nil
}

func (s *Session) availableCommands() []*commandDefinition {
	role := s.role()
	current := modeSet(1) << s.mode
	var available []*commandDefinition
	for i := range commandDefinitions {
		command := &commandDefinitions[i]
		modes := command.admin
		if role != model.PrivilegeAdmin && role != model.PrivilegeReadOnly {
			modes = command.user
		} else if role == model.PrivilegeReadOnly {
			modes = command.view
		}
		if modes&current == 0 {
			continue
		}
		if role == model.PrivilegeAdmin && s.loading {
			if command.name == "chat" || command.name == "do" ||
				command.name == "color" && s.mode == configMode ||
				command.name == "show" && (s.mode == projectMode || s.mode == tagMode || s.mode == userMode || s.mode == aclMode || s.mode == taskMode || s.mode == workTaskMode) {
				continue
			}
		}
		if role == model.PrivilegeAdmin && s.mode == workProjectMode && strings.EqualFold(s.name, "default") &&
			(command.name == "description" || command.name == "status" || command.name == "color" || command.name == "no" ||
				command.name == "owner" || command.name == "priority" || command.name == "due" || command.name == "url") {
			continue
		}
		available = append(available, command)
	}
	return available
}

func (s *Session) commandDescription(name string) string {
	command := commandByName(name)
	if command == nil {
		return ""
	}
	if name == "show" {
		switch s.mode {
		case projectMode:
			return "Show the current project"
		case workProjectMode:
			return "Show the current project or its tasks"
		case tagMode:
			return "Show the current tag"
		case userMode:
			return "Show the current user"
		case aclMode:
			return "Show the current access list"
		case taskMode, workTaskMode:
			return "Show the current task"
		}
	}
	if name == "color" && s.mode == configMode {
		return "Preview a shared temporary color"
	}
	if s.mode == projectMode || s.mode == workProjectMode {
		switch name {
		case "owner":
			return "Set the project owner"
		case "priority":
			return "Set the project priority"
		case "url":
			return "Set the project URL"
		}
	}
	if name == "task" && s.mode == workProjectMode {
		return workTaskDescription
	}
	if (s.mode == taskMode || s.mode == workTaskMode) && taskFieldDescriptions[name] != "" {
		return taskFieldDescriptions[name]
	}
	return command.description
}

func (s *Session) interactiveGrammar(name string) *commandGrammar {
	if s.loading {
		return nil
	}
	command := commandByName(name)
	if command == nil {
		return nil
	}
	for _, selection := range command.grammars {
		if selection.modes&(modeSet(1)<<s.mode) != 0 {
			return selection.grammar
		}
	}
	return command.grammar
}

func (g *commandGrammar) complete(s *Session, args []string) []Completion {
	if g.completeArgs != nil {
		if choices := g.completeArgs(s, args); choices != nil {
			return choices
		}
	}
	if len(args) == 0 || len(g.arguments) == 0 || len(args) > len(g.arguments) && !g.repeatLast {
		return nil
	}
	for i, word := range args[:len(args)-1] {
		index := min(i, len(g.arguments)-1)
		if accept := g.arguments[index].accept; accept != nil && !accept(word) {
			return nil
		}
	}
	if choices := g.arguments[min(len(args)-1, len(g.arguments)-1)].choices; choices != nil {
		return choices(s)
	}
	return nil
}
