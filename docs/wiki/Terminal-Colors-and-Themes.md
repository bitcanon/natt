# Terminal colors

By default, NATT uses no colors. Select a theme to color prompts, help,
tables, and messages in local and SSH sessions:

```text
NATT# configure terminal
NATT(config)# theme flash:themes/natt.theme
NATT(config)*# end
NATT*# write memory
```

The bundled `natt`, `mandalorian`, `aurora`, `professional`, `dracula`, `nord`,
and `gruvbox` themes are embedded in the executable. At startup, missing
theme files are copied to `flash:themes/`; existing files are never overwritten.
Use `theme ?` for available files, `dir flash:themes/` to list them, and
`more flash:themes/natt.theme` to read one. `no theme` restores colorless output.
For the metallic blue-and-red Mandalorian palette with bright task IDs, select
`theme flash:themes/mandalorian.theme` on a black or dark terminal background.
For luminous teal and violet with gold task IDs, select
`theme flash:themes/aurora.theme` on a black or dark terminal background.
For a crisp blue-and-steel palette with bright gold IDs, select
`theme flash:themes/professional.theme` on a black or dark terminal background.
Running-config contains only the selected `theme flash:themes/...` line.
Roles missing from a theme stay uncolored.

For example, preview independent listing colors in configuration mode:

```text
color file-size yellow
color file-date cyan
color file-time white
color file-name green
color directory-name blue
```

You can edit or add `.theme` files directly in the underlying flash directory
(`~/.config/natt/flash/themes/` by default on Linux). Theme files contain
`color <role> <value>` declarations, for example:

```text
color prompt-hostname #569cd6
color prompt-mode #4ec9b0
color status-completed #6a9955
color priority-high bright-red
```

Values can be `#RRGGBB`, a basic color (`black`, `red`, `green`, `yellow`,
`blue`, `magenta`, `cyan`, `white`), or a `bright-` variant. Supported roles:

In running- and startup-config displays, project, tag, and task values use
their resource, status, priority, and due-date roles; user names use
`show-client-user`. Other configuration tokens, and files displayed with
`more`, use the generic configuration roles.

<!-- roles:start -->
**Prompt**

- `prompt-hostname`: Hostname at the start of the prompt
- `prompt-mode`: Mode name in parentheses: config, project or chat
- `prompt-submode`: Configuration submode in parentheses: project, tag, task or user
- `prompt-project-name`: Project name in a project-mode prompt
- `prompt-chat-recipient`: Chat partner in a chat prompt
- `prompt-task-label`: The word task in a project task prompt
- `prompt-task-id`: Task number in a project task prompt
- `prompt-parentheses`: Parentheses around the mode
- `prompt-separator`: Dash between parts of the mode
- `prompt-unsaved-marker`: The * shown when the configuration has unsaved changes
- `prompt-symbol`: The # at the end of the prompt

**Infobar**

- `infobar-border`: Box-drawing border before the infobar text
- `infobar-user`: Signed-in user name
- `infobar-connection`: Connection type: local or SSH
- `infobar-punctuation`: Parentheses, commas and dashes
- `infobar-collaborator-name`: Collaborator name
- `infobar-collaborator-session`: Collaborator session label
- `infobar-lock-notice`: The text locked by
- `infobar-viewer-notice`: The text with or viewed by
- `infobar-task-state`: Task state: read-only, reopen to edit, editing or no longer available

**Chat**

- `chat-time`: Time of a received message
- `chat-user`: Sender of a received message
- `chat-session-label`: Session label next to the sender
- `chat-separator`: The # after the sender
- `chat-message`: Body of a received message
- `chat-list-title`: Title of the online session list
- `chat-list-user`: User name in the online session list
- `chat-list-session`: Session label in the online session list
- `chat-muted-notice`: Error shown when the recipient has muted you

**Command feedback**

- `message-success`: Confirmation that a command succeeded
- `message-info`: Neutral information about a command result
- `message-warning`: Warning that needs attention but is not a failure
- `message-error`: Error message, including the leading %

**Questions and entry prompts**

- `confirm-question`: Question text of a confirmation prompt
- `confirm-choices`: The [y/N] part of a confirmation prompt
- `password-prompt`: Password and Confirm password prompts
- `notes-prompt`: The > prompt of the notes editor
- `pager-prompt`: The --More-- pager prompt

**Help and completion**

- `help-command`: Command or argument name in ? help
- `help-description`: Description in ? help
- `help-usage`: Usage line in ? help
- `help-executable-hint`: The <cr> hint in ? help
- `completion-choice`: Choices listed by Tab completion
- `completion-flash-prefix`: The flash: prefix in completion
- `completion-flash-directory`: Directory in a flash path in completion
- `completion-flash-separator`: Slash in a flash path in completion
- `completion-flash-file`: File in a flash path in completion

**Tables**

- `table-header`: Column headings
- `table-separator`: Line under the column headings
- `table-total-label`: The Total: label and unit under a table
- `table-total-value`: The count under a table

**Show output**

