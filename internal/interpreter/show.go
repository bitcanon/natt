package interpreter

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
)

func (s *Session) show(args []string) (Result, error) {
	if len(args) == 0 {
		if s.mode == execMode && !s.readOnly() {
			return usageResult(strings.TrimSuffix(showHelp, "\n") + " | mind | flash: | logging | access-list\n"), nil
		}
		if s.mode == execMode {
			return usageResult(strings.TrimSuffix(showHelp, "\n") + " | mind\n"), nil
		}
		return usageResult(showHelp), nil
	}
	if s.mode == execMode && !s.readOnly() && strings.HasPrefix(strings.ToLower(args[0]), "flash:") {
		if len(args) != 1 {
			return Result{}, fmt.Errorf("unexpected arguments to show %s", args[0])
		}
		return s.dirFlash(args)
	}
	choices := []string{"version", "status", "project", "task", "tag", "running-config", "startup-config"}
	if s.mode == execMode {
		choices = append(choices, "mind")
	}
	if s.mode == execMode && !s.readOnly() {
		choices = append(choices, "flash:", "logging", "access-list")
	}
	command, err := resolve(args[0], choices)
	if err != nil {
		return Result{}, err
	}
	if command == "mind" {
		return s.showMind(args[1:])
	}
	cfg := s.runtime.Running()
	if command == "access-list" {
		return s.showAccessLists(cfg, args[1:])
	}
	membershipCfg := cfg
	cfg = s.visible(cfg)
	switch command {
	case "logging":
		return s.showLogging(args[1:])
	case "running-config":
		if len(args) > 1 {
			return s.showRunningSection(cfg, args[1:])
		}
		return configResult(s.displayConfig(cfg), &cfg), nil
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
				return showProject(cfg, membershipCfg, project, !s.readOnly()), nil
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
				return showTag(tag), nil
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
		startup := s.runtime.Startup()
		return configResult(s.displayConfig(startup), &startup), nil
	case "version":
		return s.showVersion(cfg), nil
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

func showProject(cfg, membershipCfg model.Config, project model.Project, includeAccess bool) Result {
	var out outputBuilder
	tasks := projectOverviewTasks(cfg, project.Name)
	out.field("Project: ", project.Name, model.RoleProjectName)
	out.WriteByte('\n')
	out.field("Description: ", project.Description, model.RoleProjectDescription)
	out.field("Status:      ", string(project.Status), statusRole(string(project.Status)))
	out.field("Color:       ", project.Color, model.RoleProjectColor)
	out.field("Owner:       ", dash(project.Owner), model.RoleProjectOwner)
	priority := project.Priority
	if priority == "" {
		priority = model.PriorityNormal
	}
	out.field("Priority:    ", string(priority), priorityRole(string(priority)))
	out.field("Due:         ", dash(project.Due), dueDateRole(project.Due, time.Now()))
	out.field("URL:         ", dash(project.URL), model.RoleProjectURL)
	writeProjectProgress(&out, tasks)
	writeProjectUsers(&out, membershipCfg, project.Name, includeAccess)
	writeProjectTasks(&out, tasks)
	return out.result()
}

func projectOverviewTasks(cfg model.Config, project string) []model.Task {
	var tasks []model.Task
	for _, task := range cfg.Tasks {
		if strings.EqualFold(task.Project, project) {
			tasks = append(tasks, task)
		}
	}
	return tasks
}

func writeProjectProgress(out *outputBuilder, tasks []model.Task) {
	total, completed := len(tasks), 0
	for _, task := range tasks {
		if task.Status == model.TaskCompleted {
			completed++
		}
	}
	const width = 20
	filled := 0
	if total > 0 {
		filled = (completed*width + total/2) / total
		if completed < total && filled == width {
			filled--
		}
	}
	out.styled("Progress:", model.RoleShowFieldName)
	out.WriteString("    ")
	out.styled(strings.Repeat("█", filled), model.RoleProjectProgressDone)
	out.styled(strings.Repeat("░", width-filled), model.RoleProjectProgressLeft)
	out.WriteString("  ")
	if total == 0 {
		out.styled("no tasks", model.RoleProjectProgressText)
	} else {
		out.styled(fmt.Sprintf("%d%%", completed*100/total), model.RoleProjectProgressText)
	}
	out.WriteByte('\n')
	if total > 0 {
		out.WriteString("             ")
		out.styled(fmt.Sprintf("%d completed · %d remaining", completed, total-completed), model.RoleProjectProgressText)
		out.WriteByte('\n')
	}
}

func writeProjectTasks(out *outputBuilder, tasks []model.Task) {
	out.WriteByte('\n')
	if len(tasks) == 0 {
		out.field("Tasks: ", "-", "")
		return
	}
	out.styled("Tasks:", model.RoleShowFieldName)
	out.WriteByte('\n')
	out.appendResult(formatTaskTable(tasks, true, false))
}

func writeProjectUsers(out *outputBuilder, cfg model.Config, project string, includeAccess bool) {
	out.styled("Users:", model.RoleShowFieldName)
	out.WriteString("       ")
	count := 0
	for _, user := range cfg.Users {
		decision := auth.EvaluateProject(cfg, user, project)
		access := effectiveProjectAccess(user, decision.Access)
		if access == auth.AccessNone {
			continue
		}
		if count > 0 {
			out.WriteString(", ")
		}
		out.styled(user.Name, model.RoleShowClientUser)
		if includeAccess {
			out.WriteString(" (")
			if access == auth.AccessRead {
				out.styled("read-only", model.RoleMessageWarning)
			} else {
				out.styled("read/write", model.RoleMessageSuccess)
			}
			out.WriteByte(')')
		}
		count++
	}
	if count == 0 {
		out.styled("-", model.RoleShowEmptyValue)
	}
	out.WriteByte('\n')
}

func showTag(tag model.Tag) Result {
	var out outputBuilder
	out.field("Tag: ", tag.Name, model.RoleTagName)
	out.WriteByte('\n')
	out.field("Description: ", tag.Description, model.RoleTagDescription)
	return out.result()
}

func (s *Session) showCurrentProject() (Result, error) {
	cfg := s.runtime.Running()
	if s.mode == workProjectMode && strings.EqualFold(s.name, "default") {
		if hasDefaultProject(cfg) {
			return Result{}, fmt.Errorf("rename the existing project %q before working with default tasks", "default")
		}
		var out outputBuilder
		out.field("Project: ", "default", model.RoleProjectName)
		tasks := projectOverviewTasks(s.visible(cfg), "")
		writeProjectProgress(&out, tasks)
		writeProjectUsers(&out, cfg, "default", !s.readOnly())
		writeProjectTasks(&out, tasks)
		return out.result(), nil
	}
	membershipCfg := cfg
	cfg = s.visible(cfg)
	for _, project := range cfg.Projects {
		if strings.EqualFold(project.Name, s.name) {
			return showProject(cfg, membershipCfg, project, !s.readOnly()), nil
		}
	}
	return Result{}, fmt.Errorf("project %q not found", s.name)
}

func (s *Session) showCurrentTag() (Result, error) {
	cfg := s.visible(s.runtime.Running())
	for _, tag := range cfg.Tags {
		if strings.EqualFold(tag.Name, s.name) {
			return showTag(tag), nil
		}
	}
	return Result{}, fmt.Errorf("tag %q not found", s.name)
}

func (s *Session) showVersion(cfg model.Config) Result {
	var out outputBuilder
	version := s.version
	if s.build != "" {
		version += " (build " + s.build + ")"
	}
	out.styled("NATT - Not Another Task Tool", model.RoleShowTitle)
	out.WriteByte('\n')
	out.field("NATT Software, Version ", version, "")
	out.field("License: ", "MIT", "")
	out.WriteByte('\n')
	out.field(cfg.Hostname+" session uptime is ", formatUptime(time.Since(s.started)), "")
	out.field("Session started at ", s.started.Format(time.RFC3339), "")
	out.field("Process runtime: ", runtime.Version(), "")
	out.field("Process platform: ", runtime.GOOS+"/"+runtime.GOARCH, "")
	out.WriteByte('\n')
	if s.server == nil {
		out.field("Mode: ", "local", "")
	} else {
		status := s.server()
		out.field("Mode: ", "SSH server", "")
		out.field("Server uptime: ", formatUptime(time.Since(status.Started)), "")
		out.field("Server started at ", status.Started.Format(time.RFC3339), "")
		out.field("SSH listen address: ", status.ListenAddress, "")
		out.field("Server connection address: ", status.LocalAddress, "")
		out.field("Authenticated SSH clients: ", strconv.Itoa(len(status.Clients)), "")
		for _, client := range status.Clients {
			out.WriteString("  ")
			out.styled(client.User, model.RoleShowClientUser)
			out.WriteString("  ")
			out.styled(client.Address, model.RoleShowClientAddress)
			if client.Current {
				out.WriteByte(' ')
				out.styled("(current)", model.RoleShowClientCurrent)
			}
			out.WriteByte('\n')
		}
		out.field("Interactive sessions: ", fmt.Sprintf("%d / %d", status.ActiveSessions, status.SessionLimit), "")
	}
	out.WriteByte('\n')
	out.fieldPart("Projects: ", strconv.Itoa(len(cfg.Projects)), "")
	out.WriteString("  ")
	out.fieldPart("Tasks: ", strconv.Itoa(len(cfg.Tasks)), "")
	out.WriteString("  ")
	out.fieldPart("Tags: ", strconv.Itoa(len(cfg.Tags)), "")
	out.WriteByte('\n')
	return out.result()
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
	{"access-list", "Show access list configuration"},
	{"hostname", "Show the hostname"},
	{"logging", "Show logging configuration"},
	{"next-task-id", "Show the next task ID"},
	{"notify", "Show e-mail notification configuration"},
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
	resource := section == "project" || section == "tag" || section == "task" || section == "user" || section == "access-list"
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
			if section == "notify" && len(words) == 1 {
				inSection = true
			}
		}
	}
	if resource && len(args) == 2 && !found {
		if section == "task" {
			return Result{}, fmt.Errorf("task %s not found", name)
		}
		return Result{}, fmt.Errorf("%s %q not found", section, name)
	}
	return configResult(out.String(), &cfg), nil
}

