package cmd

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/bitcanon/natt/internal/interpreter"
)

type execOptions struct {
	commands []string
	json     bool
	yes      bool
}

const remoteExecPrefix = "natt-commands-v1:"

type remoteExecOptions struct {
	Commands []string `json:"commands"`
	JSON     bool     `json:"json,omitempty"`
	Yes      bool     `json:"yes,omitempty"`
}

func encodeRemoteExec(opts execOptions) (string, error) {
	payload, err := json.Marshal(remoteExecOptions{Commands: opts.commands, JSON: opts.json, Yes: opts.yes})
	if err != nil {
		return "", fmt.Errorf("encode remote commands: %w", err)
	}
	return remoteExecPrefix + base64.RawURLEncoding.EncodeToString(payload), nil
}

func decodeRemoteExec(command string) (execOptions, error) {
	if !strings.HasPrefix(command, remoteExecPrefix) {
		if strings.TrimSpace(command) == "" {
			return execOptions{}, fmt.Errorf("empty SSH command")
		}
		return execOptions{commands: []string{command}}, nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(command, remoteExecPrefix))
	if err != nil {
		return execOptions{}, fmt.Errorf("invalid remote command encoding: %w", err)
	}
	var request remoteExecOptions
	if err := json.Unmarshal(payload, &request); err != nil {
		return execOptions{}, fmt.Errorf("invalid remote command request: %w", err)
	}
	if len(request.Commands) == 0 {
		return execOptions{}, fmt.Errorf("remote command request has no commands")
	}
	return execOptions{commands: request.Commands, json: request.JSON, yes: request.Yes}, nil
}

type commandReport struct {
	Command string `json:"command"`
	OK      bool   `json:"ok"`
	Output  string `json:"output,omitempty"`
	Data    any    `json:"data,omitempty"`
	Error   string `json:"error,omitempty"`
}

type execReport struct {
	OK      bool            `json:"ok"`
	Saved   bool            `json:"saved"`
	Results []commandReport `json:"results"`
	Error   string          `json:"error,omitempty"`
}

// splitScript expands multi-line -c values into separate commands.
func splitScript(commands []string) []string {
	var lines []string
	for _, command := range commands {
		for _, line := range strings.Split(command, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

// runCommands runs commands in one session, stops at the first failure, and
// saves the configuration only if every command succeeded.
func runCommands(session *interpreter.Session, opts execOptions, stdout, stderr io.Writer) error {
	return runCommandsWithSave(context.Background(), session, opts, stdout, true)
}

func runCommandsWithSave(ctx context.Context, session *interpreter.Session, opts execOptions, stdout io.Writer, autoSave bool) error {
	report := execReport{Results: []commandReport{}}
	var runErr error
	for _, line := range splitScript(opts.commands) {
		if err := ctx.Err(); err != nil {
			runErr = err
			break
		}
		entry := commandReport{Command: line}
		result, err := session.Execute(line)
		warning := ""
		if err == nil && result.ConfirmFlash != nil {
			warning = result.Output
			if !opts.json && warning != "" {
				if _, err := io.WriteString(stdout, warning); err != nil {
					return err
				}
			}
		}
		if err == nil {
			result, err = session.Confirm(result, opts.yes)
		}
		if err != nil {
			entry.Output = warning
			entry.Error = err.Error()
			report.Results = append(report.Results, entry)
			runErr = err
			break
		}
		entry.OK, entry.Output, entry.Data = true, warning+result.Output, result.Data
		report.Results = append(report.Results, entry)
		if !opts.json {
			if _, err := io.WriteString(stdout, result.Output); err != nil {
				return err
			}
		}
		if result.Exit {
			break
		}
	}
	if runErr == nil {
		runErr = ctx.Err()
	}
	if runErr == nil && autoSave {
		saved, err := session.Commit()
		report.Saved, runErr = saved, err
	}
	report.OK = runErr == nil
	if runErr != nil {
		report.Error = runErr.Error()
	}
	if opts.json {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			return err
		}
		if runErr != nil {
			return silentError{runErr}
		}
		return nil
	}
	return runErr
}

// silentError marks an error already reported in the JSON document.
type silentError struct{ error }

func (e silentError) Unwrap() error { return e.error }
