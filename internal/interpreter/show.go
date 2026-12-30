package interpreter

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/bitcanon/natt/internal/model"
)

func (s *Session) show(args []string) (Result, error) {
	if len(args) == 0 {
		if s.mode == execMode && !s.readOnly() {
			return Result{Output: strings.TrimSuffix(showHelp, "\n") + " | flash: | logging\n"}, nil
		}
		return Result{Output: showHelp}, nil
	}
	if s.mode == execMode && !s.readOnly() && strings.HasPrefix(strings.ToLower(args[0]), "flash:") {
		if len(args) != 1 {
			return Result{}, fmt.Errorf("unexpected arguments to show %s", args[0])
		}
		return s.dirFlash(args)
	}
	choices := []string{"version", "status", "project", "task", "tag", "running-config", "startup-config"}
	if s.mode == execMode && !s.readOnly() {
		choices = append(choices, "flash:", "logging")
	}
	command, err := resolve(args[0], choices)
	if err != nil {
		return Result{}, err
	}
	cfg := s.runtime.Running()
	switch command {
	case "logging":
		return s.showLogging(args[1:])
	case "running-config":
		if len(args) > 1 {
			return s.showRunningSection(cfg, args[1:])
		}
		return Result{Output: s.displayConfig(cfg)}, nil
	case "task":
		if len(args) >= 2 && matchesKeyword(args[1], "status") {
			return showTasks(cfg, args[2:], "", s.principal)
		}
		if len(args) != 2 {
			return Result{}, fmt.Errorf(usageShowTask)
		}
		id, err := parseTaskID(args[1])
		if err != nil {
			return Result{}, err
		}
		task := findTask(&cfg, id)
		if task == nil {
			return Result{}, fmt.Errorf("task %d not found", id)
		}
		return showTask(*task), nil
	case "project":
		isProjectName := false
		if len(args) >= 2 {
			for _, project := range cfg.Projects {
				if strings.EqualFold(project.Name, args[1]) {
					isProjectName = true
					break
				}
			}
		}
		if len(args) >= 2 && (strings.EqualFold(args[1], "status") || !isProjectName && matchesKeyword(args[1], "status")) {
			if len(args) > 3 {
				return Result{}, fmt.Errorf(usageShowProject)
			}
			filter := ""
			if len(args) == 3 {
				filter, err = resolve(args[2], []string{"active", "completed", "archived"})
				if err != nil {
					return Result{}, fmt.Errorf("invalid project status %q", args[2])
				}
			}
			return showProjects(cfg.Projects, filter), nil
		}
		if len(args) != 2 {
			return Result{}, fmt.Errorf(usageShowProject)
		}
		for _, project := range cfg.Projects {
			if strings.EqualFold(project.Name, args[1]) {
				var out outputBuilder
				out.field("Project: ", project.Name, "")
				out.WriteByte('\n')
				out.field("Description: ", project.Description, "")
				out.field("Status:      ", string(project.Status), statusRole(string(project.Status)))
				out.field("Color:       ", project.Color, "")
				return out.result(), nil
			}
		}
		return Result{}, fmt.Errorf("project %q not found", args[1])
	case "tag":
		if len(args) < 2 {
			return Result{}, fmt.Errorf(usageShowTag)
		}
		summary := strings.EqualFold(args[1], "summary")
		for _, tag := range cfg.Tags {
			if !summary && strings.EqualFold(tag.Name, args[1]) {
				if len(args) != 2 {
					return Result{}, fmt.Errorf(usageShowTag)
				}
				var out outputBuilder
				out.field("Tag: ", tag.Name, "")
				out.WriteByte('\n')
				out.field("Description: ", tag.Description, "")
				return out.result(), nil
			}
		}
		if matchesKeyword(args[1], "summary") {
			if len(args) != 2 {
				return Result{}, fmt.Errorf(usageShowTagSummary)
			}
			return showTagSummary(cfg.Tags), nil
		}
		if len(args) != 2 {
			return Result{}, fmt.Errorf(usageShowTag)
		}
		return Result{}, fmt.Errorf("tag %q not found", args[1])
	default:
		if len(args) != 1 {
			return Result{}, fmt.Errorf("unexpected arguments to show %s", command)
		}
	}
	switch command {
	case "flash:":
		return s.dirFlash([]string{"flash:"})
	case "startup-config":
		return Result{Output: s.displayConfig(s.runtime.Startup())}, nil
	case "version":
		text := s.showVersion(cfg)
		return Result{Output: text, Spans: []OutputSpan{{Start: 0, End: len("NATT - Not Another Task Tool"), Role: "heading"}}}, nil
	case "status":
		state := "saved"
		if s.runtime.Dirty() {
			state = "unsaved changes"
		}
		var out outputBuilder
		out.field("Hostname: ", cfg.Hostname, "")
		out.field("Configuration: ", state, "")
		out.field("Projects: ", fmt.Sprint(len(cfg.Projects)), "")
		out.field("Tags: ", fmt.Sprint(len(cfg.Tags)), "")
		return out.result(), nil
	}
	return Result{}, fmt.Errorf("unknown show command %q", command)
}

