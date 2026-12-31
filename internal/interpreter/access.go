package interpreter

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
)

const (
	usageAccessList  = "usage: access-list <name>"
	usageACLEntry    = "usage: [<sequence>] permit project <name>|any [read-only] | [<sequence>] deny project <name>|any"
	usageACLRemark   = "usage: remark <text>"
	usageNoACLEntry  = "usage: no <sequence> | remark"
	usageAccessGroup = "usage: access-group <name>"
	usageShowACL     = "usage: show access-list [<name> | check [<user> [project <name>]]]"
	usageNoAccessGrp = "usage: no access-group [<name>]"
)

func validACLName(name string) error {
	if len(name) == 0 || len(name) > 64 {
		return fmt.Errorf("access list name must be between 1 and 64 characters")
	}
	for i, r := range name {
		alphanumeric := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !alphanumeric && (i == 0 || r != '-' && r != '_' && r != '.') {
			return fmt.Errorf("access list name must start with a letter or digit and contain only letters, digits, '.', '_' or '-'")
		}
	}
	return nil
}

// projectAccess resolves the session user's access to a project. The local
// console is an administrator.
func (s *Session) projectAccess(cfg model.Config, project string) auth.Access {
	if s.principal == "" {
		return auth.AccessWrite
	}
	user := auth.FindUser(cfg, s.principal)
	if user == nil {
		return auth.AccessNone
	}
	return auth.EvaluateProject(cfg, *user, project).Access
}

// requireProjectWrite rejects changes to projects the user may only read.
func (s *Session) requireProjectWrite(cfg model.Config, project string) error {
	switch s.projectAccess(cfg, project) {
	case auth.AccessWrite:
		return nil
	case auth.AccessRead:
		return fmt.Errorf("%w: project %q is read-only for you", errPermission, project)
	}
	return fmt.Errorf("%w: no access to project %q", errPermission, project)
}

// visible removes projects and tasks the session user may not read, along
// with access list configuration, from a copy of the configuration.
func (s *Session) visible(cfg model.Config) model.Config {
	if !s.readOnly() {
		return cfg
	}
	cfg = cfg.Clone()
	projects := cfg.Projects[:0]
	for _, project := range cfg.Projects {
		if s.projectAccess(cfg, project.Name) != auth.AccessNone {
			projects = append(projects, project)
		}
	}
	cfg.Projects = projects
	tasks := cfg.Tasks[:0]
	for _, task := range cfg.Tasks {
		if s.projectAccess(cfg, task.Project) != auth.AccessNone {
			tasks = append(tasks, task)
		}
	}
	cfg.Tasks = tasks
	cfg.AccessLists = nil
	for i := range cfg.Users {
		cfg.Users[i].AccessGroups = nil
	}
	return cfg
}

func (s *Session) configureAccessList(name string) error {
	if s.readOnly() {
		return fmt.Errorf("%w: administrator privilege required", errPermission)
	}
	if err := validACLName(name); err != nil {
		return err
	}
	err := s.runtime.Update(func(cfg *model.Config) error {
		if list := auth.FindAccessList(*cfg, name); list != nil {
			name = list.Name
			return nil
		}
		cfg.AccessLists = append(cfg.AccessLists, model.AccessList{Name: name})
		return nil
	})
	if err == nil {
		s.name, s.mode = name, aclMode
	}
	return err
}

