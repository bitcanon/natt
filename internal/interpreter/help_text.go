package interpreter

const (
	UsageVersionFlag = "usage: natt --version"
	UsageHelpFlag    = "usage: natt --help"
	UsageShell       = "usage: natt shell"
	UsageCompletion  = "usage: natt completion [bash|zsh|fish|powershell|install]"
	CompletionInfo   = "Supported completions: bash, zsh, fish, powershell; use install for Bash.\n"
	ExecutableHint   = "<cr>"

	usageConfigure      = "usage: configure terminal"
	usageChat           = "usage: chat users | chat <user> [<message>] | chat mute|unmute <user>"
	usageExit           = "usage: exit"
	usageEnd            = "usage: end"
	usageWrite          = "usage: write memory | write theme flash:themes/<name>.theme"
	usageReload         = "usage: reload"
	usageName           = "usage: %s <name>"
	usageValue          = "usage: %s <value>"
	usageNoSetting      = "usage: no <setting>"
	usageNoResource     = "usage: no project|tag|user|access-list <name>"
	usageShowProject    = "usage: show project status [active|completed|archived] | <name>"
	usageShowTag        = "usage: show tag summary | <name>"
	usageShowTagSummary = "usage: show tag summary"
	usageTask           = "usage: task <id> | task new <title>"
	usageTaskNew        = "usage: task new <title>"
	usageTaskTags       = "usage: tag <name> [<name>...]"
	usageNoTask         = "usage: no task <id>"
	usageNoTaskField    = "usage: no project | tag <name> | priority | due | url | ticket-id | notes [<line>] | assign"
	usageNotes          = "usage: notes edit | notes <text> | notes <line> <text>"
	usageRenameProject  = "usage: rename project <old-name> <new-name>"
	usageShowTaskStatus = "usage: show task status [all|pending|in-progress|completed|project <name>|tag <name>|mine|user <name>]"
	usageShowTask       = "usage: show task status [filter] | <id>"
	usageUseProject     = "usage: use project <name>"
	usageWorkTask       = "usage: task <id> | task add <title>"
	usageWorkTaskAdd    = "usage: task add <title>"
	usageWorkShowTask   = "usage: show task status [filter] | <id>"
	usageDue            = "usage: due <YYYY-MM-DD>"
	usageCompletedDate  = "usage: completed-date <YYYY-MM-DD>"

	showHelp = "show version | status | project | task | tag | running-config | startup-config\n"
)

var keywordDescriptions = map[string]string{
	"show":           "Show application information",
	"chat":           "Chat with users, list sessions, or manage mutes",
	"do":             "Run a privileged show command",
	"exit":           "Leave the current mode",
	"end":            "Return to privileged mode",
	"configure":      "Enter configuration mode",
	"use":            "Select a project context",
	"write":          "Save the configuration",
	"reload":         "Reload the startup configuration",
	"quit":           "Exit the interactive shell",
	"copy":           "Copy a configuration",
	"dir":            "List files in flash",
	"delete":         "Delete a file from flash",
	"more":           "Display a file from flash",
	"project":        "Create or edit a project",
	"tag":            "Create or edit a tag",
	"hostname":       "Set the hostname",
	"no":             "Remove a configuration setting",
	"description":    "Set the description",
	"status":         "Set the project status",
	"color":          "Set the project color",
	"theme":          "Select a theme file from flash",
	"infobar":        "Set the personal infobar position",
	"task":           "Create or edit a task",
	"rename":         "Rename a project",
	"user":           "Create or edit a user",
	"access-list":    "Create or edit a project access list",
	"access-group":   "Apply an access list to the user",
	"remark":         "Set the access list remark",
	"permit":         "Permit access to a project",
	"deny":           "Deny access to a project",
	"privilege":      "Set the user's privilege",
	"password":       "Set the user's password",
	"ssh-key":        "Add an SSH public key",
	"ssh":            "Configure the SSH server",
	"logging":        "Configure event logging",
	"title":          "Set the task title",
	"priority":       "Set the task priority",
	"due":            "Set the due date",
	"completed-date": "Set the completion date",
	"url":            "Set the task URL",
	"ticket-id":      "Set the ticket ID",
	"notes":          "Set the task notes",
	"assign":         "Assign the task to a user",
	"owner":          "Set the task owner",
}