func showProjects(projects []model.Project, filter string) Result {
	var rows [][]string
	for _, p := range projects {
		if filter == "" || string(p.Status) == filter {
			rows = append(rows, []string{p.Name, string(p.Status), p.Description})
		}
	}
	columns := []tableColumn{{"NAME", 9}, {"STATUS", 8}, {"DESCRIPTION", 26}}
	return formatTable(columns, rows, func(column int, row []string) string {
		switch column {
		case 0:
			return model.RoleProjectName
		case 1:
			return statusRole(row[column])
		default:
			return model.RoleProjectDescription
		}
	}, "projects")
}

func showTagSummary(tags []model.Tag) Result {
	var rows [][]string
	for _, tag := range tags {
		rows = append(rows, []string{tag.Name, tag.Description})
	}
	columns := []tableColumn{{"NAME", 9}, {"DESCRIPTION", 26}}
	return formatTable(columns, rows, func(column int, _ []string) string {
		if column == 0 {
			return model.RoleTagName
		}
		return model.RoleTagDescription
	}, "tags")
}

type tableColumn struct {
	name     string
	minWidth int
}

// formatTable renders the default style for tabular output.
func formatTable(columns []tableColumn, rows [][]string, cellRole func(int, []string) string, unit string) Result {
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
	writeRow := func(values []string, headerRole string, data bool) {
		last := len(values) - 1
		for last > 0 && values[last] == "" {
			last--
		}
		for i := 0; i <= last; i++ {
			if i > 0 {
				out.WriteByte(' ')
			}
			role := headerRole
			if data {
				role = cellRole(i, values)
				if values[i] == "-" {
					role = model.RoleShowEmptyValue
				}
			}
			out.styled(values[i], role)
			if i < last {
				out.WriteString(strings.Repeat(" ", widths[i]-lipgloss.Width(values[i])))
			}
		}
		out.WriteByte('\n')
	}
	writeRow(headers, model.RoleTableHeader, false)
	writeRow(separators, model.RoleTableSeparator, false)
	for _, row := range rows {
		writeRow(row, "", true)
	}
	out.total(len(rows), unit)
	return out.result()
}