func (s *Session) configureACL(words []string) error {
	if s.readOnly() {
		return fmt.Errorf("%w: administrator privilege required", errPermission)
	}
	if words[0] == "remark" {
		text := strings.TrimSpace(strings.Join(words[1:], " "))
		if text == "" {
			return fmt.Errorf(usageACLRemark)
		}
		return s.updateACL(func(list *model.AccessList) error { list.Remark = text; return nil })
	}
	seq := 0
	if isNumber(words[0]) {
		var err error
		if seq, err = strconv.Atoi(words[0]); err != nil || seq < 1 {
			return fmt.Errorf("invalid sequence number %q", words[0])
		}
		words = words[1:]
	}
	if len(words) < 3 || len(words) > 4 {
		return fmt.Errorf(usageACLEntry)
	}
	verb, err := resolve(words[0], []string{"permit", "deny"})
	if err != nil {
		return err
	}
	if _, err := resolve(words[1], []string{"project"}); err != nil {
		return fmt.Errorf(usageACLEntry)
	}
	entry := model.AccessEntry{Seq: seq, Permit: verb == "permit", Project: words[2]}
	if len(words) == 4 {
		if _, err := resolve(words[3], []string{"read-only"}); err != nil || !entry.Permit {
			return fmt.Errorf(usageACLEntry)
		}
		entry.ReadOnly = true
	}
	switch {
	case strings.TrimSpace(entry.Project) == "":
		return fmt.Errorf(usageACLEntry)
	case strings.EqualFold(entry.Project, auth.DefaultProject):
		return fmt.Errorf("the default project is always accessible and cannot be listed")
	case strings.EqualFold(entry.Project, model.AnyProject):
		entry.Project = model.AnyProject
	}
	return s.runtime.Update(func(cfg *model.Config) error {
		list := auth.FindAccessList(*cfg, s.name)
		if list == nil {
			return fmt.Errorf("access list %q does not exist", s.name)
		}
		for _, project := range cfg.Projects {
			if strings.EqualFold(project.Name, entry.Project) {
				entry.Project = project.Name
			}
		}
		last := 0
		for _, existing := range list.Entries {
			if existing.Seq == entry.Seq {
				return fmt.Errorf("sequence %d already exists", entry.Seq)
			}
			last = max(last, existing.Seq)
		}
		if entry.Seq == 0 {
			if entry.Seq = last + 10; entry.Seq < 1 {
				return fmt.Errorf("no sequence numbers remain")
			}
		}
		list.Entries = append(list.Entries, entry)
		cfg.Normalize()
		return nil
	})
}

func (s *Session) updateACL(change func(*model.AccessList) error) error {
	return s.runtime.Update(func(cfg *model.Config) error {
		list := auth.FindAccessList(*cfg, s.name)
		if list == nil {
			return fmt.Errorf("access list %q does not exist", s.name)
		}
		return change(list)
	})
}

