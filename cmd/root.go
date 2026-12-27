package cmd

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/interpreter"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/storage"
	"github.com/charmbracelet/x/term"
	"github.com/gofrs/flock"
)

var buildVersion string

func appVersion() string {
	if version := strings.TrimSpace(buildVersion); version != "" {
		return version
	}
	if data, err := os.ReadFile("version"); err == nil && strings.TrimSpace(string(data)) != "" {
		return strings.TrimSpace(string(data))
	}
	if exe, err := os.Executable(); err == nil {
		if data, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "version")); err == nil && strings.TrimSpace(string(data)) != "" {
			return strings.TrimSpace(string(data))
		}
	}
	return "dev"
}

// Execute starts the CLI and loads startup-config once for the session.
func Execute() (resultErr error) {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "connect" {
		return connect(args[1:])
	}
	paths, err := config.UserPaths()
	if err != nil {
		return err
	}
	if err := ensureConfigDir(paths.Directory); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(paths.Directory, "startup.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return fmt.Errorf("lock configuration: %w", err)
	}
	if !locked {
		return fmt.Errorf("configuration is in use by another NATT process")
	}
	defer func() {
		if err := lock.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("unlock configuration: %w", err))
		}
	}()
	store := storage.File{Path: paths.StartupConfig}
	startup, err := store.Load()
	if err != nil {
		return err
	}
	runtime := nruntime.New(startup)
	session := interpreter.New(runtime, appVersion())
	session.SetStore(store)
	if len(args) > 0 {
		switch args[0] {
		case "serve":
			return serveCommand(args[1:], paths, runtime, store)
		case "--version":
			if len(args) != 1 {
				return fmt.Errorf(interpreter.UsageVersionFlag)
			}
			_, err := fmt.Fprintf(os.Stdout, "natt %s\n", appVersion())
			return err
		case "--help", "-h", "help":
			if len(args) == 1 {
				_, err := io.WriteString(os.Stdout, session.Help()+"\nCLI: natt serve [--listen host:port]\n     natt connect [--port port] [--identity key] user@host\n")
				return err
			}
			if args[0] != "help" {
				return fmt.Errorf(interpreter.UsageHelpFlag)
			}
		case "shell":
			if len(args) != 1 {
				return fmt.Errorf(interpreter.UsageShell)
			}
			if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
				return fmt.Errorf("interactive prompt requires a terminal")
			}
			return runShell(session)
		case "completion":
			return completion(args[1:], os.Stdout)
		case "__complete":
			return completeArgs(session, args[1:], os.Stdout)
		}
		var words []string
		for _, arg := range args {
			words = append(words, strconv.Quote(arg))
		}
		result, err := session.Execute(strings.Join(words, " "))
		if err != nil {
			return err
		}
		if result.ConfirmReload {
			return fmt.Errorf("reload requires interactive confirmation")
		}
		if result.ConfirmDeleteTask != 0 {
			return fmt.Errorf("task deletion requires interactive confirmation")
		}
		if result.RequestPassword {
			return fmt.Errorf("password entry requires an interactive prompt")
		}
		_, err = io.WriteString(os.Stdout, result.Output)
		return err
	}
	if term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()) {
		return runShell(session)
	}
	return runInput(session, os.Stdin, os.Stdout, os.Stderr)
}

func runInput(session *interpreter.Session, input io.Reader, output, errorOutput io.Writer) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	scanner.Split(inputLines)
	line, failures := 0, 0
	var pending strings.Builder
	decided, configuration := false, false
	for scanner.Scan() {
		line++
		raw := scanner.Text()
		text := strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r")
		if !decided {
			pending.WriteString(raw)
			trimmed := strings.TrimSpace(text)
			if trimmed == "" || strings.HasPrefix(trimmed, "!") || strings.HasPrefix(trimmed, "#") {
				continue
			}
			decided = true
			words := strings.Fields(trimmed)
			configuration = trimmed == "Building configuration..." || len(words) > 1 && strings.EqualFold(words[0], "version")
			if configuration {
				if trimmed == "Building configuration..." {
					pending.Reset()
					pending.WriteString(raw)
				}
				continue
			}
			pending.Reset()
		} else if configuration {
			pending.WriteString(raw)
			continue
		}
		result, err := session.Execute(text)
		if err == nil && result.ConfirmReload {
			err = fmt.Errorf("reload requires interactive confirmation")
		}
		if err == nil && result.ConfirmDeleteTask != 0 {
			err = fmt.Errorf("task deletion requires interactive confirmation")
		}
		if err == nil && result.RequestPassword {
			err = fmt.Errorf("password entry requires an interactive prompt")
		}
		if err != nil {
			if _, writeErr := fmt.Fprintf(errorOutput, "line %d: %v\n", line, err); writeErr != nil {
				return writeErr
			}
			failures++
			continue
		}
		if _, err := io.WriteString(output, result.Output); err != nil {
			return err
		}
		if result.Exit {
			break
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read input at line %d: %w", line+1, err)
	}
	if configuration {
		cfg, err := interpreter.ParseConfig(strings.NewReader(pending.String()))
		if err != nil {
			return err
		}
		return session.ApplyConfiguration(cfg)
	}
	if failures > 0 {
		return fmt.Errorf("%d command(s) failed", failures)
	}
	return nil
}

func inputLines(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		return i + 1, data[:i+1], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func completeArgs(session *interpreter.Session, args []string, out io.Writer) error {
	if len(args) == 0 {
		args = []string{""}
	}
	if len(args) == 1 {
		for _, candidate := range []string{"completion", "connect", "serve", "shell"} {
			if strings.HasPrefix(candidate, args[0]) {
				if _, err := fmt.Fprintln(out, candidate); err != nil {
					return err
				}
			}
		}
	}
	if args[0] == "completion" && len(args) == 2 {
		for _, candidate := range []string{"bash", "zsh", "fish", "powershell", "install"} {
			if strings.HasPrefix(candidate, args[1]) {
				if _, err := fmt.Fprintln(out, candidate); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if len(args) > 0 && args[0] == "completion" {
		return nil
	}
	for _, candidate := range session.Complete(strings.Join(args, " ")) {
		if _, err := fmt.Fprintln(out, candidate); err != nil {
			return err
		}
	}
	return nil
}

func ensureConfigDir(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return fmt.Errorf("create configuration directory: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat configuration directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("configuration path %q is not a directory", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("configuration directory %q must not be writable by group or others", path)
	}
	return nil
}

var errInvalidCompletion = errors.New(interpreter.UsageCompletion)
