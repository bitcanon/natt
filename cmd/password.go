package cmd

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/interpreter"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func newSetPasswordCommand(configFile *string) *cobra.Command {
	return &cobra.Command{
		Use: "set-password [user]", Short: "Set a local user's password from standard input",
		Long: "Read a password from the first line of standard input, set it for the user\n" +
			"(default: admin) and save the startup-config. Intended for install scripts.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := "admin"
			if len(args) == 1 {
				name = args[0]
			}
			password, err := readPasswordLine(cmd.InOrStdin())
			if err != nil {
				return err
			}
			paths, err := config.UserPaths()
			if err != nil {
				return err
			}
			settings, err := loadCLISettings(paths, *configFile, cmd)
			if err != nil {
				return err
			}
			return withState(paths, settings.flash, func(_ *nruntime.Runtime, _ interpreter.Store, session *interpreter.Session) error {
				return setUserPassword(session, name, password)
			})
		},
	}
}

func readPasswordLine(in io.Reader) (string, error) {
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("read password: %w", err)
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return "", fmt.Errorf("password must not be empty")
	}
	return line, nil
}

func setUserPassword(session *interpreter.Session, name, password string) error {
	for _, line := range []string{"configure terminal", "user " + name} {
		if _, err := session.Execute(line); err != nil {
			return err
		}
	}
	if err := session.SetPassword(password); err != nil {
		return err
	}
	_, err := session.Commit()
	return err
}