func (s *Session) removeACLEntry(words []string) error {
	if s.readOnly() {
		return fmt.Errorf("%w: administrator privilege required", errPermission)
	}
	if len(words) == 1 && matchesKeyword(words[0], "remark") {
		return s.updateACL(func(list *model.AccessList) error { list.Remark = ""; return nil })
	}
	if len(words) != 1 || !isNumber(words[0]) {
		return fmt.Errorf(usageNoACLEntry)
	}
	seq, err := strconv.Atoi(words[0])
	if err != nil {
		return fmt.Errorf("invalid sequence number %q", words[0])
	}
	return s.updateACL(func(list *model.AccessList) error {
		for i, entry := range list.Entries {
			if entry.Seq == seq {
				list.Entries = append(list.Entries[:i], list.Entries[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("sequence %d not found", seq)
	})
}

func (s *Session) removeAccessList(name string) error {
	return s.runtime.Update(func(cfg *model.Config) error {
		for i, list := range cfg.AccessLists {
			if !strings.EqualFold(list.Name, name) {
				continue
			}
			var users []string
			for _, user := range cfg.Users {
				for _, group := range user.AccessGroups {
					if strings.EqualFold(group, list.Name) {
						users = append(users, user.Name)
					}
				}
			}
			if len(users) > 0 {
				return fmt.Errorf("access list %q is used by %s; remove their access-group first", list.Name, strings.Join(users, ", "))
			}
			cfg.AccessLists = append(cfg.AccessLists[:i], cfg.AccessLists[i+1:]...)
			return nil
		}
		return fmt.Errorf("access list %q not found", name)
	})
}

func (s *Session) addAccessGroup(name string) error {
	return s.runtime.Update(func(cfg *model.Config) error {
		list := auth.FindAccessList(*cfg, name)
		if list == nil {
			return fmt.Errorf("access list %q not found", name)
		}
		user := auth.FindUser(*cfg, s.name)
		if user == nil {
			return fmt.Errorf("user %q not found", s.name)
		}
		for _, group := range user.AccessGroups {
			if strings.EqualFold(group, list.Name) {
				return nil
			}
		}
		user.AccessGroups = append(user.AccessGroups, list.Name)
		return nil
	})
}

func (s *Session) removeAccessGroup(words []string) error {
	if len(words) > 1 {
		return fmt.Errorf(usageNoAccessGrp)
	}
	return s.runtime.Update(func(cfg *model.Config) error {
		user := auth.FindUser(*cfg, s.name)
		if user == nil {
			return fmt.Errorf("user %q not found", s.name)
		}
		if len(words) == 0 {
			user.AccessGroups = nil
			return nil
		}
		for i, group := range user.AccessGroups {
			if strings.EqualFold(group, words[0]) {
				user.AccessGroups = append(user.AccessGroups[:i], user.AccessGroups[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("user %q does not use access list %q", user.Name, words[0])
	})
}

func formatACLEntry(entry model.AccessEntry) string {
	return strings.Join(aclEntryWords(entry), " ")
}

func aclEntryWords(entry model.AccessEntry) []string {
	verb := "deny"
	if entry.Permit {
		verb = "permit"
	}
	words := []string{strconv.Itoa(entry.Seq), verb, "project", configWord(entry.Project)}
	if entry.ReadOnly {
		words = append(words, "read-only")
	}
	return words
}

func (s *Session) showAccessLists(cfg model.Config, args []string) (Result, error) {
	if s.readOnly() {
		return Result{}, fmt.Errorf("%w: administrator privilege required", errPermission)
	}
	if len(args) > 0 && matchesKeyword(args[0], "check") {
		return s.checkAccess(cfg, args[1:])
	}
	return renderAccessLists(cfg, args)
}

func (s *Session) showCurrentAccessList() (Result, error) {
	if s.readOnly() {
		return Result{}, fmt.Errorf("%w: administrator privilege required", errPermission)
	}
	return renderAccessLists(s.runtime.Running(), []string{s.name})
}

func renderAccessLists(cfg model.Config, args []string) (Result, error) {
	if len(args) > 1 {
		return Result{}, fmt.Errorf(usageShowACL)
	}
	var out outputBuilder
	shown := 0
	for _, list := range cfg.AccessLists {
		if len(args) == 1 && !strings.EqualFold(list.Name, args[0]) {
			continue
		}
		shown++
		var users []string
		for _, user := range cfg.Users {
			for _, group := range user.AccessGroups {
				if strings.EqualFold(group, list.Name) {
					users = append(users, user.Name)
				}
			}
		}
		out.styled("Access list "+list.Name, model.RoleShowTitle)
		if len(users) > 0 {
			out.WriteString(" (")
			out.styled("used by:", model.RoleShowFieldName)
			out.WriteByte(' ')
			for i, user := range users {
				if i > 0 {
					out.WriteString(", ")
				}
				out.styled(user, model.RoleShowClientUser)
			}
			out.WriteByte(')')
		}
		out.WriteByte('\n')
		if list.Remark != "" {
			out.WriteString("    ")
			out.styled("remark", model.RoleConfigCommand)
			out.WriteByte(' ')
			out.styled(list.Remark, model.RoleShowFieldValue)
			out.WriteByte('\n')
		}
		for _, entry := range list.Entries {
			words := aclEntryWords(entry)
			out.WriteString("    ")
			out.styled(words[0], model.RoleConfigNumber)
			out.WriteByte(' ')
			decisionRole := model.RoleMessageError
			if entry.Permit {
				decisionRole = model.RoleMessageSuccess
			}
			out.styled(words[1], decisionRole)
			out.WriteByte(' ')
			out.styled(words[2], model.RoleConfigCommand)
			out.WriteByte(' ')
			out.styled(words[3], model.RoleProjectName)
			if entry.ReadOnly {
				out.WriteByte(' ')
				out.styled(words[4], model.RoleMessageWarning)
			}
			out.WriteByte('\n')
		}
		out.WriteString("    ")
		out.styled("implicit", model.RoleShowFieldName)
		out.WriteByte(' ')
		out.styled("deny", model.RoleMessageError)
		out.WriteByte(' ')
		out.styled("project", model.RoleConfigCommand)
		out.WriteByte(' ')
		out.styled("any", model.RoleShowFieldValue)
		out.WriteByte('\n')
	}
	if len(args) == 1 && shown == 0 {
		return Result{}, fmt.Errorf("access list %q not found", args[0])
	}
	if len(args) == 0 {
		var unbound []string
		for _, user := range cfg.Users {
			if user.Privilege != model.PrivilegeAdmin && len(user.AccessGroups) == 0 {
				unbound = append(unbound, user.Name)
			}
		}
		if shown == 0 {
			out.WriteString("No access lists configured.\n")
		}
		if len(unbound) > 0 {
			out.styled("% Users without an access-group (default project only): "+strings.Join(unbound, ", ")+"\n", model.RoleMessageWarning)
		}
	}
	return out.result(), nil
}

func (s *Session) checkAccess(cfg model.Config, args []string) (Result, error) {
	if len(args) == 0 {
		return showProjectAccess(cfg, cfg.Users), nil
	}
	if len(args) == 1 {
		user := auth.FindUser(cfg, args[0])
		if user == nil {
			return Result{}, fmt.Errorf("user %q not found", args[0])
		}
		return showProjectAccess(cfg, []model.User{*user}), nil
	}
	if len(args) != 3 {
		return Result{}, fmt.Errorf(usageShowACL)
	}
	if _, err := resolve(args[1], []string{"project"}); err != nil {
		return Result{}, fmt.Errorf(usageShowACL)
	}
	user := auth.FindUser(cfg, args[0])
	if user == nil {
		return Result{}, fmt.Errorf("user %q not found", args[0])
	}
	decision := auth.EvaluateProject(cfg, *user, args[2])
	text := map[auth.Access]string{auth.AccessNone: "deny", auth.AccessRead: "permit read-only", auth.AccessWrite: "permit"}[decision.Access]
	switch {
	case decision.List != "":
		text += fmt.Sprintf(" (access list %s, sequence %d)", decision.List, decision.Seq)
	default:
		text += " (" + decision.Reason + ")"
	}
	role := model.RoleMessageSuccess
	if decision.Access == auth.AccessNone {
		role = model.RoleMessageError
	}
	return messageResult(text+"\n", role), nil
}

func effectiveProjectAccess(user model.User, access auth.Access) auth.Access {
	if access == auth.AccessWrite && user.Privilege != model.PrivilegeAdmin && user.Privilege != model.PrivilegeUser {
		return auth.AccessRead
	}
	return access
}

func showProjectAccess(cfg model.Config, users []model.User) Result {
	if len(users) == 0 {
		return messageResult("No users configured.\n", model.RoleMessageInfo)
	}
	projects := []string{auth.DefaultProject}
	for _, project := range cfg.Projects {
		if !strings.EqualFold(project.Name, auth.DefaultProject) {
			projects = append(projects, project.Name)
		}
	}
	var out outputBuilder
	for i, user := range users {
		if i > 0 {
			out.WriteByte('\n')
		}
		out.field("User: ", user.Name, model.RoleShowClientUser)
		var rows [][]string
		for _, project := range projects {
			decision := auth.EvaluateProject(cfg, user, project)
			if decision.Access == auth.AccessNone {
				continue
			}
			access := "read/write"
			source := decision.Reason
			if decision.List != "" {
				source = fmt.Sprintf("%s, sequence %d", decision.List, decision.Seq)
			}
			if effectiveProjectAccess(user, decision.Access) == auth.AccessRead {
				access = "read-only"
				if decision.Access == auth.AccessWrite {
					source += " (account read-only)"
				}
			}
			rows = append(rows, []string{project, access, source})
		}
		table := formatTable([]tableColumn{{"PROJECT", 7}, {"ACCESS", 10}, {"SOURCE", 6}}, rows,
			func(column int, row []string) string {
				switch column {
				case 0:
					return model.RoleProjectName
				case 1:
					if row[column] == "read-only" {
						return model.RoleMessageWarning
					}
					return model.RoleMessageSuccess
				default:
					return model.RoleShowFieldValue
				}
			}, "projects")
		start := out.Len()
		out.WriteString(table.Output)
		for _, span := range table.Spans {
			span.Start += start
			span.End += start
			out.spans = append(out.spans, span)
		}
	}
	return out.result()
}
