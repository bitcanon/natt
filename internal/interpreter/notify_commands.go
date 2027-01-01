package interpreter

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
)

const (
	usageNotify     = "usage: notify on | notify smtp host|port|security|username|from <value> | notify time <HH:MM> | notify timezone <zone>"
	usageUserNotify = "usage: notify on|off | notify time <HH:MM> | notify timezone <zone>"
	usageNoNotify   = "usage: no notify on | smtp username | time | timezone"
	usageEmail      = "usage: email <address>"
)

func validSMTPHost(value string) error {
	if value == "" || len(value) > 253 || strings.ContainsAny(value, " \t\r\n/@\\") {
		return fmt.Errorf("invalid SMTP host %q", value)
	}
	return nil
}

func validSMTPUsername(value string) error {
	if value == "" || len(value) > 254 || strings.ContainsAny(value, "\r\n\x00") {
		return fmt.Errorf("invalid SMTP username")
	}
	return nil
}

// configureNotify handles the notify command in global configuration mode.
func (s *Session) configureNotify(words []string) error {
	if s.readOnly() {
		return fmt.Errorf("%w: administrator privilege required", errPermission)
	}
	if len(words) == 0 {
		return fmt.Errorf(usageNotify)
	}
	field, err := resolve(words[0], []string{"on", "smtp", "time", "timezone"})
	if err != nil {
		return fmt.Errorf(usageNotify)
	}
	args := words[1:]
	update := func(change func(*model.Notify)) error {
		return s.runtime.Update(func(c *model.Config) error { change(&c.Notify); return nil })
	}
	switch field {
	case "on":
		if len(args) != 0 {
			return fmt.Errorf("usage: notify on")
		}
		return update(func(n *model.Notify) { n.Enabled = true })
	case "time":
		if len(args) != 1 {
			return fmt.Errorf("usage: notify time <HH:MM>")
		}
		value, err := model.ParseClock(args[0])
		if err != nil {
			return err
		}
		return update(func(n *model.Notify) { n.Time = value })
	case "timezone":
		if len(args) != 1 {
			return fmt.Errorf("usage: notify timezone <zone>")
		}
		if _, err := model.LoadTimezone(args[0]); err != nil {
			return err
		}
		return update(func(n *model.Notify) { n.Timezone = args[0] })
	}
	const usageSMTP = "usage: notify smtp host|port|security|username|from <value>"
	if len(args) != 2 {
		return fmt.Errorf(usageSMTP)
	}
	setting, err := resolve(args[0], []string{"host", "port", "security", "username", "from"})
	if err != nil {
		return fmt.Errorf(usageSMTP)
	}
	value := args[1]
	switch setting {
	case "host":
		if err := validSMTPHost(value); err != nil {
			return err
		}
		return update(func(n *model.Notify) { n.Host = value })
	case "port":
		port, err := strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 || strings.Trim(value, "0123456789") != "" {
			return fmt.Errorf("SMTP port must be between 1 and 65535")
		}
		return update(func(n *model.Notify) { n.Port = port })
	case "security":
		var choices []string
		for _, security := range model.SMTPSecurities() {
			choices = append(choices, string(security))
		}
		mode, err := resolve(value, choices)
		if err != nil {
			return fmt.Errorf("SMTP security must be %s", strings.Join(choices, ", "))
		}
		return update(func(n *model.Notify) { n.Security = model.SMTPSecurity(mode) })
	case "username":
		if err := validSMTPUsername(value); err != nil {
			return err
		}
		return update(func(n *model.Notify) { n.Username = value })
	}
	if err := model.ValidEmail(value); err != nil {
		return err
	}
	return update(func(n *model.Notify) { n.From = value })
}

// removeNotify resets global notification settings to their defaults.
func (s *Session) removeNotify(words []string) error {
	if s.readOnly() {
		return fmt.Errorf("%w: administrator privilege required", errPermission)
	}
	if len(words) == 0 {
		return fmt.Errorf(usageNoNotify)
	}
	field, err := resolve(words[0], []string{"on", "smtp", "time", "timezone"})
	if err != nil {
		return fmt.Errorf(usageNoNotify)
	}
	if field == "smtp" {
		if len(words) != 2 {
			return fmt.Errorf("usage: no notify smtp username")
		}
		if _, err := resolve(words[1], []string{"username"}); err != nil {
			return fmt.Errorf("usage: no notify smtp username")
		}
	} else if len(words) != 1 {
		return fmt.Errorf("usage: no notify %s", field)
	}
	return s.runtime.Update(func(c *model.Config) error {
		switch field {
		case "on":
			c.Notify.Enabled = false
		case "smtp":
			c.Notify.Username = ""
		case "time":
			c.Notify.Time = model.DefaultNotifyTime
		case "timezone":
			c.Notify.Timezone = ""
		}
		return nil
	})
}

func (s *Session) updateCurrentUser(change func(*model.User)) error {
	return s.runtime.Update(func(cfg *model.Config) error {
		user := auth.FindUser(*cfg, s.name)
		if user == nil {
			return fmt.Errorf("user %q not found", s.name)
		}
		change(user)
		return nil
	})
}

// configureUserNotify handles notify in user mode, overriding the shared schedule.
func (s *Session) configureUserNotify(words []string) error {
	if len(words) == 0 {
		return fmt.Errorf(usageUserNotify)
	}
	field, err := resolve(words[0], []string{"on", "off", "time", "timezone"})
	if err != nil {
		return fmt.Errorf(usageUserNotify)
	}
	args := words[1:]
	switch field {
	case "on", "off":
		if len(args) != 0 {
			return fmt.Errorf("usage: notify %s", field)
		}
		return s.updateCurrentUser(func(u *model.User) { u.NotifyOff = field == "off" })
	case "time":
		if len(args) != 1 {
			return fmt.Errorf("usage: notify time <HH:MM>")
		}
		value, err := model.ParseClock(args[0])
		if err != nil {
			return err
		}
		return s.updateCurrentUser(func(u *model.User) { u.NotifyTime = value })
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: notify timezone <zone>")
	}
	if _, err := model.LoadTimezone(args[0]); err != nil {
		return err
	}
	return s.updateCurrentUser(func(u *model.User) { u.NotifyTimezone = args[0] })
}

func (s *Session) configureEmail(words []string) error {
	if len(words) != 2 {
		return fmt.Errorf(usageEmail)
	}
	if err := model.ValidEmail(words[1]); err != nil {
		return err
	}
	return s.updateCurrentUser(func(u *model.User) { u.Email = words[1] })
}

// removeUserNotify clears a personal notification override.
func (s *Session) removeUserNotify(words []string) error {
	const usage = "usage: no notify time | timezone"
	if len(words) != 1 {
		return fmt.Errorf(usage)
	}
	field, err := resolve(words[0], []string{"time", "timezone"})
	if err != nil {
		return fmt.Errorf(usage)
	}
	return s.updateCurrentUser(func(u *model.User) {
		if field == "time" {
			u.NotifyTime = ""
		} else {
			u.NotifyTimezone = ""
		}
	})
}
