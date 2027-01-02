# natt

Not Another Task Tool is a Cisco-inspired interactive configuration shell.

## Install as a systemd service

On a Linux server with systemd, Bash, curl, and tar (no Git or Go required):

```sh
curl -fSL https://raw.githubusercontent.com/bitcanon/natt/main/script/install.sh -o install.sh
sudo bash install.sh              # Download latest release and install
sudo bash install.sh              # Re-run to update and restart
```

The installer selects the latest release from
<https://github.com/bitcanon/natt/releases> for Linux amd64, 386, or arm64.
The script installs `/usr/local/bin/natt`, runs the service as the `natt`
user with state in `/var/lib/natt`, sets the admin password, then enables and
starts the service. The password comes from `ADMIN_PASSWORD`, a prompt, or is
generated and printed when there is no terminal. Use `--listen ADDR` to change
the address and `--uninstall` to remove it. `natt set-password [user]` sets a
local user's password from standard input and saves it.

## Build and run

Requires Go 1.26 or later.

```sh
go build -o natt .
./natt                    # Show available modes
./natt help
./natt todo.conf-t.se     # Connect to the SSH server (default port 2222)
./natt shell              # Local interactive prompt
./natt serve              # SSH server
```

Use `user@host` to select a remote account explicitly; otherwise NATT uses the
current OS username. `-l <username>` overrides the username in `user@host`.
The port and identity can be set with `--port` and `-i, --identity`.

A clean installation starts with example projects and tasks, the `natt` theme,
and an `admin` account with the initial password `natt`. Before starting the
SSH server, change and save that password using the local console:

```text
NATT# configure terminal
NATT(config)# user admin
NATT(config-user)# password
Password: <enter a new password>
Confirm password: <repeat it>
NATT(config-user)*# end
NATT*# write memory
```

If the default admin password is active while the server is running, blocked
SSH attempts are recorded as error-level `SEC_LOGIN` events. Logging settings
still control whether those events are retained. The infobar also warns when
the default password must be changed or the change must be saved.

The interactive prompt has a live status line, for example:

```text
NATT(project-homelab)#
╰─ admin (SSH) - with anna (SSH-02)
```

Other command examples below omit the status line for brevity. A local shell
shows the local account name and `(local)` instead. The infobar appears below
the prompt by default. Users with configuration access can use
`configure terminal` followed by `infobar top` or
`infobar bottom` to set their own position, then
`end` and `write memory` to save it (saving requires administrator privileges).
SSH users have individual preferences; the local console has its own separate
preference.

## Scripting

`natt -c <command>` runs commands on the local instance without a prompt; add
a host to run them on the SSH server. `-c` can be repeated, and a value may
contain several lines. All commands share one session, so modes and
`use project` carry over:

```sh
natt -c "show task status all"
natt -c "use project homelab" -c "show task status" --json
natt -c "conf t" -c "project demo" -c "description Scripted" -c end
natt alice@todo.conf-t.se -c "show task status"
natt alice@todo.conf-t.se -c "use project homelab" -c "show task status" --json
```

- Locally, unsaved changes are written to the startup-config automatically after the
  last command succeeds; `write memory` is not needed. If a command fails, the
  run stops, nothing is saved, and the exit code is 1.
- Remotely, commands use the server's shared running configuration. Changes
  are not saved automatically; an administrator can use `write memory` to save
  them. That command saves all pending changes, including other sessions'
  changes. If a command fails, the run stops, but earlier changes remain in the
  running configuration. Remote commands use the same permissions and session
  limits as interactive SSH sessions.
- No paging, colors or prompts. Confirmations (such as deleting a project with
  tasks) fail unless `--yes` is given; password and notes entry are unavailable.
  SSH authentication and unknown-host verification may still prompt when a
  terminal is available. Without one, configure a trusted host key and
  non-interactive SSH authentication first.
- `--json` prints one document:
  `{"ok", "saved", "results": [{"command", "ok", "output", "data", "error"}], "error"}`.
  `data` is structured for `show task status` and `show task <id>`; other
  commands provide only `output` (plain text). `saved` indicates an automatic
  save at the end, so it is always false for remote commands.

Standard SSH clients can also run a NATT command, for example
`ssh -p 2222 alice@todo.conf-t.se "show task status"`. This executes a NATT
command, not an operating-system shell command.

## Demo data

`natt generate exampleconfig [name]` saves a sample configuration to
`flash:<name>.config` (default `demo`) with five users (password `natt`),
access lists, six projects, eight tags and 21 tasks with dates relative to
today. It does not change the startup-config; use `--force` to overwrite an
existing file. Loading the demo replaces the current running configuration.
Because its admin password is `natt`, SSH is blocked until that password is
changed and saved locally. Change or remove the other publicly known demo
passwords before exposing the server.

```sh
./natt generate exampleconfig
./natt shell
```

```text
NATT# copy run start
NATT# copy flash:demo.config running-config
Replace running-config with flash:demo.config? [y/N] y
NATT# configure terminal
NATT(config)# user admin
NATT(config-user)# password
Password: <enter a new admin password>
Confirm password: <repeat it>
NATT(config-user)# end
NATT# write memory
```

Then start `natt serve` and connect with `natt bjorn@<host>` using `natt` as
Bjorn's password, unless you changed it.

In the prompt, use Tab for completion, `?` for available keywords and their
descriptions, Up/Down for history, and Ctrl+L to clear the screen. Tab fills the
common prefix when choices are ambiguous and does nothing when there are no
matching completions. Commands can be abbreviated when unambiguous. Commands
and output remain in terminal scrollback.
Multiline bracketed paste runs newline-terminated commands in order; a final
line without a newline remains at the prompt. A paste stops on errors,
confirmation or password prompts, paging, or exit, and does not run the
remaining lines.
Long interactive output pauses at `--More--`; press Space for the next
page, Enter for the next line, or `q` to stop. Piped input is not supported.
In configuration mode, `project ?`, `tag ?`, and `access-list ?` display usage, a command
description, and existing names. Context help displays `<cr>` when the entered
command can be executed by pressing Enter.
For `show project`, `show task`, and `show tag`, `?` shows reserved subcommands
and argument placeholders, while Tab continues to offer existing names and IDs.
Use the status and summary views to list available resources.
Application help and usage texts are maintained in
`internal/interpreter/help_text.go`.

