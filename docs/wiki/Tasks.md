# Tasks

![Creating a task](https://raw.githubusercontent.com/bitcanon/natt/main/docs/img/tasks.gif)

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

## Task notes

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

## Project work mode

![Project work mode](https://raw.githubusercontent.com/bitcanon/natt/main/docs/img/workmode.gif)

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


