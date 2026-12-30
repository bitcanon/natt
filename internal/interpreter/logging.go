package interpreter

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/bitcanon/natt/internal/model"
)

func (s *Session) configureLogging(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: logging on | logging buffered <level> | logging buffered size <bytes>")
	}
	command, err := resolve(args[0], []string{"on", "buffered"})
	if err != nil {
		return err
	}
	if command == "on" && len(args) == 1 {
		return s.runtime.Update(func(c *model.Config) error { c.Logging.Disabled = false; return nil })
	}
	if command != "buffered" || len(args) < 2 {
		return fmt.Errorf("usage: logging on | logging buffered <level> | logging buffered size <bytes>")
	}
	if len(args) == 2 {
		level, err := resolve(args[1], model.LoggingLevels())
		if err != nil {
			return fmt.Errorf("invalid logging level %q", args[1])
		}
		return s.runtime.Update(func(c *model.Config) error { c.Logging.Level = level; return nil })
	}
	if len(args) == 3 {
		if _, err := resolve(args[1], []string{"size"}); err != nil {
			return err
		}
		size, err := strconv.Atoi(args[2])
		if err != nil || size < model.MinLogSize || size > model.MaxLogSize {
			return fmt.Errorf("logging buffer size must be between 4096 and 16777216 bytes")
		}
		return s.runtime.Update(func(c *model.Config) error { c.Logging.Size = size; return nil })
	}
	return fmt.Errorf("usage: logging on | logging buffered <level> | logging buffered size <bytes>")
}

func (s *Session) showLogging(args []string) (Result, error) {
	last, reverse := 0, false
	for len(args) > 0 {
		command, err := resolve(args[0], []string{"last", "reverse"})
		if err != nil {
			return Result{}, fmt.Errorf("usage: show logging [last <count>] [reverse]")
		}
		if command == "reverse" {
			if reverse {
				return Result{}, fmt.Errorf("reverse specified more than once")
			}
			reverse, args = true, args[1:]
			continue
		}
		if last != 0 || len(args) < 2 {
			return Result{}, fmt.Errorf("usage: show logging [last <count>] [reverse]")
		}
		last, err = strconv.Atoi(args[1])
		if err != nil || last < 1 {
			return Result{}, fmt.Errorf("last requires a positive count")
		}
		args = args[2:]
	}
	lines, err := s.runtime.Logs()
	if err != nil {
		return Result{}, fmt.Errorf("read logging: %w", err)
	}
	cfg := s.runtime.Running().Logging
	status := "enabled"
	if cfg.Disabled {
		status = "disabled"
	}
	var out outputBuilder
	out.styled("Syslog logging:", model.RoleLogSummaryLabel)
	out.WriteByte(' ')
	out.styled(status, model.RoleLogSummaryValue)
	out.WriteString("\n    ")
	out.styled("Buffer logging:", model.RoleLogSummaryLabel)
	out.WriteByte(' ')
	out.styled("level", model.RoleLogSummaryLabel)
	out.WriteByte(' ')
	out.styled(string(cfg.Level), model.RoleLogSummaryValue)
	out.WriteString(", ")
	out.styled(strconv.Itoa(len(lines)), model.RoleLogSummaryValue)
	out.WriteByte(' ')
	out.styled("messages retained", model.RoleLogSummaryLabel)
	out.WriteString("\n\n")
	out.styled(fmt.Sprintf("Log Buffer (%d bytes):", cfg.Size), model.RoleLogBufferTitle)
	out.WriteString("\n\n")
	if last > 0 && last < len(lines) {
		lines = lines[len(lines)-last:]
	}
	if reverse {
		for i := len(lines) - 1; i >= 0; i-- {
			styleLogLine(&out, strings.TrimSuffix(lines[i], "\n"))
			out.WriteByte('\n')
		}
	} else {
		for _, line := range lines {
			styleLogLine(&out, strings.TrimSuffix(line, "\n"))
			out.WriteByte('\n')
		}
	}
	return out.result(), nil
}