## Project details

Administrators can set `owner <user>`, `priority low|normal|high`,
`due <YYYY-MM-DD>`, and `url <http-or-https-url>` in project configuration
or project work mode. The owner must be an existing user who can work on
tasks. Use `no owner`, `no priority`, `no due`, or `no url` to clear these
settings; priority then defaults to normal.

Besides `YYYY-MM-DD`, `due` (for projects and tasks) accepts `today`,
`tomorrow`, `in <n> days|weeks|months|years` (for example `due in 2 weeks`),
and `on <weekday>` (for example `due on friday`, always the next such day,
never today), resolved to a date when the command runs.

`show project <name>` and `show` in a project display its details, a
progress bar calculated from its completed and total tasks, and a table of
all associated tasks, including completed tasks. The compact table shows each
task's ID, status, priority, due date, assignee, and title. A project with no tasks
displays an empty bar and `no tasks`. The implicit default project's work-mode
`show` displays progress and tasks for unassigned tasks. Bar segments are
rounded to the nearest block, with one remaining until all tasks are complete.
Existing flash themes are not overwritten on upgrade; add the new
`project-progress-*` roles to an existing theme to color the progress bar.

## Project access lists

Administrators control which projects other users can reach with access
lists, modeled on Cisco ACLs. A list holds numbered `permit` and `deny`
entries; the first match wins and an implicit `deny project any` ends every
list:

```text
NATT(config)# access-list WEB-TEAM
NATT(config-acl)# remark Web developers
NATT(config-acl)# 10 permit project web
NATT(config-acl)# 20 permit project homelab read-only
NATT(config-acl)# 30 deny project secret
NATT(config-acl)# 40 permit project any read-only
NATT(config-acl)# show
NATT(config-acl)# exit
NATT(config)# user anna
NATT(config-user)# access-group WEB-TEAM
```

`permit` allows viewing and editing tasks; `read-only` allows viewing only.
Without a sequence number, entries are numbered in steps of 10. Remove an
entry with `no <sequence>`. A user can have several access groups, which are
checked in order. Administrators bypass access lists, and the default project
is always accessible. A user without an `access-group` sees no other project
(default deny). `no access-list <name>` is refused while a user still uses it,
and `rename project` updates matching entries. `any` is reserved and cannot be
a project name.

Projects and tasks a user cannot reach are hidden from `show`, `use project`
and completion. Administrators can inspect the result:

```text
NATT# show access-list [<name>]
NATT# show access-list check
NATT# show access-list check anna
NATT# show access-list check anna project web
permit (access list WEB-TEAM, sequence 10)
```

`check` lists the accessible projects for every user; adding a username limits
the summary to that user. The table shows effective read/write or read-only
access and the access-list sequence or built-in rule responsible. Account
privilege can reduce access to read-only; read/write permits task work subject
to ownership and edit locks, while project configuration still requires an
administrator. The `project <name>` form shows the individual ACL decision,
including denials.

Access lists and groups are saved by `write memory` and appear in
`show running-config`.

Access-list displays use the existing theme roles: `config-number` for
sequences, `config-command` for keywords, `project-name` for project
matches, `message-success` for permits, `message-error` for denies, and
`message-warning` for `read-only`. The implicit rule uses
`show-field-name` and `show-field-value` for `implicit` and `any`.

## Simultaneous sessions

The SSH server allows four interactive sessions by default. An administrator
can change the limit from 1 to 64 and save it:

```text
NATT# configure terminal
NATT(config)# ssh max-sessions 8
NATT(config)*# end
NATT*# write memory
```

`no ssh max-sessions` restores the default of four. Changes apply immediately
to new sessions; lowering the limit does not disconnect existing sessions.
`show version` reports active sessions and the limit.

Users may open the same project and edit different tasks at the same time.
Opening a task reserves its edit lock until the session leaves it or
disconnects. A task already being edited can be viewed but not changed; leave
and reopen it after the editor releases the lock before making changes.
Project properties are locked on the first successful edit, not on entry, and
the lock is released when leaving the project, opening a task from project
work mode, or disconnecting. Deleting or renaming resources also respects
these locks. Opening a resource already in use shows a notification. The
live status line alongside the prompt shows the current user, connection type,
task being edited, collaborators, and any edit lock; the command prompt shows
the current context.
Collaborators' SSH session labels distinguish simultaneous sessions, including
multiple sessions by the same user. A task opened while
someone else holds its lock shows who holds the lock. SSH labels are
assigned per server run. On narrow terminals, the status line prioritizes the
lock holder and the input scrolls horizontally as needed.

Reloading or replacing running or startup configuration from flash is blocked
while another interactive session is active, including at confirmation time.
Saving the current running configuration remains available.

## E-mail notifications

While `natt serve` runs, NATT e-mails each user a daily digest of their open
tasks that are due today or overdue. Tasks are included for both their owner
and their assignee, without duplicates when they are the same user. Users with
nothing to report receive no e-mail. The daily briefing lists overdue tasks
first, then tasks due today, grouped by project with priority and due date.

```text
NATT(config)# notify
NATT(config-notify)# enable
NATT(config-notify)# smtp
NATT(config-notify-smtp)# host smtp.example.com
NATT(config-notify-smtp)# port 587
NATT(config-notify-smtp)# security starttls
NATT(config-notify-smtp)# username mailer
NATT(config-notify-smtp)# from natt@example.com
NATT(config-notify-smtp)# from-name "NATT Notification"
NATT(config-notify-smtp)# enable
NATT(config-notify-smtp)# exit
NATT(config-notify)# time 08:00
NATT(config-notify)# timezone Europe/Stockholm
NATT(config-notify)# exit
NATT(config)# user alice
NATT(config-user)# email alice@example.com
NATT(config-user)# notify time 07:30
NATT(config-user)# no notify enable
```