var taskFieldDescriptions = map[string]string{
	"project": "Assign the task to a project",
	"tag":     "Add tags to the task",
	"status":  "Set the task status",
}

var showChoices = []Completion{
	{"version", "Show the application version"},
	{"status", "Show configuration status"},
	{"project", "Show project status or details"},
	{"task", "Show task status or details"},
	{"tag", "Show tag summary or details"},
	{"running-config", "Show the running configuration"},
	{"startup-config", "Show the startup configuration"},
}

var configureChoices = []Completion{{"terminal", "Enter configuration mode"}}
var writeChoices = []Completion{{"memory", "Save the running configuration"}, {"theme", "Save and select a new theme"}}
var flashChoice = Completion{"flash:", "Configuration storage"}
var copySourceChoices = []Completion{{"running-config", "Running configuration"}, flashChoice}
var copyDestinationChoices = []Completion{{"startup-config", "Startup configuration"}, flashChoice}
var copyRestoreChoices = []Completion{{"startup-config", "Startup configuration"}, {"running-config", "Running configuration"}, flashChoice}
var projectStatusChoices = []Completion{
	{"active", "Set the project status to active"},
	{"completed", "Set the project status to completed"},
	{"archived", "Set the project status to archived"},
}
var removeResourceChoices = []Completion{{"project", "Delete a project"}, {"tag", "Delete a tag"}, {"task", "Delete a task"}, {"access-list", "Delete an access list"}, {"user", "Delete a user"}}
var removeProjectFieldChoices = []Completion{{"description", "Remove the description"}, {"color", "Remove the color"}}
var removeTagFieldChoices = []Completion{{"description", "Remove the description"}}
var projectStatusFilterChoices = []Completion{
	{"active", "show active projects"},
	{"completed", "show completed projects"},
	{"archived", "show archived projects"},
}
var editResourceDescriptions = map[string]string{"tag": "Edit this tag", "user": "Edit this user"}
var deleteResourceDescriptions = map[string]string{"project": "Delete this project", "tag": "Delete this tag", "user": "Delete this user"}
var showResourceDescriptions = map[string]string{"project": "Show project details", "tag": "Show tag details"}
var showTagSummaryChoice = Completion{"summary", "Show all tags"}
var taskStatusChoices = []Completion{
	{"pending", "Set the task status to pending"},
	{"in-progress", "Set the task status to in progress"},
	{"completed", "Set the task status to completed"},
}
var taskPriorityChoices = []Completion{
	{"low", "Set the task priority to low"},
	{"normal", "Set the task priority to normal"},
	{"high", "Set the task priority to high"},
}
var taskStatusFilterChoices = []Completion{
	{"all", "Show all tasks"},
	{"pending", "Show pending tasks"},
	{"in-progress", "Show tasks in progress"},
	{"completed", "Show completed tasks"},
	{"project", "Filter tasks by project"},
	{"tag", "Filter tasks by tag"},
	{"mine", "Show tasks you own or are assigned"},
	{"user", "Filter tasks by owner or assignee"},
}
var taskNewChoice = Completion{"new", "Create a task"}
var taskAddChoice = Completion{"add", "Create a task in this project"}
var taskEditDescription = "Edit this task"
var taskShowDescription = "Show task details"
var workTaskDescription = "Create or edit a task in this project"
var useProjectChoice = Completion{"project", "Select a project context"}
var workProjectDescription = "Work on this project"
var workDefaultDescription = "Work on unassigned tasks"
var workShowTaskChoice = Completion{"task", "Show task status or details in this project"}
var taskDeleteDescription = "Delete this task"
var taskProjectDescription = "Assign this project"
var taskTagDescription = "Add this tag"
var taskFilterProjectDescription = "Filter by this project"
var taskFilterTagDescription = "Filter by this tag"
var taskDefaultProjectDescription = "Use the default project"
var renameProjectDescription = "Rename this project"
var taskRemoveChoices = []Completion{
	{"project", "Use the default project"},
	{"tag", "Remove a tag from the task"},
	{"priority", "Reset the task priority"},
	{"due", "Remove the due date"},
	{"url", "Remove the task URL"},
	{"ticket-id", "Remove the ticket ID"},
	{"notes", "Remove all notes or one note line"},
	{"assign", "Unassign the task"},
}
var taskRemoveTagDescription = "Remove this tag"
var renameProjectChoice = Completion{"project", "Rename a project"}
