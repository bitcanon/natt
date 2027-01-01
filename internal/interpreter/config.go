package interpreter

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

// ParseConfig validates and executes a configuration in an isolated runtime.
func ParseConfig(input io.Reader) (model.Config, error) {
	data, err := io.ReadAll(input)
	if err != nil {
		return model.Config{}, fmt.Errorf("read configuration: %w", err)
	}
	text := string(data)
	offset := 0
	first, rest, hasFirstLine := strings.Cut(text, "\n")
	if hasFirstLine && strings.TrimSuffix(first, "\r") == "Building configuration..." {
		header, body, hasHeaderLine := strings.Cut(rest, "\n")
		header = strings.TrimSuffix(header, "\r")
		if !hasHeaderLine || !strings.HasPrefix(header, "Current configuration : ") || !strings.HasSuffix(header, " bytes") {
			return model.Config{}, fmt.Errorf("invalid configuration display header")
		}
		count := strings.TrimSuffix(strings.TrimPrefix(header, "Current configuration : "), " bytes")
		size, err := strconv.Atoi(count)
		if err != nil || size != len(body) {
			return model.Config{}, fmt.Errorf("configuration byte count does not match its body")
		}
		text, offset = body, 2
	}

	r := nruntime.New(model.Default())
	s := New(r, "")
	s.mode = configMode
	s.loading = true
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	line, seenVersion, seenNextID, ended := offset, false, false, false
	legacySMTP, nestedSMTP, explicitSMTP := false, false, false
	var projects, tags, users, lists []string
	for scanner.Scan() {
		line++
		text := scanner.Text()
		if strings.TrimSpace(text) == "!" && (s.mode == projectMode || s.mode == tagMode || s.mode == taskMode || s.mode == userMode || s.mode == aclMode || s.mode == notifyMode || s.mode == smtpMode) {
			if _, err := s.Execute("exit"); err != nil {
				return model.Config{}, fmt.Errorf("line %d: %w", line, err)
			}
			continue
		}
		words, err := tokenize(text)
		if err != nil {
			return model.Config{}, fmt.Errorf("line %d: %w", line, err)
		}
		if len(words) == 0 {
			continue
		}
		if ended {
			return model.Config{}, fmt.Errorf("line %d: unexpected command after end", line)
		}
		if !seenVersion {
			if len(words) != 2 || !strings.EqualFold(words[0], "version") || strings.TrimSpace(words[1]) == "" {
				return model.Config{}, fmt.Errorf("line %d: expected version <version>", line)
			}
			if err := r.Update(func(cfg *model.Config) error {
				cfg.Version = words[1]
				return nil
			}); err != nil {
				return model.Config{}, fmt.Errorf("line %d: %w", line, err)
			}
			seenVersion = true
			continue
		}
		if s.mode == configMode && strings.EqualFold(words[0], "next-task-id") {
			if seenNextID || len(words) != 2 {
				return model.Config{}, fmt.Errorf("line %d: expected one next-task-id <number>", line)
			}
			next, err := strconv.Atoi(words[1])
			if err != nil || next < 1 || strings.Trim(words[1], "0123456789") != "" {
				return model.Config{}, fmt.Errorf("line %d: invalid next task ID %q", line, words[1])
			}
			if err := r.Update(func(cfg *model.Config) error { cfg.NextTaskID = next; return nil }); err != nil {
				return model.Config{}, fmt.Errorf("line %d: %w", line, err)
			}
			seenNextID = true
			continue
		}
		if s.mode == configMode && strings.EqualFold(words[0], "task") {
			if len(words) < 2 || len(words) > 3 || (len(words) == 3 && strings.TrimSpace(words[2]) == "") {
				return model.Config{}, fmt.Errorf("line %d: expected task <id> [<legacy title>]", line)
			}
			id, err := parseTaskID(words[1])
			if err != nil {
				return model.Config{}, fmt.Errorf("line %d: %w", line, err)
			}
			title := ""
			if len(words) == 3 {
				title = words[2]
			}
			if err := r.Update(func(cfg *model.Config) error {
				if findTask(cfg, id) != nil {
					return fmt.Errorf("duplicate task %d", id)
				}
				cfg.Tasks = append(cfg.Tasks, model.Task{ID: id, Title: title, Status: model.TaskPending, Priority: model.PriorityNormal})
				return nil
			}); err != nil {
				return model.Config{}, fmt.Errorf("line %d: %w", line, err)
			}
			s.taskID, s.mode = id, taskMode
			continue
		}
		if s.mode == configMode && (strings.EqualFold(words[0], "color") || len(words) > 1 && strings.EqualFold(words[0], "no") && strings.EqualFold(words[1], "color")) {
			return model.Config{}, fmt.Errorf("line %d: legacy color configuration is unsupported; use a flash theme", line)
		}
		command := ""
		if s.mode == aclMode && isNumber(words[0]) {
			command = "entry"
		} else if command, err = resolve(words[0], s.keywords()); err != nil {
			return model.Config{}, fmt.Errorf("line %d: %w", line, err)
		}
		validNo := s.mode == configMode && (len(words) == 3 && strings.EqualFold(words[1], "logging") && strings.EqualFold(words[2], "on") ||
			len(words) == 3 && strings.EqualFold(words[1], "ssh") && strings.EqualFold(words[2], "max-sessions") ||
			len(words) == 2 && strings.EqualFold(words[1], "theme"))
		validNo = validNo || s.mode == userMode && len(words) == 3 && strings.EqualFold(words[1], "infobar") && strings.EqualFold(words[2], "due")
		validNo = validNo || s.mode == userMode && len(words) == 3 && strings.EqualFold(words[1], "notify") && strings.EqualFold(words[2], "enable")
		validNo = validNo || (s.mode == notifyMode || s.mode == smtpMode) && len(words) == 2 && strings.EqualFold(words[1], "enable")
		validNo = validNo || s.mode == notifyMode && len(words) == 3 && strings.EqualFold(words[1], "smtp") && strings.EqualFold(words[2], "enable")
		validNo = validNo || s.mode == configMode && len(words) == 4 && strings.EqualFold(words[1], "notify") && strings.EqualFold(words[2], "smtp") && strings.EqualFold(words[3], "enable")
		if command == "exit" || command == "no" && !validNo || command == "rename" || command == "task" {
			return model.Config{}, fmt.Errorf("line %d: command %q is not valid in a configuration file", line, words[0])
		}
		if s.mode == configMode && command == "notify" && len(words) >= 3 && matchesKeyword(words[1], "smtp") {
			legacySMTP = true
			explicitSMTP = explicitSMTP || len(words) == 3 && matchesKeyword(words[2], "enable")
		}
		if s.mode == notifyMode && command == "smtp" ||
			s.mode == configMode && command == "notify" && len(words) == 2 && matchesKeyword(words[1], "smtp") {
			nestedSMTP = true
		}
		if s.mode == smtpMode && (command == "enable" || command == "no" && len(words) == 2 && matchesKeyword(words[1], "enable")) ||
			s.mode == notifyMode && command == "no" && len(words) == 3 && matchesKeyword(words[1], "smtp") && matchesKeyword(words[2], "enable") ||
			s.mode == configMode && command == "no" && len(words) == 4 && matchesKeyword(words[1], "notify") && matchesKeyword(words[2], "smtp") && matchesKeyword(words[3], "enable") {
			explicitSMTP = true
		}
		if s.mode == configMode && len(words) == 2 && (command == "project" || command == "tag" || command == "user" || command == "access-list") {
			seen := &projects
			if command == "tag" {
				seen = &tags
			} else if command == "user" {
				seen = &users
			} else if command == "access-list" {
				seen = &lists
			}
			for _, name := range *seen {
				if strings.EqualFold(name, words[1]) {
					return model.Config{}, fmt.Errorf("line %d: duplicate %s %q", line, command, words[1])
				}
			}
			*seen = append(*seen, words[1])
		}
		if _, err := s.Execute(text); err != nil {
			return model.Config{}, fmt.Errorf("line %d: %w", line, err)
		}
		if command == "end" {
			ended = true
		}
	}
	if err := scanner.Err(); err != nil {
		return model.Config{}, fmt.Errorf("read configuration at line %d: %w", line+1, err)
	}
	if !seenVersion || !ended {
		return model.Config{}, fmt.Errorf("line %d: configuration requires version and end", line)
	}
	if legacySMTP && !nestedSMTP && !explicitSMTP {
		if err := r.Update(func(cfg *model.Config) error { cfg.Notify.SMTPEnabled = true; return nil }); err != nil {
			return model.Config{}, fmt.Errorf("migrate legacy SMTP settings: %w", err)
		}
	}
	cfg := r.Running()
	if len(cfg.Tasks) > 0 && hasDefaultProject(cfg) {
		return model.Config{}, fmt.Errorf("rename the existing project %q before loading tasks", "default")
	}
	for i := range cfg.Projects {
		project := &cfg.Projects[i]
		if project.Owner != "" {
			user := auth.FindUser(cfg, project.Owner)
			if user == nil {
				return model.Config{}, fmt.Errorf("project %q references unknown user %q", project.Name, project.Owner)
			}
			project.Owner = user.Name
		}
	}
	for _, task := range cfg.Tasks {
		for _, name := range []string{task.Owner, task.Assignee} {
			if name != "" && auth.FindUser(cfg, name) == nil {
				return model.Config{}, fmt.Errorf("task %d references unknown user %q", task.ID, name)
			}
		}
		if strings.TrimSpace(task.Title) == "" {
			return model.Config{}, fmt.Errorf("task %d requires a title", task.ID)
		}
		if task.CompletedDate != "" && task.Status != model.TaskCompleted {
			return model.Config{}, fmt.Errorf("task %d has a completion date but is not completed", task.ID)
		}
		if !seenNextID || cfg.NextTaskID <= task.ID {
			return model.Config{}, fmt.Errorf("next task ID must be greater than every task ID")
		}
	}
	return cfg, nil
}