Security is `starttls` (default, port 587), `tls` (implicit TLS, port 465) or
`none` (port 25); `port` in SMTP mode overrides the port. The sender display
name defaults to `NATT Notification`; set `from-name` to override it.

Daily notifications and SMTP delivery are separate switches, both disabled by
default. Use `enable` or `no enable` in the respective configuration mode.
The send time defaults to 08:00 in the server's local zone. A user's
`notify time`, `notify timezone` and `no notify enable` override the shared
settings; `notify enable` and `no notify time|timezone` revert them. The SMTP
password is never stored in the configuration: set it in the
`NATT_SMTP_PASSWORD` environment variable of the server process. Each digest
is sent once per user per local day, even across restarts (state is kept in
`notify_state.json` in the NATT configuration directory), and failed sends are
retried every ten minutes. Existing flat SMTP configurations are migrated
with SMTP enabled.

Use `notify test` in exec mode to send an immediate test email to your own
configured address. Administrators can use `notify test <user>` for any user;
from the local console, the default recipient is the matching NATT user for
the OS username. The command sends the same task digest as the schedule, using
the recipient's effective timezone. If no tasks are due or overdue, it sends
an all-clear email instead. It uses the process's `NATT_SMTP_PASSWORD` and the
running SMTP settings, works even when daily notifications are disabled, and
does not change the digest schedule or sent state. SMTP itself must be enabled,
including for test emails.

## Mind Management

`mind` enters a private space for getting things out of your head. It is
separate from tasks and from the running-config: captured items are never
tasks unless you decide so.

```text
NATT# mind
NATT(mind)# capture Need to call the electrician
Captured #1 in inbox.
NATT(mind)# capture
What is on your mind? > Will the quote be too high?
Category:
  1. Task
  2. Worry
  3. Idea
  4. Thought
Category [4]> 2
Captured #2 in inbox.
NATT(mind)# dump
One item per line. Finish with a single "." on its own line. (Ctrl+C to stop.)
> Book dentist
> .
Captured 1 item in inbox.
NATT(mind)# inbox
```

`capture <text>` saves a thought in one step; free text is kept exactly as
typed. `dump` saves each line as you type it, so an interrupted brain dump
loses nothing. `show mind inbox` works from privileged mode. Input while a
question is pending is not added to the command history.

### Processing the inbox

`process` walks through the inbox, oldest first (`process <id>` handles one
entry). Each answer is saved immediately; `s` skips an item and `q` stops.

```text
NATT(mind)# process
#1 [thought] I need to sort out the network documentation
Category [thought]> 1
Actionable? [Y/n]>
Convert to task? [Y/n]>
Project:
  1. networking
Project [none]> 1
Tags (comma-separated, Enter for none)>
Task #42 created.
Mind entry #1 linked to task #42.
```

Conversion uses the normal task engine, needs an existing project and tags,
and is not available to read-only users. The entry is kept and linked to the
task. Worries are asked how much control you have (act, influence, outside
your control) and are never converted unless you explicitly choose to.
Non-actionable thoughts are dismissed unless you keep them.

`worries` lists open worries; `worries all`, `show <id>`, `resolve <id>`,
`dismiss <id>`, `reopen <id>` and `note <id> <text>` manage them. `show mind
worries` works from privileged mode.

### Daily focus

Pick at most three priorities per day. The limit is deliberate, and finishing
one does not free a slot. Focus lapses by itself when the day ends, so there is
no backlog of missed days.

```text
NATT(mind)# focus add 1
NATT(mind)# today
Today's focus: 1/3
  [ ] #1 sort out the network documentation (task 42)
Inbox: 2 items
Completed today: 0
You don't have to do everything today.
```

`focus` lists the priorities and `focus remove <id>` drops one. `next` suggests
a single step: an unfinished priority, otherwise the open actionable entry that
is due soonest. `defer <id> <YYYY-MM-DD | tomorrow | +days>` moves an entry to
a later date and out of today's focus. `done <id>` completes an entry and, when
it is linked to a task you may edit, marks that task completed too. Worries are
resolved with `worries resolve`, not `done`. `show mind focus` works from
privileged mode.

### Check-ins and recovery

A check-in is optional, quick and private. It is a reflection aid, not a score
or an assessment. `checkin 3 4` records mental energy (1-5) and mental
overload (1-5) in one step; `checkin` asks the same two questions, and Enter
skips any of them. You can then describe the load in more detail (racing
thoughts, worry, procrastination, perfectionism, emotional exhaustion,
recovery) and add a note. A second check-in on the same day replaces the first.

```text
NATT(mind)# recovery break 10 walk outside
NATT(mind)# recovery downtime 45
NATT(mind)# recovery schedule 15:00 15 stretch
NATT(mind)# recovery stop 17:30
NATT(mind)# recovery
```

`recovery break [<minutes>] [<note>]` and `recovery downtime <minutes>
[<note>]` record rest that happened. `recovery schedule <HH:MM> [<minutes>]
[<note>]` plans a break, `recovery stop <HH:MM>` sets a time to stop working
(one per day), `recovery taken <id>` marks a planned break as taken and
`recovery remove <id>` deletes an entry. Recovery does not depend on finished
work. Reminders appear in `today`, `recovery` and when you enter `mind`; NATT
never sends notifications for them. `show mind checkin` and `show mind
recovery` work from privileged mode.

Mind data is stored per user in `<config dir>/natt/mind/` (`local.conf` for
the local console, `user-<name>.conf` for SSH users). The files use a
Cisco-style text format with a `! natt-mind version N` header, are written
atomically (the previous version is kept as `.bak`), and are accessible only
to the account running NATT (directory `0700`, files `0600`). No NATT command
lets one user read another user's mind data.

## Chat

Use `chat users` to list online sessions and `chat <user> <message>` to
message an online user:

```text
NATT# chat anna "Can you check task 9?"
Message sent to anna.
```

Use `chat <user>` without a message to enter chat mode. Each line is sent to
that user; type `exit` to return to the previous context. Entering chat mode
requires the recipient to be online, and an unsent line remains in the input
if delivery fails. To open chat with a user literally named `users`, use
`chat "users"`.

Use `chat mute <user>` to block messages from a user and `chat unmute <user>`
to allow them again. A mute applies to all of your sessions, including new
ones, until you unmute the user or the server restarts. The sender is notified
when a message is blocked; the notice appears red on color-capable terminals.
Exit chat mode before managing mutes. To send a one-off message to a user
literally named `mute` or `unmute`, quote their name, for example
`chat "mute" hello`.

Messages go to all of the recipient's active sessions. They are not stored for
offline users; if a recipient is offline or a session's message queue is full,
the sender receives an error and no session receives that message. You cannot
chat with your own account, even from another session. Incoming messages
appear above the prompt without changing the current input. Delivery
is deferred while paging or clearing the screen, and messages still queued when
a session disconnects are discarded. Any signed-in user can chat.
Incoming messages show the time sent in the server's local time zone, for example
`[16:42] mikael# hello`. If the sender has multiple sessions, the session label
appears after their name.

## Terminal colors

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

## Projects and tags

```text
NATT# configure terminal
NATT(config)# project homelab
NATT(config-project)*# description My homelab infrastructure
NATT(config-project)*# status active
NATT(config-project)*# color blue
NATT(config-project)*# exit
NATT(config)*# tag networking
NATT(config-tag)*# description Network infrastructure
NATT(config-tag)*# end
NATT*# show project status
NATT*# show tag summary
NATT*# write memory
NATT#
```

Entering an existing project or tag opens it for editing. Names are unique
without regard to case. Supported project statuses are `active`, `completed`,
and `archived`. Use `no description` or `no color` inside the appropriate
mode, and `no project <name>` or `no tag <name>` in global configuration
mode to remove a resource. `hostname <name>` changes the prompt.
Inside project, tag, task, user, or access-list configuration mode, `show`
displays the current item without leaving the mode, including unsaved changes.
User credentials follow the same redaction rules as `show running-config`.
In project mode, use `sh` for `show` or `st` for `status`; `s` is ambiguous.
Project details show all viewers the users with effective access. Administrators
also see whether each user's access is read/write or read-only.

Other show commands include `show`, `show version`, `show status`,
`show project status [filter]`, `show project <name>`,
`show task status [filter]`, `show task <id>`, `show tag summary`,
`show tag <name>`, `show running-config`, and `show startup-config`.

Append `| include <expression>`, `| exclude <expression>`, or
`| begin <expression>` to filter output by a case-insensitive regular
expression. `begin` shows the first matching line and everything after it.
For example, `show running-config | include port` shows lines containing
`port`.

Use `show run task 9`, `show run project networking`, `show run tag automation`,
or `show run user admin` to display an individual running-configuration section.
Omit the name or ID to display all sections of that type. Global settings can
also be shown with `show run <section>`, using `hostname`, `version`, `logging`,
`infobar` (the local console), `ssh`, `theme`, or `next-task-id`. Filtered output contains only the matching lines;
read-only users see user credentials redacted as in the full configuration.

In configuration or project work modes (including their submodes), prefix a
privileged-mode show command with `do` to run it without leaving the mode:
`do show run task 9`, for example. Unlike project-scoped `show`, `do show`
uses the global privileged-mode view.

`show version` displays the NATT version, session uptime and start time, the
executing process's Go runtime and platform, and running-configuration counts.
In an SSH session it also shows server uptime, listening and connection
addresses, authenticated clients, and active interactive sessions. The listening
address can be a wildcard such as `0.0.0.0`; the connection address is the
specific server endpoint used by the current client. Session and server uptime
are not machine uptime. Use `natt --version` for the concise version string.

The words `status` and `summary` are reserved for these views; projects named
`status` and tags named `summary` remain editable but cannot be shown
individually.

Tabular output uses headers and dashed separators by default. For example,
`show project status` displays:

```text
NAME      STATUS   DESCRIPTION
--------- -------- --------------------------
homelab   active   The Home Lab project

Total: 1 projects
```

`show tag summary` uses the same style:

```text
NAME      DESCRIPTION
--------- --------------------------
network   Networking Stuff

Total: 1 tags
```

## Event logging

Administrators can inspect NATT's persistent event log:

```text
NATT# show logging
NATT# show logging last 50
NATT# show logging reverse
NATT# show logging last 50 reverse
```

Entries normally appear oldest first. `last` selects the newest specified
number of entries; `reverse` displays the selection newest first. Output is
paged when necessary. The status reports the number of entries currently
retained, not a lifetime message count.

Subject to the configured severity level, the log records application start
and graceful stop, recoverable startup errors, SSH authentication,
configuration saves and reloads, and changes to projects, tasks and tags.
Task/project and task/tag relationship changes and confirmed cascade deletions
are recorded. These events describe changes to running-config, whether or not
they are later saved. No-op changes are not logged. Entries identify the actor
and affected resource but omit task titles, notes, passwords and keys.

The buffer is stored as the reserved `flash:logging` file, separate from
configuration backups. It survives restarts and is not replaced when a saved
configuration is loaded. It is listed by `show flash:` but cannot be copied,
displayed with `more`, or deleted using the configuration backup commands.
The oldest complete entries are discarded when the buffer fills. Protect the
flash directory: events may contain usernames, project/tag names and addresses.
This is an operational log, not a tamper-proof audit trail; an abrupt process
termination may not produce a stop event.

Configure logging in global configuration mode:

```text
NATT(config)# logging on
NATT(config)# logging buffered informational
NATT(config)# logging buffered size 1048576
NATT(config)# no logging on
```

