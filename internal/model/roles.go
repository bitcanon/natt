package model

// Color roles name semantic elements, which may appear in multiple views.
// New roles must be used by the renderer and included in every bundled theme
// and the Terminal-Colors-and-Themes wiki page (docs/wiki).
const (
	// Shell prompt, e.g. NATT(config-project)*#
	RolePromptHostname      = "prompt-hostname"
	RolePromptMode          = "prompt-mode"
	RolePromptSubmode       = "prompt-submode"
	RolePromptProjectName   = "prompt-project-name"
	RolePromptChatRecipient = "prompt-chat-recipient"
	RolePromptTaskLabel     = "prompt-task-label"
	RolePromptTaskID        = "prompt-task-id"
	RolePromptParentheses   = "prompt-parentheses"
	RolePromptSeparator     = "prompt-separator"
	RolePromptUnsaved       = "prompt-unsaved-marker"
	RolePromptSymbol        = "prompt-symbol"

	// Infobar (status line next to the prompt)
	RoleInfobarBorder      = "infobar-border"
	RoleInfobarUser        = "infobar-user"
	RoleInfobarConnection  = "infobar-connection"
	RoleInfobarPunctuation = "infobar-punctuation"
	RoleInfobarVisitor     = "infobar-collaborator-name"
	RoleInfobarVisitorTag  = "infobar-collaborator-session"
	RoleInfobarLockNotice  = "infobar-lock-notice"
	RoleInfobarViewNotice  = "infobar-viewer-notice"
	RoleInfobarTaskState   = "infobar-task-state"

	// Chat
	RoleChatTime       = "chat-time"
	RoleChatUser       = "chat-user"
	RoleChatSession    = "chat-session-label"
	RoleChatSeparator  = "chat-separator"
	RoleChatMessage    = "chat-message"
	RoleChatListTitle  = "chat-list-title"
	RoleChatListUser   = "chat-list-user"
	RoleChatListOrigin = "chat-list-session"
	RoleChatMuted      = "chat-muted-notice"

	// Command feedback
	RoleMessageSuccess = "message-success"
	RoleMessageInfo    = "message-info"
	RoleMessageWarning = "message-warning"
	RoleMessageError   = "message-error"

	// Interactive questions and entry prompts
	RoleConfirmQuestion = "confirm-question"
	RoleConfirmChoices  = "confirm-choices"
	RolePasswordPrompt  = "password-prompt"
	RoleNotesPrompt     = "notes-prompt"
	RolePagerPrompt     = "pager-prompt"

	// Context help (?) and completion
	RoleHelpCommand        = "help-command"
	RoleHelpDescription    = "help-description"
	RoleHelpUsage          = "help-usage"
	RoleHelpExecutableHint = "help-executable-hint"
	RoleCompletionChoice   = "completion-choice"
	RoleCompletionFlash    = "completion-flash-prefix"
	RoleCompletionDir      = "completion-flash-directory"
	RoleCompletionSlash    = "completion-flash-separator"
	RoleCompletionFile     = "completion-flash-file"

	// Tables
	RoleTableHeader     = "table-header"
	RoleTableSeparator  = "table-separator"
	RoleTableTotalLabel = "table-total-label"
	RoleTableTotalValue = "table-total-value"

	// show version/status and detail views
	RoleShowTitle         = "show-title"
	RoleShowFieldName     = "show-field-name"
	RoleShowFieldValue    = "show-field-value"
	RoleShowEmptyValue    = "show-empty-value"
	RoleShowClientUser    = "show-client-user"
	RoleShowClientAddress = "show-client-address"
	RoleShowClientCurrent = "show-client-current"

	// Projects, tags and tasks
	RoleProjectName         = "project-name"
	RoleProjectDescription  = "project-description"
	RoleProjectColor        = "project-color"
	RoleProjectOwner        = "project-owner"
	RoleProjectURL          = "project-url"
	RoleProjectProgressDone = "project-progress-done"
	RoleProjectProgressLeft = "project-progress-remaining"
	RoleProjectProgressText = "project-progress-text"
	RoleTagName             = "tag-name"
	RoleTagDescription      = "tag-description"
	RoleTaskID              = "task-id"
	RoleTaskTitle           = "task-title"
	RoleTaskProject         = "task-project"
	RoleTaskOwner           = "task-owner"
	RoleTaskAssignee        = "task-assignee"
	RoleTaskCompletedDate   = "task-completed-date"
	RoleTaskURL             = "task-url"
	RoleTaskTicketID        = "task-ticket-id"
	RoleTaskTags            = "task-tags"
	RoleTaskNoteNumber      = "task-note-number"
	RoleTaskNoteText        = "task-note-text"
	RoleStatusActive        = "status-active"
	RoleStatusArchived      = "status-archived"
	RoleStatusCompleted     = "status-completed"
	RoleStatusInProgress    = "status-in-progress"
	RoleStatusPending       = "status-pending"
	RolePriorityHigh        = "priority-high"
	RolePriorityNormal      = "priority-normal"
	RolePriorityLow         = "priority-low"
	RoleDueOverdue          = "due-overdue"
	RoleDueToday            = "due-today"
	RoleDueFuture           = "due-future"

	// show running-config, show startup-config and more
	RoleConfigHeader    = "config-header"
	RoleConfigSeparator = "config-separator"
	RoleConfigCommand   = "config-command"
	RoleConfigArgument  = "config-argument"
	RoleConfigString    = "config-string"
	RoleConfigNumber    = "config-number"

	// show logging
	RoleLogSummaryLabel = "log-summary-label"
	RoleLogSummaryValue = "log-summary-value"
	RoleLogBufferTitle  = "log-buffer-title"
	RoleLogTimestamp    = "log-timestamp"
	RoleLogFacility     = "log-facility"
	RoleLogSeverity     = "log-severity"
	RoleLogEvent        = "log-event"
	RoleLogMessage      = "log-message"

	// Flash directory listings
	RoleFileListingTitle = "file-listing-title"
	RoleFileIndex        = "file-index"
	RoleFileSize         = "file-size"
	RoleFileDate         = "file-date"
	RoleFileTime         = "file-time"
	RoleFileName         = "file-name"
	RoleDirectorySize    = "directory-size"
	RoleDirectoryName    = "directory-name"
	RoleFileTotalSize    = "file-total-size"
	RoleFileTotalLabel   = "file-total-label"
)

