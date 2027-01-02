# Install as a systemd service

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

# Build and run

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