Logging is enabled by default, at `informational` level with a 1 MiB buffer.
Valid levels from most to least severe are `emergencies`, `alerts`, `critical`,
`errors`, `warnings`, `notifications`, `informational`, and `debugging`.
Only messages at the selected severity or higher are recorded. Recoverable
startup errors are also reported on stderr, including when the log buffer is
unavailable; a log-buffer failure does not prevent startup.

| Configured level | Events recorded |
|---|---|
| `emergencies`, `alerts`, `critical` | None of the events currently generated |
| `errors` | Recoverable startup errors |
| `warnings` | Recoverable startup errors and failed SSH logins |
| `notifications`, `informational`, `debugging` | Recoverable startup errors, failed and successful SSH logins, configuration and resource events, and application start/stop |

For example, `logging buffered warnings` stops recording project and task
changes. Changing the level does not remove existing entries.

Ordinary rejected SSH key offers are not logged as failed logins while
authentication is in progress. Incorrect passwords and connections blocked
by the default admin password are logged when rejected.

The size is in bytes and must be between 4096 and 16777216. Disabling logging
stops new entries but preserves existing ones. Changes take effect immediately;
use `write memory` to keep them across restarts. Older configurations use the
defaults. NATT reports log storage failures rather than silently ignoring them;
if a change has already occurred, the error says so.

## Tasks

Tasks can be created and edited in configuration mode:

```text
NATT# configure terminal
NATT(config)# task new "Replace core switch"
Created task 1.
NATT(config-task)*# project homelab
NATT(config-task)*# tag networking
NATT(config-task)*# priority high
NATT(config-task)*# due 2027-01-15
NATT(config-task)*# url https://example.com/tickets/123
NATT(config-task)*# ticket-id ABC-123
NATT(config-task)*# notes "Schedule downtime first"
NATT(config-task)*# status in-progress
NATT(config-task)*# end
NATT*# write memory
NATT# show task status
NATT# show task 1
```

`task <id>` opens an existing task for editing; `title <text>` changes its
title. In task configuration or task work mode, `show` displays its current
running values without leaving the mode. Statuses are `pending`, `in-progress`,
and `completed`. Priorities are
`low`, `normal`, and `high`. New tasks are pending with normal priority.
Dates use `YYYY-MM-DD`; due dates and notes are optional. Completing a task
records the local completion date, shown in its details. Reopening it clears
that date; completing it again records the new date. For a completed task,
`completed-date YYYY-MM-DD` sets or corrects the recorded date.
Tasks can also have an optional HTTP(S) `url` and `ticket-id`; `no url` and
`no ticket-id` clear them. Quote a URL containing `?` when typing it in the
shell, for example `url "https://example.com/tickets?id=123"`.

### Task notes

In either task editing mode, use numbered lines to edit notes:

```text
notes 1 "Check the DNS records."
notes 2 "Update the router."
notes 3 "Test from outside the network."
no notes 2
```

`notes N "text"` replaces line N or appends at the next number; gaps are not
allowed. `notes N ""` adds or replaces a blank line. `no notes N` deletes a
line and renumbers the rest; `no notes` clears all notes. `show running-config`
shows notes as numbered commands that can be pasted into task mode. The older
`notes "text"` form still replaces all notes; quote text beginning with a
number to distinguish it from a numbered command. `edit` is reserved as a
subcommand; use a numbered line to enter text beginning with `edit`.

For multiline entry, `notes edit` replaces all existing notes:

```text
NATT(config-task)# notes edit
Enter notes. Finish with a single "." on its own line. (Ctrl+C to cancel.)
> Check the DNS records.
> Update the router.
> .
NATT(config-task)*#
```

Enter `.` alone to save, or press Ctrl+C, Ctrl+D, or Escape to cancel without
changing the notes. Enter `\.` for a literal `.` line; add one extra
backslash to enter a line consisting of backslashes followed by a dot.
When pasting, any text after the terminating `.` is discarded rather than
executed as commands. Like other task changes, notes require `write memory`
to persist.

### Project work mode

Enter this mode with `use project <name>` to update a project and its
tasks without entering configuration mode:

```text
NATT# use project homelab
NATT(project-homelab)# show task status
NATT(project-homelab)# task 1
NATT(project-homelab-task-1)*# status completed
NATT(project-homelab-task-1)*# exit
NATT(project-homelab)*# task add Check the router
Created task 2.
NATT(project-homelab-task-2)*# exit
NATT(project-homelab)*# show task status completed
NATT(project-homelab)*# end
NATT*# write memory
```

`show` displays the selected project, including unsaved changes. For the
implicit `default` project it displays the project name. `show task status`
lists the selected project's pending and in-progress tasks; use
`all`, `pending`, `in-progress`, or `completed` to
filter them. `show task status` also supports project and tag filters, but never
lists tasks outside the selected project.
`show task <id>` displays details, and `task <id>` opens a task for editing;
both accept only tasks in the selected project. `task add <title>` creates a task
in the selected project and opens it for editing. Project work mode also supports
`description`, `status`, `color`, `no description`, and `no color`.
Task work mode supports the same task fields as configuration mode.
If a task is moved to another project, `exit` returns to the original project.

`exit` returns one level; `end` returns to privileged mode. Project creation
and deletion, and task deletion, remain in configuration mode. Existing
configuration-mode editing commands continue to work. All changes remain
unsaved until `write memory`.

Tasks without an assigned project use the implicit `default` project, which
does not appear in `show project status`. `project default` or `no project` clears
an assignment. Use `use project default` to update unassigned tasks; the
implicit project has no editable properties. A real project named `default`
cannot be created. If an older
configuration already has one, it remains loadable; use
`rename project default <new-name>` before creating tasks or working on the
implicit project.

Tags must already exist. Add multiple tags with `tag homelab maintenance security`
or repeated `tag <name>` commands; quote names containing spaces. Saved
configurations put a task's tags on one line; existing separate tag lines
remain supported. Use `no tag <name>` to remove one. `no due`, `no notes`, and `no priority`
clear the date, clear the notes, and reset priority to normal. Referenced
Tags cannot be deleted until their task assignments are removed. Deleting a
project with tasks lists the associated task IDs and asks for confirmation;
confirming deletes the project and those tasks from running-config.