func (s *Session) showVersion(cfg model.Config) string {
	var out strings.Builder
	version := s.version
	if s.build != "" {
		version += " (build " + s.build + ")"
	}
	fmt.Fprintf(&out,
		"NATT - Not Another Task Tool\nNATT Software, Version %s\nLicense: MIT\n\n"+
			"%s session uptime is %s\nSession started at %s\n"+
			"Process runtime: %s\nProcess platform: %s/%s\n\n",
		version, cfg.Hostname, formatUptime(time.Since(s.started)),
		s.started.Format(time.RFC3339), runtime.Version(), runtime.GOOS, runtime.GOARCH,
	)
	if s.server == nil {
		out.WriteString("Mode: local\n")
	} else {
		status := s.server()
		fmt.Fprintf(&out,
			"Mode: SSH server\nServer uptime: %s\nServer started at %s\n"+
				"SSH listen address: %s\nServer connection address: %s\n"+
				"Authenticated SSH clients: %d\n",
			formatUptime(time.Since(status.Started)), status.Started.Format(time.RFC3339),
			status.ListenAddress, status.LocalAddress, len(status.Clients))
		for _, client := range status.Clients {
			current := ""
			if client.Current {
				current = " (current)"
			}
			fmt.Fprintf(&out, "  %s  %s%s\n", client.User, client.Address, current)
		}
		fmt.Fprintf(&out, "Interactive sessions: %d / %d\n", status.ActiveSessions, status.SessionLimit)
	}
	fmt.Fprintf(&out, "\nProjects: %d  Tasks: %d  Tags: %d\n",
		len(cfg.Projects), len(cfg.Tasks), len(cfg.Tags))
	return out.String()
}

func formatUptime(elapsed time.Duration) string {
	seconds := int64(elapsed / time.Second)
	return fmt.Sprintf("%dd %dh %dm %ds", seconds/86400, seconds/3600%24, seconds/60%60, seconds%60)
}

func (s *Session) displayConfig(cfg model.Config) string {
	body := s.formatDisplayConfig(cfg)
	return fmt.Sprintf("Building configuration...\nCurrent configuration : %d bytes\n%s", len(body), body)
}

func (s *Session) formatDisplayConfig(cfg model.Config) string {
	if cfg.Version == "" {
		cfg.Version = s.version
	}
	if s.readOnly() {
		for i := range cfg.Users {
			if cfg.Users[i].PasswordHash != "" {
				cfg.Users[i].PasswordHash = "<redacted>"
			}
			for j := range cfg.Users[i].SSHKeys {
				cfg.Users[i].SSHKeys[j] = "<redacted>"
			}
		}
	}
	return Format(cfg)
}

var runningConfigSections = []Completion{
	{"hostname", "Show the hostname"},
	{"logging", "Show logging configuration"},
	{"next-task-id", "Show the next task ID"},
	{"project", "Show project configuration"},
	{"infobar", "Show local console infobar configuration"},
	{"ssh", "Show SSH server configuration"},
	{"tag", "Show tag configuration"},
	{"task", "Show task configuration"},
	{"theme", "Show the selected theme"},
	{"user", "Show user configuration"},
	{"version", "Show the configuration version"},
}

func resolveRunningConfigSection(word string) (string, error) {
	var sections []string
	for _, section := range runningConfigSections {
		sections = append(sections, section.Value)
	}
	return resolve(word, sections)
}

