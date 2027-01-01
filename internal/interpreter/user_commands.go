package interpreter

import (
	"errors"
	"fmt"
	"strings"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	"github.com/bitcanon/natt/internal/theme"
)

func validUserName(name string) error {
	if len(name) == 0 || len(name) > 64 {
		return fmt.Errorf("username must be between 1 and 64 characters")
	}
	for i, r := range name {
		alphanumeric := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !alphanumeric && (i == 0 || r != '-' && r != '_' && r != '.') {
			return fmt.Errorf("username must start with a letter or digit and contain only letters, digits, '.', '_' or '-'")
		}
	}
	return nil
}

// IsPasswordCommand identifies password commands so the shell does not record them.
func (s *Session) IsPasswordCommand(line string) bool {
	if s.mode != userMode || s.InChat() {
		return false
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return false
	}
	command, err := resolve(fields[0], s.keywords())
	return err == nil && command == "password"
}

func (s *Session) updateUsers(change func(*model.Config) error) error {
	return s.runtime.Update(func(cfg *model.Config) error {
		if err := change(cfg); err != nil {
			return err
		}
		if s.principal != "" && !auth.HasAdmin(*cfg) {
			return fmt.Errorf("at least one administrator with a login method is required")
		}
		return nil
	})
}

func (s *Session) configureUser(words []string) error {
	if s.readOnly() && words[0] != "theme" {
		return fmt.Errorf("%w: administrator privilege required", errPermission)
	}
	switch words[0] {
	case "infobar":
		return s.configureInfobar(words[1:], s.name)
	case "email":
		return s.configureEmail(words)
	case "notify":
		return s.configureUserNotify(words[1:])
	case "theme":
		if len(words) != 2 {
			return fmt.Errorf("usage: theme flash:themes/<name>.theme")
		}
		name, err := theme.Path(words[1])
		if err != nil {
			return err
		}
		path := theme.Prefix + name
		if !s.loading {
			if _, err := s.themePalette(path); err != nil {
				return err
			}
		}
		return s.setUserTheme(path)
	case "privilege":
		if len(words) != 2 {
			return fmt.Errorf("usage: privilege admin|user|read-only")
		}
		role, err := resolve(words[1], []string{"admin", "user", "read-only"})
		if err != nil {
			return err
		}
		return s.updateUsers(func(cfg *model.Config) error {
			user := auth.FindUser(*cfg, s.name)
			if user == nil {
				return fmt.Errorf("user %q not found", s.name)
			}
			user.Privilege = model.Privilege(role)
			return nil
		})
	case "access-group":
		if len(words) != 2 {
			return fmt.Errorf(usageAccessGroup)
		}
		return s.addAccessGroup(words[1])
	case "password":
		if len(words) != 3 {
			return fmt.Errorf("usage: password | password encrypted <hash>")
		}
		if _, err := resolve(words[1], []string{"encrypted"}); err != nil {
			return err
		}
		if err := auth.ValidateHash(words[2]); err != nil {
			return err
		}
		return s.setPasswordHash(words[2])
	case "ssh-key":
		if len(words) < 2 {
			return fmt.Errorf("usage: ssh-key <public-key>")
		}
		key, err := auth.NormalizeKey(strings.Join(words[1:], " "))
		if err != nil {
			return err
		}
		return s.updateUsers(func(cfg *model.Config) error {
			user := auth.FindUser(*cfg, s.name)
			if user == nil {
				return fmt.Errorf("user %q not found", s.name)
			}
			for _, existing := range user.SSHKeys {
				if existing == key {
					return nil
				}
			}
			user.SSHKeys = append(user.SSHKeys, key)
			return nil
		})
	}
	return fmt.Errorf("unknown user setting %q", words[0])
}

// InfobarTop reports whether this session displays its infobar above the prompt.
func (s *Session) InfobarTop() bool {
	cfg := s.runtime.Running()
	if s.principal == "" {
		return cfg.ConsoleInfobarTop
	}
	user := auth.FindUser(cfg, s.principal)
	return user != nil && user.InfobarTop
}