`show task status` lists pending and in-progress tasks. Use `show task status all`,
`show task status pending`, `show task status in-progress`, or `show task status completed` to
choose a status. `show task status overdue` lists open tasks past their due date. `show task status today` lists open tasks due today, and `week` lists open tasks due in the next 7 days; `mine today|week` or `user <name> today|week` limits either to one person's tasks. `show task status project <name>` and `show task status tag <name>` filter
the open tasks. `status completed` completes a task; `status pending` reopens
it. `no task <id>` in configuration mode requests confirmation before deletion.

The infobar shows signed-in users a short count of their overdue and due-today
open tasks (owned or assigned), such as `- 2 overdue, 1 due today`. Like the
digest, it uses the user's effective notification timezone; task-list date
filters use the server's local timezone. It is omitted when there is nothing
to report. Each user can hide it with
`no infobar due` in configuration mode and restore it with `infobar due`;
the choice is saved per user.

Task changes, including confirmed deletion, are not saved until `write memory`.
Saved task IDs are not reused after deletion. Discarding unsaved changes with
`reload` also discards IDs allocated only in those changes.

## SSH server and users

NATT can run locally as before, or serve its interactive shell over SSH. First,
use the local shell under the OS account that will run the server to create
and save an administrator:

```text
NATT# configure terminal
NATT(config)# user admin
NATT(config-user)*# privilege admin
NATT(config-user)*# password
Password:
Confirm password:
Password updated.
NATT(config-user)*# end
NATT*# write memory
NATT# exit
```

Password entry is hidden and does not enter command history. Passwords are
stored as salted Argon2id hashes, not plaintext. `password encrypted <hash>`
is the saved configuration syntax; `encrypted` is retained as a Cisco-style
keyword and the hash cannot be decrypted.

Users may authenticate with either their password or an SSH public key. To add
a key, display the public key on the client (for example, `cat ~/.ssh/id_rsa.pub`
on Linux), then paste its key type and contents into user configuration:

```text
NATT# configure terminal
NATT(config)# user admin
NATT(config-user)# ssh-key ssh-rsa AAAA...paste-the-public-key-here
NATT(config-user)*# end
NATT*# write memory
```

Only share the `.pub` public key, never the private key. Multiple keys are
supported. `no password` and
`no ssh-key "<public-key>"` remove login methods; `no user <name>` removes a
user. A new user defaults to `privilege user` for task work; use
`privilege read-only` to restrict the account or `privilege admin` for full
access. Existing configuration files without an explicit privilege retain the
previous `read-only` default. Read-only users can run `show` and `exit`, and use `?` for context
help, but cannot change configuration. Their running and startup configuration
displays redact password hashes and SSH keys; redacted output cannot be
imported as configuration.

### Multiple users

All users share one set of projects, tags and tasks, and see each other's
changes immediately. Users with `privilege user` can create and edit tasks
(`configure terminal`, `task new <title>`, or `use project <name>`) but cannot
change projects, tags, users, logging, flash or startup-config; those, `write`
and `reload` require `privilege admin`.

- A new task is owned by its creator. Its owner and assignee can edit it; only
  its owner (or an administrator) can delete it. Tasks that predate
  multi-user support have no owner and stay editable by every non-read-only
  user.
- In task configuration, `assign <user>` assigns a task and `no assign`
  clears it. Administrators can also set `owner <user>`. Assignees must be
  able to work on tasks (not read-only).
- `show task status mine` and `show task status user <name>` list tasks a user
  owns or is assigned. Task lists and details show owner and assignee once any
  task has one.
- `no user <name>` is refused while the user owns or is assigned tasks.
- Task changes made by `privilege user` accounts are saved to startup-config
  automatically, together with any other tasks in running-config. Other unsaved
  changes, such as an administrator's pending edits, stay pending. If a task
  refers to a project, tag or user that is not yet saved, the change applies
  but an administrator must run `write memory`.
- Each `privilege user` or `admin` account can pick a personal color theme
  with `user <name>` then `theme flash:themes/<name>.theme` (`no theme` clears
  it). Users may edit only their own theme. The personal theme overrides the
  global `theme` (which stays the default for everyone else) and temporary
  `color` previews. Read-only users have no configuration mode and use the
  global theme. Users' theme changes are saved automatically.
- Permission denials are logged as `DENIED` events, and every change records
  the acting user.

Sessions share one in-memory configuration, so commands do not wait on each
other for more than the in-memory update; startup-config writes are serialized
and atomic.

Start the server and connect from another terminal:

```sh
./natt serve --listen 127.0.0.1:2222
./natt admin@127.0.0.1 --port 2222
```

The server defaults to `127.0.0.1:2222`; select an appropriate private
interface explicitly for remote access. The server requires at least one saved
administrator with a password or key, permits one interactive session at a
time, and does not provide an OS shell, command execution, or port forwarding.
While the server is running, other local NATT processes cannot access the same
configuration or flash directory; connect with `natt <host>` instead.
The server holds running changes
across disconnects, but, as in local mode, a restart discards changes that
were not saved with `write memory`.

The server prints its host-key fingerprint at startup. On first connection,
verify the displayed fingerprint independently before entering `yes`.
Accepted host keys are stored in the user's NATT `known_hosts`; a changed key
is rejected. The server's private host key is stored separately as
`ssh_host_ed25519_key` in the NATT configuration directory and should be
protected and backed up. `natt <host>` tries SSH agent keys, then the current user's
`~/.ssh/id_ed25519`, `id_ecdsa`, and `id_rsa` keys, before password
authentication. These profile keys are checked on all platforms. An encrypted
private key requires its passphrase. `-i, --identity <path>` selects a
specific private key. Standard SSH clients
can also connect, for example `ssh -p 2222 admin@127.0.0.1`.

The configuration directory and files must be protected by the operating
system. On Unix, NATT rejects a configuration directory writable by group or
others and requires the SSH host key to be private. Anyone with local access
to the server account and configuration can administer the installation.