func configWord(value string) string {
	if value == "" || strings.IndexFunc(value, unicode.IsSpace) >= 0 || strings.ContainsAny(value, "'\"\\") {
		return strconv.Quote(value)
	}
	return value
}

// Format serializes a configuration into the startup-config format.
func Format(cfg model.Config) string {
	cfg = cfg.Clone()
	cfg.Normalize()
	var out strings.Builder
	fmt.Fprintf(&out, "!\nversion %s\nhostname %s\n", configWord(cfg.Version), configWord(cfg.Hostname))
	fmt.Fprintf(&out, "ssh max-sessions %d\n", cfg.SSHMaxSessions)
	if cfg.ConsoleInfobarTop {
		out.WriteString("infobar top\n")
	}
	formatNotify(&out, cfg.Notify)
	if cfg.Theme != "" {
		fmt.Fprintf(&out, "theme %s\n", configWord(cfg.Theme))
	}
	if cfg.Logging.Disabled {
		out.WriteString("no logging on\n")
	} else {
		out.WriteString("logging on\n")
	}
	fmt.Fprintf(&out, "logging buffered %s\nlogging buffered size %d\n", cfg.Logging.Level, cfg.Logging.Size)
	if cfg.NextTaskID != 0 {
		fmt.Fprintf(&out, "next-task-id %d\n", cfg.NextTaskID)
	}
	out.WriteString("!\n")
	for _, list := range cfg.AccessLists {
		fmt.Fprintf(&out, "access-list %s\n", configWord(list.Name))
		if list.Remark != "" {
			fmt.Fprintf(&out, " remark %s\n", strconv.Quote(list.Remark))
		}
		for _, entry := range list.Entries {
			fmt.Fprintf(&out, " %s\n", formatACLEntry(entry))
		}
		out.WriteString("!\n")
	}
	for _, user := range cfg.Users {
		fmt.Fprintf(&out, "user %s\n privilege %s\n", configWord(user.Name), user.Privilege)
		for _, group := range user.AccessGroups {
			fmt.Fprintf(&out, " access-group %s\n", configWord(group))
		}
		if user.Theme != "" {
			fmt.Fprintf(&out, " theme %s\n", configWord(user.Theme))
		}
		if user.InfobarTop {
			out.WriteString(" infobar top\n")
		}
		if user.InfobarDueOff {
			out.WriteString(" no infobar due\n")
		}
		if user.Email != "" {
			fmt.Fprintf(&out, " email %s\n", configWord(user.Email))
		}
		if user.NotifyOff {
			out.WriteString(" no notify enable\n")
		}
		if user.NotifyTime != "" {
			fmt.Fprintf(&out, " notify time %s\n", user.NotifyTime)
		}
		if user.NotifyTimezone != "" {
			fmt.Fprintf(&out, " notify timezone %s\n", configWord(user.NotifyTimezone))
		}
		if user.PasswordHash != "" {
			fmt.Fprintf(&out, " password encrypted %s\n", user.PasswordHash)
		}
		for _, key := range user.SSHKeys {
			fmt.Fprintf(&out, " ssh-key %s\n", strconv.Quote(key))
		}
		out.WriteString("!\n")
	}
	for _, p := range cfg.Projects {
		fmt.Fprintf(&out, "project %s\n", configWord(p.Name))
		if p.Description != "" {
			fmt.Fprintf(&out, " description %s\n", strconv.Quote(p.Description))
		}
		fmt.Fprintf(&out, " status %s\n", p.Status)
		if p.Color != "" {
			fmt.Fprintf(&out, " color %s\n", configWord(p.Color))
		}
		if p.Owner != "" {
			fmt.Fprintf(&out, " owner %s\n", configWord(p.Owner))
		}
		if p.Priority != "" {
			fmt.Fprintf(&out, " priority %s\n", p.Priority)
		}
		if p.Due != "" {
			fmt.Fprintf(&out, " due %s\n", configWord(p.Due))
		}
		if p.URL != "" {
			fmt.Fprintf(&out, " url %s\n", strconv.Quote(p.URL))
		}
		out.WriteString("!\n")
	}
	for _, tag := range cfg.Tags {
		fmt.Fprintf(&out, "tag %s\n", configWord(tag.Name))
		if tag.Description != "" {
			fmt.Fprintf(&out, " description %s\n", strconv.Quote(tag.Description))
		}
		out.WriteString("!\n")
	}
	for _, task := range cfg.Tasks {
		fmt.Fprintf(&out, "task %d\n title %s\n status %s\n priority %s\n", task.ID, strconv.Quote(task.Title), task.Status, task.Priority)
		if task.Owner != "" {
			fmt.Fprintf(&out, " owner %s\n", configWord(task.Owner))
		}
		if task.Assignee != "" {
			fmt.Fprintf(&out, " assign %s\n", configWord(task.Assignee))
		}
		if task.Project != "" {
			fmt.Fprintf(&out, " project %s\n", configWord(task.Project))
		}
		if len(task.Tags) > 0 {
			out.WriteString(" tag")
			for _, tag := range task.Tags {
				fmt.Fprintf(&out, " %s", configWord(tag))
			}
			out.WriteByte('\n')
		}
		if task.Due != "" {
			fmt.Fprintf(&out, " due %s\n", configWord(task.Due))
		}
		if task.CompletedDate != "" {
			fmt.Fprintf(&out, " completed-date %s\n", configWord(task.CompletedDate))
		}
		if task.URL != "" {
			fmt.Fprintf(&out, " url %s\n", strconv.Quote(task.URL))
		}
		if task.TicketID != "" {
			fmt.Fprintf(&out, " ticket-id %s\n", strconv.Quote(task.TicketID))
		}
		for i, note := range task.Notes {
			fmt.Fprintf(&out, " notes %d %s\n", i+1, strconv.Quote(note))
		}
		out.WriteString("!\n")
	}
	out.WriteString("end\n")
	return out.String()
}

