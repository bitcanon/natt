# Scripting

![Scripting with natt -c](https://raw.githubusercontent.com/bitcanon/natt/main/docs/img/scripting.gif)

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