## Configuration and persistence

Changes apply to running-config in memory. `*` indicates unsaved changes.
`write memory` (or `copy run start`) atomically saves running-config; `reload` restores the
startup-config, asking for confirmation before discarding unsaved changes.

From the local console, `write erase` asks for confirmation and immediately
replaces both configurations with minimal defaults: no projects or tasks,
the `natt` theme, and `admin` / `natt`. Flash backups, themes, logs, and the
SSH host key are preserved. `write erase example` instead restores the editable
configuration stored at `flash:example/startup.config`; edit that file in the
flash directory using an OS editor. Its admin account is reset to `admin` /
`natt` regardless of the file contents.

`write erase full` also removes flash configuration backups, the themes and
example directories, logs, and the SSH host key, then recreates bundled themes
and the bundled example. Other unrelated flash files are left untouched. SSH
clients will report a changed host key after the server is started again. All
local erase variants require the initial admin password to be changed and saved
locally before starting SSH.

An SSH administrator can use plain `write erase` when no other session is
active. It immediately resets running and startup configuration, retaining only
the connected administrator's username, privilege, password hash, and SSH keys.
Personal preferences and access-list memberships are reset. Existing backups,
themes, logs, and the SSH host key are preserved. `write erase example` and
`write erase full` remain local-console-only.

Every erase variant displays a warning before confirmation: the current
configuration is permanently lost without a backup. A full erase also deletes
flash backups, so keep any backup needed for recovery outside flash.

### Flash storage

Administrators can use virtual `flash:` storage from the interactive prompt:

```text
NATT# copy run start
NATT# copy run backup-1234
NATT# copy flash:backup-1234.config test-copy
NATT# dir flash:
NATT# show flash:
NATT# show flash:themes/
NATT# more flash:startup-config
NATT# more flash:backup-1234.config
NATT# more flash:themes/natt.theme
NATT# copy flash:backup-1234.config start
NATT# copy flash:backup-1234.config running-config
NATT# delete flash:backup-1234.config
NATT# delete flash:themes/my-theme.theme
```

Backups capture running-config without saving it as startup-config. The
`.config` extension is added when omitted. Names cannot start with a dot or
hyphen and may contain only ASCII letters, digits, hyphens, underscores, and dots.
Names containing dots must end in `.config`.
Unprefixed abbreviations of `startup-config`, such as `star` and `start`, select
startup-config as the copy destination. Use `flash:star` to create a backup
with that name instead.
`flash:startup-config` is reserved for the live startup configuration: it is
visible in `dir flash:` but cannot be deleted or overwritten as a backup.
Overwriting a backup, restoring startup-config, and deleting a backup require
confirmation. Restoring changes startup-config on disk but leaves running-config
untouched; use `reload` to apply it. Previously saved task IDs remain reserved.
Deleting a theme also requires confirmation, and is refused while that theme is
selected globally or by a user in running-config or startup-config. Change or
clear those selections and save the configuration before deleting. Deleted
bundled themes are restored on restart; custom themes are not.
Copying a valid flash configuration to `running-config` asks for
confirmation and replaces rather than merges the current running configuration.
Startup-config stays unchanged until `write memory`. In an SSH session, loading
a configuration can also change the current user's access.

Running-config and files already in flash can be copied to a flash backup.
Flash-to-flash copies preserve the file contents, and `flash:startup-config`
can be a source but not a backup destination. Only valid flash backups can be
copied back to startup-config. Host paths (such as `/etc/passwd`) are not copy
sources or destinations. Flash backups contain the full configuration, including
password hashes and SSH public keys; protect them accordingly. On Unix the flash
directory must be private to the server or local OS account, and new backup
files are private. `dir flash:` is paged when necessary. In SSH sessions flash
is on the server, not the client; read-only users cannot access it.
`show flash:` and `show flash:<directory>/` are aliases for the corresponding
`dir` commands. Nested directories can also be listed; quote paths containing
spaces.
The listing shows directories as `<DIR>` and files with their sizes and
modification times. Its byte total is the sum of listed file sizes, not
filesystem capacity or free space. Symbolic links are not listed.
`more` displays the contents of a flash configuration file, even if it is not
a valid configuration. Only administrators can use it.
Creating a backup or migrating an existing startup configuration requires
filesystem support for hard links.
When copying from flash, use `flash:running-config` to create a backup with
that name; the unprefixed `running-config` selects the running configuration.

### Import and export

Administrators can exchange tasks with other tools as JSON, CSV or Markdown
(a table):

```text
NATT# export tasks json                # Print to the terminal
NATT# export tasks csv tasks           # Save to flash:export/tasks.csv
NATT# export tasks markdown report.md
NATT# import tasks json tasks.json     # Append tasks from flash:export/tasks.json
```

Files live in `flash:export/` (`.json`, `.csv` or `.md` is added when the name has
no extension). Export refuses to overwrite an existing file. Import appends
tasks to running-config with new IDs; it is all-or-nothing, and fails if a
task has an invalid field or refers to a project, tag or user that does not
exist. Run `write memory` to save the result.

By default flash is in the NATT user configuration directory, such as
`~/.config/natt/flash` on Linux. Override it with an absolute path in
`config.yaml`. This directory holds both startup-config and backups:

```yaml
storage:
  flash: "/absolute/path/to/flash"
```

### CLI settings

CLI settings are separate from startup-config and do not contain passwords.
On first launch, NATT creates `~/.config/natt/config.yaml` on Linux (respecting
`XDG_CONFIG_HOME`), or the equivalent in the user configuration directory on
other platforms. Existing files are never overwritten. If the previous
`cli.yaml` exists but `config.yaml` does not, NATT copies its settings to
`config.yaml` and leaves `cli.yaml` untouched.

The generated file contains commented examples, so it does not override
settings from other locations. Existing active values still take precedence.
For example:

```yaml
server:
  listen: "127.0.0.1:2222"
client:
  port: 2222
  identity: "/home/user/.ssh/id_rsa"
```

