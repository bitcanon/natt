package cmd

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/bitcanon/natt/internal/interpreter"
)

type execOptions struct {
	commands []string
	json     bool
	yes      bool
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
	report := execReport{Results: []commandReport{}}
	var runErr error
	for _, line := range splitScript(opts.commands) {
		entry := commandReport{Command: line}
		result, err := session.Execute(line)
		if err == nil {
			result, err = session.Confirm(result, opts.yes)
		}
		if err != nil {
			entry.Error = err.Error()
			report.Results = append(report.Results, entry)
			runErr = err
			break
		}
		entry.OK, entry.Output, entry.Data = true, result.Output, result.Data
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
