# Configuration and persistence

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

## Flash storage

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

## Import and export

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

## CLI settings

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
than a fixed path; see the SSH Server and Users page.

## Startup configuration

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