Settings are merged in this order, from lowest to highest priority:

1. Built-in defaults.
2. `/etc/natt/config.yaml` (Unix).
3. `config.yaml` beside the executable.
4. The user `config.yaml` shown in help (`~` abbreviates the home directory;
   paths outside it use an environment-variable prefix).
5. Environment variables.
6. Command flags.

Missing system and executable files are skipped; invalid files cause an error.
Use `--config <path>` to replace all discovered files with one existing file;
environment variables and flags still override it, and the user file is still
created on first launch.

The environment variables are
`NATT_SERVER_LISTEN`, `NATT_CLIENT_PORT`, `NATT_CLIENT_IDENTITY`, and
`NATT_STORAGE_FLASH`.
The corresponding flags are `serve --listen`, `--port` (`-p`), `--identity`
(`-i`), and `--login` (`-l`). The default client identity is automatic rather
than a fixed path; see the SSH section above.

### Startup configuration

The startup file is `flash:startup-config`, by default
`~/.config/natt/flash/startup-config` on Linux, respecting `XDG_CONFIG_HOME`.
The configured flash directory determines its location on every platform.
A missing file starts with an empty configuration until it is saved; an invalid
file prevents startup.

When starting with no flash startup file, NATT migrates the previous
`~/.config/natt/startup.config` (or its platform equivalent), retaining the
original as `startup.config.migrated-*` in the user configuration directory.
If both locations already contain a startup file, the flash file takes
precedence and the previous file is left untouched. Changing the flash directory
selects the startup file there; NATT does not move files between flash
directories automatically. The older `startup-config` file outside flash is
not read or deleted.

The startup file contains a deterministic, human-readable configuration body.
`show running-config` and `show startup-config` add display headers:

```text
Building configuration...
Current configuration : <byte count> bytes
!
version v1.0.0
hostname NATT
!
project homelab
 description "My homelab infrastructure"
 status active
 color blue
!
tag networking
 description "Network infrastructure"
!
end
```

The byte count covers the body from the first `!` through the final newline,
excluding the two display headers. `version` records the NATT version that
last successfully saved the configuration; before the first save, the current
version is displayed. The previous `configure terminal`/`exit` startup file
format is not supported.

Indentation is optional. A standalone `!` separates sections; other lines
beginning with `!` or `#` are comments. Quoted strings are supported;
unquoted descriptions may contain spaces. Double-quoted strings use Go-style
escapes. When tasks have been created, `next-task-id` preserves the ID counter
and task sections contain their title, status, priority, and optional fields:

```text
task 1
 title "Clean the room"
 status pending
 priority high
!
```

Configurations with the title on the `task` line remain readable and are
written in the new format when saved.

## Shell completion

`natt completion bash`, `zsh`, `fish`, and `powershell` generate scripts for
the outer CLI. The interactive prompt has its own completion. Failed commands
clear the input but can be recalled with Up Arrow; password entry and password
commands in user configuration mode are not stored in history.
`natt completion install` installs the Bash script under
`$XDG_DATA_HOME/bash-completion/completions/natt`, defaulting to
`~/.local/share/bash-completion/completions/natt`. It does not modify startup
files or need `sudo`. Start a new Bash session with bash-completion enabled, or
run `source <(natt completion bash)`.

## Project layout

```text
cmd/                  # Application entry, interactive prompt, completion
internal/interpreter/ # Command processing and configuration format
internal/model/       # Application state
internal/runtime/     # Running/startup snapshots and dirty tracking
internal/storage/     # Startup loading and atomic saving
internal/mind/        # Mind Management logic and private data file format
internal/config/      # User configuration paths
script/install.sh     # Install/update the SSH server as a systemd service
script/build.sh       # Increment the build number and build locally
script/release.sh     # Tests, cross-compilation, and releases
version               # Calendar version and build number
```

Interactive command names, descriptions, and mode/role availability are
registered in `internal/interpreter/commands.go`. Access-list entry,
access-group, and several configuration commands also use its grammar
definitions for execution and contextual help; other commands still use the
existing interpreter handlers and completion code. Configuration loading and
the outer CLI remain separate.

## Versioning and releases

NATT uses calendar versions such as `26.12.1` for the first release in
December 2026. The components are two-digit year, zero-padded month, and a
release number starting at 1 each month. Git tags use the `v` prefix, for
example `v26.12.1`. This is CalVer, not necessarily a strict SemVer tag.

The `version` file contains the release version and build counter, separated
by a space. Both values are embedded into the binary, so `natt --version` and
`show version` report, for example, `26.12.1 (build 1234)` regardless of the
current directory. `./script/build.sh` increments the counter and builds
`dist/natt` (or `dist/natt.exe` on Windows). A plain `go build` embeds the
current file contents but **does not increment** the counter. A failed
scripted build may consume a number; numbers are not reused automatically.

For a release, update the calendar version in `version` and commit any pending
changes. Run `./script/release.sh` with a clean worktree. It runs tests,
increments the build counter, automatically commits that change, then builds,
tags and publishes the release. All platform binaries share the same build
number. If a later build or publishing step fails, the release commit remains;
inspect the repository and release state before retrying. The script requires
`git`, `go`, `gh`, `tar`, and `zip`, plus a configured remote and authenticated
`gh`. Separate clones can allocate the same number independently; coordinate
counter changes when collaborating.

The `version` line in saved configurations records the application release,
not the build number or a configuration schema version. Existing configurations
remain readable; compatibility is not determined by the calendar version.

## Syslog forwarding

`natt serve --syslog` also writes every event to stderr as a syslog line
(`<PRI>natt: %FACILITY-severity-EVENT: message`). Under systemd, journald parses
the `<PRI>` prefix, so events carry the right severity and can be forwarded to
your aggregator (for example with rsyslog `imjournal`):

```ini
[Service]
ExecStart=/usr/local/bin/natt serve --syslog
SyslogIdentifier=natt
```

Events still respect the `logging buffered` level and disable settings.
