package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/bitcanon/natt/internal/interpreter"
)

var completionScripts = map[string]string{
	"bash": `_natt_completion() {
    mapfile -t COMPREPLY < <(natt __complete "${COMP_WORDS[@]:1:COMP_CWORD}")
}
complete -F _natt_completion natt
`,
	"zsh": `#compdef natt
_natt() {
    local -a candidates
    candidates=("${(@f)$(natt __complete "${words[@]:1:CURRENT-1}")}")
    compadd -a candidates
}
compdef _natt natt
`,
	"fish": `function __natt_complete
    set -l words (commandline -opc)
    set -e words[1]
    natt __complete $words (commandline -ct)
end
complete -c natt -f -a '(__natt_complete)'
`,
	"powershell": `Register-ArgumentCompleter -Native -CommandName natt -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)
    $words = @($commandAst.CommandElements | Select-Object -Skip 1 | ForEach-Object { $_.Value })
    if ($wordToComplete -eq '') { $words += '' }
    natt __complete @words | ForEach-Object { [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_) }
}
`,
}

func completion(args []string, out io.Writer) error {
	if len(args) == 0 {
		_, err := io.WriteString(out, interpreter.CompletionInfo)
		return err
	}
	if len(args) != 1 {
		return errInvalidCompletion
	}
	if args[0] == "install" {
		path, err := installBashCompletion()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "Bash completion installed at %s\nStart a new Bash shell or run: source <(natt completion bash)\n", path)
		return err
	}
	script, ok := completionScripts[args[0]]
	if !ok {
		return errInvalidCompletion
	}
	_, err := io.WriteString(out, script)
	return err
}

func installBashCompletion() (string, error) {
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find home directory: %w", err)
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	if !filepath.IsAbs(dataHome) {
		return "", fmt.Errorf("XDG_DATA_HOME must be an absolute path: %q", dataHome)
	}
	dir := filepath.Join(dataHome, "bash-completion", "completions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create completion directory %q: %w", dir, err)
	}
	file, err := os.CreateTemp(dir, ".natt-completion-*")
	if err != nil {
		return "", fmt.Errorf("create completion file: %w", err)
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := io.WriteString(file, completionScripts["bash"]); err != nil {
		return "", fmt.Errorf("write completion file: %w", err)
	}
	if err := file.Chmod(0o644); err != nil {
		return "", fmt.Errorf("set completion permissions: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close completion file: %w", err)
	}
	path := filepath.Join(dir, "natt")
	if err := os.Rename(file.Name(), path); err != nil {
		return "", fmt.Errorf("install completion at %q: %w", path, err)
	}
	return path, nil
}
