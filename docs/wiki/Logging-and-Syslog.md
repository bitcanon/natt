# Event logging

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


# Syslog forwarding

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

