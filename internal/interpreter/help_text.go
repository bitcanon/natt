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
	usageWrite          = "usage: write memory | write erase [example|full] | write theme flash:themes/<name>.theme"
	usageReload         = "usage: reload"
	usageName           = "usage: %s <name>"
	usageValue          = "usage: %s <value>"
	usageNoSetting      = "usage: no <setting>"
	usageNoResource     = "usage: no project|tag|user|access-list <name> | no infobar due"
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
	usageShowTaskStatus = "usage: show task status [all|pending|in-progress|completed|overdue|today|week|project <name>|tag <name>|mine [today|week]|user <name> [today|week]]"
	usageShowTask       = "usage: show task status [filter] | <id>"
	usageUseProject     = "usage: use project <name>"
	usageWorkTask       = "usage: task <id> | task add <title>"
	usageWorkTaskAdd    = "usage: task add <title>"
	usageWorkShowTask   = "usage: show task status [filter] | <id>"
	usageInfobar        = "usage: infobar top|bottom|due"
	usageDue            = "usage: due <YYYY-MM-DD>"
	usageCompletedDate  = "usage: completed-date <YYYY-MM-DD>"

	showHelp = "show version | status | project | task | tag | running-config | startup-config\n"
)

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
	{"mind", "Show Mind Management information"},
}

var configureChoices = []Completion{{"terminal", "Enter configuration mode"}}
var writeChoices = []Completion{{"memory", "Save the running configuration"}, {"erase", "Reset the configuration"}, {"theme", "Save and select a new theme"}}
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
var removeProjectFieldChoices = []Completion{
	{"description", "Remove the description"},
	{"color", "Remove the color"},
	{"owner", "Remove the project owner"},
	{"priority", "Reset priority to normal"},
	{"due", "Remove the due date"},
	{"url", "Remove the project URL"},
}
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
var projectPriorityChoices = []Completion{
	{"low", "Set the project priority to low"},
	{"normal", "Set the project priority to normal"},
	{"high", "Set the project priority to high"},
}
var taskStatusFilterChoices = []Completion{
	{"all", "Show all tasks"},
	{"pending", "Show pending tasks"},
	{"in-progress", "Show tasks in progress"},
	{"completed", "Show completed tasks"},
	{"overdue", "Show open tasks past their due date"},
	{"today", "Show open tasks due today"},
	{"week", "Show open tasks due in the next 7 days"},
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