func (s *Session) showRunningSection(cfg model.Config, args []string) (Result, error) {
	section, err := resolveRunningConfigSection(args[0])
	if err != nil {
		return Result{}, err
	}
	resource := section == "project" || section == "tag" || section == "task" || section == "user"
	if len(args) > 2 || !resource && len(args) != 1 {
		return Result{}, fmt.Errorf("usage: show running-config <section> [<name>|<id>]")
	}
	name := ""
	if len(args) == 2 {
		name = args[1]
		if section == "task" {
			id, err := parseTaskID(name)
			if err != nil {
				return Result{}, err
			}
			name = strconv.Itoa(id)
		}
	}
	var out strings.Builder
	inSection, found := false, false
	for _, line := range strings.SplitAfter(s.formatDisplayConfig(cfg), "\n") {
		if strings.HasPrefix(line, " ") {
			if inSection {
				out.WriteString(line)
			}
			continue
		}
		if line == "!\n" {
			if inSection {
				out.WriteString(line)
			}
			inSection = false
			continue
		}
		inSection = false
		words, err := tokenize(line)
		if err != nil {
			return Result{}, fmt.Errorf("parse formatted configuration: %w", err)
		}
		if len(words) == 0 {
			continue
		}
		if resource && words[0] == section && len(words) == 2 &&
			(len(args) == 1 || strings.EqualFold(name, words[1])) {
			inSection, found = true, true
			out.WriteString(line)
		} else if !resource && (words[0] == section || len(words) > 1 && words[0] == "no" && words[1] == section) {
			out.WriteString(line)
		}
	}
	if resource && len(args) == 2 && !found {
		if section == "task" {
			return Result{}, fmt.Errorf("task %s not found", name)
		}
		return Result{}, fmt.Errorf("%s %q not found", section, name)
	}
	return Result{Output: out.String()}, nil
}

func showProjects(projects []model.Project, filter string) Result {
	var rows [][]string
	for _, p := range projects {
		if filter == "" || string(p.Status) == filter {
			rows = append(rows, []string{p.Name, string(p.Status), p.Description})
		}
	}
	columns := []tableColumn{{"NAME", 9}, {"STATUS", 8}, {"DESCRIPTION", 26}}
	result := formatTable(columns, rows, func(column int, row []string) string {
		if column == 1 {
			return statusRole(row[column])
		}
		return ""
	})
	result.Output += fmt.Sprintf("\nTotal: %d projects\n", len(rows))
	return result
}

func showTagSummary(tags []model.Tag) Result {
	var rows [][]string
	for _, tag := range tags {
		rows = append(rows, []string{tag.Name, tag.Description})
	}
	columns := []tableColumn{{"NAME", 9}, {"DESCRIPTION", 26}}
	result := formatTable(columns, rows, nil)
	result.Output += fmt.Sprintf("\nTotal: %d tags\n", len(rows))
	return result
}

type tableColumn struct {
	name     string
	minWidth int
}

// formatTable renders the default style for tabular output.
func formatTable(columns []tableColumn, rows [][]string, cellRole func(int, []string) string) Result {
	widths := make([]int, len(columns))
	headers := make([]string, len(columns))
	separators := make([]string, len(columns))
	for i, column := range columns {
		widths[i] = max(column.minWidth, lipgloss.Width(column.name))
		headers[i] = column.name
	}
	for _, row := range rows {
		for i, value := range row {
			widths[i] = max(widths[i], lipgloss.Width(value))
		}
	}
	for i, width := range widths {
		separators[i] = strings.Repeat("-", width)
	}

	var out outputBuilder
	writeRow := func(values []string, header bool, data bool) {
		last := len(values) - 1
		for last > 0 && values[last] == "" {
			last--
		}
		for i := 0; i <= last; i++ {
			if i > 0 {
				out.WriteByte(' ')
			}
			role := ""
			if header {
				role = "heading"
			} else if data && cellRole != nil {
				role = cellRole(i, values)
			}
			out.styled(values[i], role)
			if i < last {
				out.WriteString(strings.Repeat(" ", widths[i]-lipgloss.Width(values[i])))
			}
		}
		out.WriteByte('\n')
	}
	writeRow(headers, true, false)
	writeRow(separators, false, false)
	for _, row := range rows {
		writeRow(row, false, true)
	}
	return out.result()
}