- `show-title`: Title line of show version
- `show-field-name`: Field name in show version, status and detail views
- `show-field-value`: Field value in show version, status and detail views
- `show-empty-value`: The - shown for an empty value
- `show-client-user`: SSH client user in show version
- `show-client-address`: SSH client address in show version
- `show-client-current`: The (current) marker in show version

**Projects, tags and tasks**

- `project-name`: Project name
- `project-description`: Project description
- `project-color`: Project color value
- `project-owner`: Project owner
- `project-url`: Project URL
- `project-progress-done`: Completed portion of a project progress bar
- `project-progress-remaining`: Remaining portion of a project progress bar
- `project-progress-text`: Project progress summary
- `tag-name`: Tag name
- `tag-description`: Tag description
- `task-id`: Task number
- `task-title`: Task title
- `task-project`: Project of a task
- `task-owner`: Task owner
- `task-assignee`: Task assignee
- `task-completed-date`: Task completion date
- `task-url`: Task URL
- `task-ticket-id`: Task ticket ID
- `task-tags`: Tags of a task
- `task-note-number`: Number of a task note
- `task-note-text`: Text of a task note
- `status-active`: Active status
- `status-archived`: Archived status
- `status-completed`: Completed status
- `status-in-progress`: In-progress status
- `status-pending`: Pending status
- `priority-high`: High priority
- `priority-normal`: Normal priority
- `priority-low`: Low priority
- `due-overdue`: Overdue date, or completed after the due date
- `due-today`: Date due today
- `due-future`: Future date, or completed on time

**Configuration display**

- `config-header`: Building configuration... and size line labels
- `config-separator`: The ! separator line
- `config-command`: Command words, including no
- `config-argument`: Unquoted arguments
- `config-string`: Quoted string arguments
- `config-number`: Numbers, version, byte count and access-list sequence numbers

**Logging**

- `log-summary-label`: Labels of the logging summary
- `log-summary-value`: Values of the logging summary
- `log-buffer-title`: Log Buffer title line
- `log-timestamp`: Timestamp of a log line
- `log-facility`: Facility of a log line
- `log-severity`: Severity number of a log line
- `log-event`: Event name of a log line
- `log-message`: Message text of a log line

**Flash listings**

- `file-listing-title`: The Directory of line
- `file-index`: Entry number
- `file-size`: File size
- `file-date`: Modification date
- `file-time`: Modification time and time zone
- `file-name`: File name
- `directory-size`: The <DIR> marker
- `directory-name`: Directory name
- `file-total-size`: Total size of listed files
- `file-total-label`: The bytes used by listed files text
<!-- roles:end -->

Bundled themes define every role. Theme files that use role names from earlier
versions (`prompt`, `prompt-context`, `prompt-dirty`, `prompt-shared`,
`keyword`, `heading`, `label`, `error`, `success`) are rejected as unknown;
rename those lines to the roles above, or delete the file so the bundled one is
copied again at startup. Whenever NATT gains a new element, a new role is added
to this list and to every bundled theme.

Due-date roles use the server's local calendar day (or the local machine's in
`natt shell`). Completed tasks use `due-future` when completed on or before
their due date and `due-overdue` when completed afterward. Completed tasks
without a recorded completion date have no due-date color.

Reselect the theme or restart NATT after editing a file. Selecting an invalid
or missing theme interactively fails without changing the current theme. At
startup, NATT reports the error and uses colorless output for an unavailable
global theme, or the shared theme for an unavailable personal theme. The saved
selection is left unchanged, so restoring the file makes it available again on
restart. Theme-seeding errors are also reported without preventing startup.
Legacy global `color` commands and named `theme` settings in startup-config are
no longer supported; remove them and select a theme file instead. Project
`color` fields remain separate.

To preview changes without editing a file, use global configuration mode:

```text
NATT# configure terminal
NATT(config)# theme flash:themes/nord.theme
NATT(config)# color status-active #8fbcaa
NATT(config)# end
NATT# write theme flash:themes/my-theme.theme
NATT# write memory
```

Previews are shared by all sessions, are not part of the running or startup
configuration, and clear when any interactive session disconnects, a theme is
selected or reselected, or `no color` is used. `no color <role>` clears just
that role. `write theme` saves the current effective colors as a new theme file
and selects it, clearing the previews; it never overwrites an existing file.
Use `write memory` separately to persist the selection. An empty palette cannot
be saved as a theme.

The embedded palette source files are in [themes/](themes/), including
[Aurora](themes/aurora.txt),
[Professional](themes/professional.txt),
[Dracula](themes/dracula.txt) ([palette](https://draculatheme.com/contribute)),
and [Nord](themes/nord.txt) ([palette](https://www.nordtheme.com/docs/colors-and-palettes/)).
They set NATT's colors, not the terminal background, and work best on a dark
background. Add `.theme` files there before building to bundle more themes;
if a `.theme` and a `.txt` share a name, the `.theme` is used. Their `conf t`,
`color enable`, and `end` wrappers are accepted as theme-file markers; theme
files are parsed as data, not executed.

The local shell also respects a nonempty `NO_COLOR` environment variable.
SSH color support is detected from the client's terminal type. Configuration
displays and stored files remain plain text.