func formatNotify(out *strings.Builder, n model.Notify) {
	hasSMTP := n.SMTPEnabled || n.Host != "" || n.Port != 0 || n.Security != model.SMTPStartTLS ||
		n.Username != "" || n.From != "" || n.EffectiveFromName() != model.DefaultNotifyFromName
	if !n.Enabled && !hasSMTP && n.Time == model.DefaultNotifyTime && n.Timezone == "" {
		return
	}
	out.WriteString("notify\n")
	if n.Enabled {
		out.WriteString(" enable\n")
	}
	if hasSMTP {
		out.WriteString(" smtp\n")
		if n.SMTPEnabled {
			out.WriteString("  enable\n")
		}
		if n.Host != "" {
			fmt.Fprintf(out, "  host %s\n", configWord(n.Host))
		}
		if n.Port != 0 {
			fmt.Fprintf(out, "  port %d\n", n.Port)
		}
		if n.Security != model.SMTPStartTLS {
			fmt.Fprintf(out, "  security %s\n", n.Security)
		}
		if n.Username != "" {
			fmt.Fprintf(out, "  username %s\n", configWord(n.Username))
		}
		if n.From != "" {
			fmt.Fprintf(out, "  from %s\n", configWord(n.From))
		}
		if n.EffectiveFromName() != model.DefaultNotifyFromName {
			fmt.Fprintf(out, "  from-name %s\n", configWord(n.FromName))
		}
		out.WriteString(" !\n")
	}
	if n.Time != model.DefaultNotifyTime {
		fmt.Fprintf(out, " time %s\n", n.Time)
	}
	if n.Timezone != "" {
		fmt.Fprintf(out, " timezone %s\n", configWord(n.Timezone))
	}
	out.WriteString("!\n")
}
