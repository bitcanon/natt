package interpreter

const (
	UsageVersionFlag = "usage: natt --version"
	UsageHelpFlag    = "usage: natt --help"
	UsageShell       = "usage: natt shell"
	UsageCompletion  = "usage: natt completion [bash|zsh|fish|powershell|install]"
	CompletionInfo   = "Supported completions: bash, zsh, fish, powershell; use install for Bash.\n"
	ExecutableHint   = "<cr>"

	usageConfigure     = "usage: configure terminal"
	usageExit          = "usage: exit"
	usageEnd           = "usage: end"
	usageVersion       = "usage: version"
	usageHelp          = "usage: help"
	usageWrite         = "usage: write memory"
	usageReload        = "usage: reload"
	usageName          = "usage: %s <name>"
	usageValue         = "usage: %s <value>"
	usageNoSetting     = "usage: no <setting>"
	usageNoResource    = "usage: no project|tag|user <name>"
	usageShowProject   = "usage: show project <name>"
	usageShowTag       = "usage: show tag <name>|brief"
	usageShowProjects  = "usage: show projects [active|completed|archived]"
	usageShowTags      = "usage: show tag brief"
	usageTask          = "usage: task <id> | task new <title>"
	usageTaskNew       = "usage: task new <title>"
	usageTaskTags      = "usage: tag <name> [<name>...]"
	usageNoTask        = "usage: no task <id>"
	usageNoTaskField   = "usage: no project | tag <name> | priority | due | notes"
	usageRenameProject = "usage: rename project <old-name> <new-name>"
	usageShowTasks     = "usage: show tasks [all|pending|in-progress|completed|project <name>|tag <name>]"
	usageShowTask      = "usage: show task <id>"
	usageWorkProject   = "usage: work project <name>"
	usageWorkTask      = "usage: task <id>"
	usageWorkShowTask  = "usage: show task <id> | brief [all|pending|in-progress|completed]"
	usageDue           = "usage: due <YYYY-MM-DD>"

	showHelp        = "show version | status | projects | project | tag | tasks | task | running-config | startup-config\n"
	execHelp        = "show [version|status|projects|project|tag|tasks|task|running-config|startup-config]\nconfigure terminal\nwork project <name>\nwrite memory\nreload\nversion\nhelp\nexit\n"
	configHelp      = "project <name>\ntag <name>\ntask new <title>\ntask <id>\nuser <name>\nhostname <name>\nno project <name>\nno tag <name>\nno task <id>\nno user <name>\nrename project <old-name> <new-name>\nexit\nend\n"
	projectHelp     = "description <text>\nstatus <active|completed|archived>\ncolor <color>\nno description\nno color\nexit\nend\n"
	tagHelp         = "description <text>\nno description\nexit\nend\n"
	userHelp        = "privilege <admin|read-only>\npassword\npassword encrypted <hash>\nssh-key <public-key>\nno password\nno ssh-key <public-key>\nexit\nend\n"
	taskHelp        = "title <text>\nproject <name>\ntag <name> [<name>...]\nstatus <pending|in-progress|completed>\npriority <low|normal|high>\ndue <YYYY-MM-DD>\nnotes <text>\nno project\nno tag <name>\nno priority\nno due\nno notes\nexit\nend\n"
	workProjectHelp = "show task brief [all|pending|in-progress|completed]\nshow task <id>\ntask <id>\ndescription <text>\nstatus <active|completed|archived>\ncolor <color>\nno description\nno color\nexit\nend\n"
	workDefaultHelp = "show task brief [all|pending|in-progress|completed]\nshow task <id>\ntask <id>\nexit\nend\n"
)

