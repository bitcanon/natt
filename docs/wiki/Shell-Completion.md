# Shell completion

`natt completion bash`, `zsh`, `fish`, and `powershell` generate scripts for
the outer CLI. The interactive prompt has its own completion. Failed commands
clear the input but can be recalled with Up Arrow; password entry and password
commands in user configuration mode are not stored in history.
`natt completion install` installs the Bash script under
`$XDG_DATA_HOME/bash-completion/completions/natt`, defaulting to
`~/.local/share/bash-completion/completions/natt`. It does not modify startup
files or need `sudo`. Start a new Bash session with bash-completion enabled, or
run `source <(natt completion bash)`.