// Role describes one themable element.
type Role struct {
	Name        string
	Description string
}

// RoleGroup is a titled set of roles, in documentation order.
type RoleGroup struct {
	Title string
	Roles []Role
}

var roleGroups = []RoleGroup{
	{"Prompt", []Role{
		{RolePromptHostname, "Hostname at the start of the prompt"},
		{RolePromptMode, "Mode name in parentheses: config, project or chat"},
		{RolePromptSubmode, "Configuration submode in parentheses: project, tag, task or user"},
		{RolePromptProjectName, "Project name in a project-mode prompt"},
		{RolePromptChatRecipient, "Chat partner in a chat prompt"},
		{RolePromptTaskLabel, "The word task in a project task prompt"},
		{RolePromptTaskID, "Task number in a project task prompt"},
		{RolePromptParentheses, "Parentheses around the mode"},
		{RolePromptSeparator, "Dash between parts of the mode"},
		{RolePromptUnsaved, "The * shown when the configuration has unsaved changes"},
		{RolePromptSymbol, "The # at the end of the prompt"},
	}},
	{"Infobar", []Role{
		{RoleInfobarBorder, "Box-drawing border before the infobar text"},
		{RoleInfobarUser, "Signed-in user name"},
		{RoleInfobarConnection, "Connection type: local or SSH"},
		{RoleInfobarPunctuation, "Parentheses, commas and dashes"},
		{RoleInfobarVisitor, "Collaborator name"},
		{RoleInfobarVisitorTag, "Collaborator session label"},
		{RoleInfobarLockNotice, "The text locked by"},
		{RoleInfobarViewNotice, "The text with or viewed by"},
		{RoleInfobarTaskState, "Task state: read-only, reopen to edit, editing or no longer available"},
	}},
	{"Chat", []Role{
		{RoleChatTime, "Time of a received message"},
		{RoleChatUser, "Sender of a received message"},
		{RoleChatSession, "Session label next to the sender"},
		{RoleChatSeparator, "The # after the sender"},
		{RoleChatMessage, "Body of a received message"},
		{RoleChatListTitle, "Title of the online session list"},
		{RoleChatListUser, "User name in the online session list"},
		{RoleChatListOrigin, "Session label in the online session list"},
		{RoleChatMuted, "Error shown when the recipient has muted you"},
	}},
	{"Command feedback", []Role{
		{RoleMessageSuccess, "Confirmation that a command succeeded"},
		{RoleMessageInfo, "Neutral information about a command result"},
		{RoleMessageWarning, "Warning that needs attention but is not a failure"},
		{RoleMessageError, "Error message, including the leading %"},
	}},
	{"Questions and entry prompts", []Role{
		{RoleConfirmQuestion, "Question text of a confirmation prompt"},
		{RoleConfirmChoices, "The [y/N] part of a confirmation prompt"},
		{RolePasswordPrompt, "Password and Confirm password prompts"},
		{RoleNotesPrompt, "The > prompt of the notes editor"},
		{RolePagerPrompt, "The --More-- pager prompt"},
	}},
	{"Help and completion", []Role{
		{RoleHelpCommand, "Command or argument name in ? help"},
		{RoleHelpDescription, "Description in ? help"},
		{RoleHelpUsage, "Usage line in ? help"},
		{RoleHelpExecutableHint, "The <cr> hint in ? help"},
		{RoleCompletionChoice, "Choices listed by Tab completion"},
		{RoleCompletionFlash, "The flash: prefix in completion"},
		{RoleCompletionDir, "Directory in a flash path in completion"},
		{RoleCompletionSlash, "Slash in a flash path in completion"},
		{RoleCompletionFile, "File in a flash path in completion"},
	}},
	{"Tables", []Role{
		{RoleTableHeader, "Column headings"},
		{RoleTableSeparator, "Line under the column headings"},
		{RoleTableTotalLabel, "The Total: label and unit under a table"},
		{RoleTableTotalValue, "The count under a table"},
	}},
	{"Show output", []Role{
		{RoleShowTitle, "Title line of show version"},
		{RoleShowFieldName, "Field name in show version, status and detail views"},
		{RoleShowFieldValue, "Field value in show version, status and detail views"},
		{RoleShowEmptyValue, "The - shown for an empty value"},
		{RoleShowClientUser, "SSH client user in show version"},
		{RoleShowClientAddress, "SSH client address in show version"},
		{RoleShowClientCurrent, "The (current) marker in show version"},
	}},
	{"Projects, tags and tasks", []Role{
		{RoleProjectName, "Project name"},
		{RoleProjectDescription, "Project description"},
		{RoleProjectColor, "Project color value"},
		{RoleProjectOwner, "Project owner"},
		{RoleProjectURL, "Project URL"},
		{RoleProjectProgressDone, "Completed portion of a project progress bar"},
		{RoleProjectProgressLeft, "Remaining portion of a project progress bar"},
		{RoleProjectProgressText, "Project progress summary"},
		{RoleTagName, "Tag name"},
		{RoleTagDescription, "Tag description"},
		{RoleTaskID, "Task number"},
		{RoleTaskTitle, "Task title"},
		{RoleTaskProject, "Project of a task"},
		{RoleTaskOwner, "Task owner"},
		{RoleTaskAssignee, "Task assignee"},
		{RoleTaskCompletedDate, "Task completion date"},
		{RoleTaskURL, "Task URL"},
		{RoleTaskTicketID, "Task ticket ID"},
		{RoleTaskTags, "Tags of a task"},
		{RoleTaskNoteNumber, "Number of a task note"},
		{RoleTaskNoteText, "Text of a task note"},
		{RoleStatusActive, "Active status"},
		{RoleStatusArchived, "Archived status"},
		{RoleStatusCompleted, "Completed status"},
		{RoleStatusInProgress, "In-progress status"},
		{RoleStatusPending, "Pending status"},
		{RolePriorityHigh, "High priority"},
		{RolePriorityNormal, "Normal priority"},
		{RolePriorityLow, "Low priority"},
		{RoleDueOverdue, "Overdue date, or completed after the due date"},
		{RoleDueToday, "Date due today"},
		{RoleDueFuture, "Future date, or completed on time"},
	}},
	{"Configuration display", []Role{
		{RoleConfigHeader, "Building configuration... and size line labels"},
		{RoleConfigSeparator, "The ! separator line"},
		{RoleConfigCommand, "Command words, including no"},
		{RoleConfigArgument, "Unquoted arguments"},
		{RoleConfigString, "Quoted string arguments"},
		{RoleConfigNumber, "Numbers, version, byte count and access-list sequence numbers"},
	}},
	{"Logging", []Role{
		{RoleLogSummaryLabel, "Labels of the logging summary"},
		{RoleLogSummaryValue, "Values of the logging summary"},
		{RoleLogBufferTitle, "Log Buffer title line"},
		{RoleLogTimestamp, "Timestamp of a log line"},
		{RoleLogFacility, "Facility of a log line"},
		{RoleLogSeverity, "Severity number of a log line"},
		{RoleLogEvent, "Event name of a log line"},
		{RoleLogMessage, "Message text of a log line"},
	}},
	{"Flash listings", []Role{
		{RoleFileListingTitle, "The Directory of line"},
		{RoleFileIndex, "Entry number"},
		{RoleFileSize, "File size"},
		{RoleFileDate, "Modification date"},
		{RoleFileTime, "Modification time and time zone"},
		{RoleFileName, "File name"},
		{RoleDirectorySize, "The <DIR> marker"},
		{RoleDirectoryName, "Directory name"},
		{RoleFileTotalSize, "Total size of listed files"},
		{RoleFileTotalLabel, "The bytes used by listed files text"},
	}},
}

// RoleGroups returns the role catalog in documentation order.
func RoleGroups() []RoleGroup {
	groups := make([]RoleGroup, len(roleGroups))
	for i, group := range roleGroups {
		groups[i] = RoleGroup{Title: group.Title, Roles: append([]Role(nil), group.Roles...)}
	}
	return groups
}

// ColorRoles returns every role name in documentation order.
func ColorRoles() []string {
	var names []string
	for _, group := range roleGroups {
		for _, role := range group.Roles {
			names = append(names, role.Name)
		}
	}
	return names
}