var keywordDescriptions = map[string]string{
	"show":        "Show application information",
	"exit":        "Leave the current mode",
	"end":         "Return to privileged mode",
	"help":        "Show commands for the current mode",
	"configure":   "Enter configuration mode",
	"work":        "Enter project work mode",
	"write":       "Save the configuration",
	"reload":      "Reload the startup configuration",
	"version":     "Show the application version",
	"quit":        "Exit the interactive shell",
	"project":     "Create or edit a project",
	"tag":         "Create or edit a tag",
	"hostname":    "Set the hostname",
	"no":          "Remove a configuration setting",
	"description": "Set the description",
	"status":      "Set the project status",
	"color":       "Set the project color",
	"task":        "Create or edit a task",
	"rename":      "Rename a project",
	"user":        "Create or edit a user",
	"privilege":   "Set the user's privilege",
	"password":    "Set the user's password",
	"ssh-key":     "Add an SSH public key",
	"title":       "Set the task title",
	"priority":    "Set the task priority",
	"due":         "Set the due date",
	"notes":       "Set the task notes",
}

var taskFieldDescriptions = map[string]string{
	"project": "Assign the task to a project",
	"tag":     "Add tags to the task",
	"status":  "Set the task status",
}

var showChoices = []Completion{
	{"version", "Show the application version"},
	{"status", "Show configuration status"},
	{"projects", "Show projects"},
	{"project", "Show project details"},
	{"tag", "Show tags or tag details"},
	{"tasks", "Show tasks"},
	{"task", "Show a task"},
	{"running-config", "Show the running configuration"},
	{"startup-config", "Show the startup configuration"},
}

var configureChoices = []Completion{{"terminal", "Enter configuration mode"}}
var writeChoices = []Completion{{"memory", "Save the running configuration"}}
var projectStatusChoices = []Completion{
	{"active", "Set the project status to active"},
	{"completed", "Set the project status to completed"},
	{"archived", "Set the project status to archived"},
}
var removeResourceChoices = []Completion{{"project", "Delete a project"}, {"tag", "Delete a tag"}, {"task", "Delete a task"}, {"user", "Delete a user"}}
var removeProjectFieldChoices = []Completion{{"description", "Remove the description"}, {"color", "Remove the color"}}
var removeTagFieldChoices = []Completion{{"description", "Remove the description"}}
var showProjectStatusChoices = []Completion{
	{"active", "show active projects"},
	{"completed", "show completed projects"},
	{"archived", "show archived projects"},
}
var editResourceDescriptions = map[string]string{"project": "Edit this project", "tag": "Edit this tag", "user": "Edit this user"}
var deleteResourceDescriptions = map[string]string{"project": "Delete this project", "tag": "Delete this tag", "user": "Delete this user"}
var showResourceDescriptions = map[string]string{"project": "Show project details", "tag": "Show tag details"}
var showTagBriefDescription = "Show tags"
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
var taskFilterChoices = []Completion{
	{"all", "Show all tasks"},
	{"pending", "Show pending tasks"},
	{"in-progress", "Show tasks in progress"},
	{"completed", "Show completed tasks"},
	{"project", "Filter tasks by project"},
	{"tag", "Filter tasks by tag"},
}
var taskNewChoice = Completion{"new", "Create a task"}
var taskEditDescription = "Edit this task"
var taskShowDescription = "Show task details"
var workTaskDescription = "Edit a task in this project"
var workProjectChoice = Completion{"project", "Select a project to work on"}
var workProjectDescription = "Work on this project"
var workDefaultDescription = "Work on unassigned tasks"
var workShowTaskChoice = Completion{"task", "Show tasks in this project"}
var workShowBriefChoice = Completion{"brief", "Show the project task list"}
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
	{"notes", "Remove the notes"},
}
var taskRemoveTagDescription = "Remove this tag"
var renameProjectChoice = Completion{"project", "Rename a project"}

// Help describes commands in the current mode.
func (s *Session) Help() string {
	if s.readOnly() {
		return "show [version|status|projects|project|tag|tasks|task|running-config|startup-config]\nversion\nhelp\nexit\n"
	}
	switch s.mode {
	case configMode:
		return configHelp
	case projectMode:
		return projectHelp
	case tagMode:
		return tagHelp
	case userMode:
		return userHelp
	case taskMode, workTaskMode:
		return taskHelp
	case workProjectMode:
		if s.name == "default" {
			return workDefaultHelp
		}
		return workProjectHelp
	default:
		return execHelp
	}
}
