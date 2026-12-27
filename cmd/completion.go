package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

func newCompletionCommand(root *cobra.Command) *cobra.Command {
	completion := &cobra.Command{
		Use: "completion", Short: "Generate shell completion scripts", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		completion.AddCommand(&cobra.Command{
			Use: shell, Short: "Generate completion for " + shell, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				switch shell {
				case "bash":
					return root.GenBashCompletion(cmd.OutOrStdout())
				case "zsh":
					return root.GenZshCompletion(cmd.OutOrStdout())
				case "fish":
					return root.GenFishCompletion(cmd.OutOrStdout(), true)
				default:
					return root.GenPowerShellCompletionWithDesc(cmd.OutOrStdout())
				}
			},
		})
	}
	completion.AddCommand(&cobra.Command{
		Use: "install", Short: "Install Bash completion for the current user", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := installBashCompletion(root)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Bash completion installed at %s\nStart a new Bash shell or run: source <(natt completion bash)\n", path)
			return err
		},
	})
	return completion
}

func installBashCompletion(root *cobra.Command) (string, error) {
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
	if err := root.GenBashCompletion(file); err != nil {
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
