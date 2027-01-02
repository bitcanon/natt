# SSH server and users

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

## Multiple users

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


