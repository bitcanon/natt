# Project details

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


# Projects and tags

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

![Task views and filters](https://raw.githubusercontent.com/bitcanon/natt/main/docs/img/filters.gif)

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


