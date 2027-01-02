# Demo data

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