func (s *Session) configureInfobar(args []string, name string) error {
	if len(args) == 0 {
		return fmt.Errorf(usageInfobar)
	}
	if word, err := resolve(args[0], []string{"top", "bottom", "due"}); err == nil && word == "due" {
		return s.configureInfobarDue(args[1:], name, true)
	}
	if len(args) != 1 {
		return fmt.Errorf(usageInfobar)
	}
	position, err := resolve(args[0], []string{"top", "bottom"})
	if err != nil {
		return fmt.Errorf(usageInfobar)
	}
	return s.runtime.Update(func(cfg *model.Config) error {
		if name == "" {
			cfg.ConsoleInfobarTop = position == "top"
			return nil
		}
		user := auth.FindUser(*cfg, name)
		if user == nil {
			return fmt.Errorf("user %q not found", name)
		}
		user.InfobarTop = position == "top"
		return nil
	})
}

func (s *Session) configureInfobarDue(rest []string, name string, show bool) error {
	usage := usageInfobar
	if !show {
		usage = "usage: no infobar due"
	}
	if show && len(rest) != 0 || !show && (len(rest) != 1 || !matchesKeyword(rest[0], "due")) {
		return errors.New(usage)
	}
	if name == "" {
		return fmt.Errorf("the due notice is only available to signed-in users")
	}
	return s.runtime.Update(func(cfg *model.Config) error {
		user := auth.FindUser(*cfg, name)
		if user == nil {
			return fmt.Errorf("user %q not found", name)
		}
		user.InfobarDueOff = !show
		return nil
	})
}

// SetPassword hashes a password entered through the interactive hidden prompt.
func (s *Session) SetPassword(password string) error {
	if s.mode != userMode || s.readOnly() {
		return fmt.Errorf("permission denied")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	before := s.runtime.Running()
	if err := s.setPasswordHash(hash); err != nil {
		return err
	}
	return s.changed(before, "")
}

func (s *Session) setPasswordHash(hash string) error {
	return s.updateUsers(func(cfg *model.Config) error {
		user := auth.FindUser(*cfg, s.name)
		if user == nil {
			return fmt.Errorf("user %q not found", s.name)
		}
		user.PasswordHash = hash
		return nil
	})
}

func (s *Session) setUserTheme(path string) error {
	restricted := s.readOnly()
	return s.runtime.Update(func(cfg *model.Config) error {
		user := auth.FindUser(*cfg, s.name)
		if user == nil {
			return fmt.Errorf("user %q not found", s.name)
		}
		if restricted && !strings.EqualFold(user.Name, s.principal) {
			return fmt.Errorf("%w: you can only edit your own user", errPermission)
		}
		user.Theme = path
		return nil
	})
}

func (s *Session) removeUserField(words []string) error {
	if len(words) == 0 {
		return fmt.Errorf("usage: no password | ssh-key <public-key> | access-group [<name>] | theme | email | notify time|timezone | infobar due")
	}
	field, err := resolve(words[0], []string{"password", "ssh-key", "access-group", "theme", "email", "notify", "infobar"})
	if err != nil {
		return err
	}
	if field == "infobar" {
		return s.configureInfobarDue(words[1:], s.name, false)
	}
	if field == "email" || field == "notify" {
		if s.readOnly() {
			return fmt.Errorf("%w: administrator privilege required", errPermission)
		}
		if field == "notify" {
			return s.removeUserNotify(words[1:])
		}
		if len(words) != 1 {
			return fmt.Errorf("usage: no email")
		}
		return s.updateCurrentUser(func(u *model.User) { u.Email = "" })
	}
	if field == "theme" {
		if len(words) != 1 {
			return fmt.Errorf("usage: no theme")
		}
		return s.setUserTheme("")
	}
	if s.readOnly() {
		return fmt.Errorf("%w: administrator privilege required", errPermission)
	}
	if field == "access-group" {
		return s.removeAccessGroup(words[1:])
	}
	if field == "password" {
		if len(words) != 1 {
			return fmt.Errorf("usage: no password")
		}
		return s.setPasswordHash("")
	}
	if len(words) < 2 {
		return fmt.Errorf("usage: no ssh-key <public-key>")
	}
	key, err := auth.NormalizeKey(strings.Join(words[1:], " "))
	if err != nil {
		return err
	}
	return s.updateUsers(func(cfg *model.Config) error {
		user := auth.FindUser(*cfg, s.name)
		if user == nil {
			return fmt.Errorf("user %q not found", s.name)
		}
		for i, existing := range user.SSHKeys {
			if existing == key {
				user.SSHKeys = append(user.SSHKeys[:i], user.SSHKeys[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("SSH key not found")
	})
}
