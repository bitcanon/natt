package model

import (
	"fmt"
	"net/mail"
	"strings"
	"time"
	_ "time/tzdata" // IANA zones must resolve on hosts without a zoneinfo database.
	"unicode"
	"unicode/utf8"
)

// SMTPSecurity selects how the SMTP connection is protected.
type SMTPSecurity string

const (
	SMTPStartTLS SMTPSecurity = "starttls"
	SMTPTLS      SMTPSecurity = "tls"
	SMTPNone     SMTPSecurity = "none"
)

const (
	DefaultNotifyTime     = "08:00"
	DefaultNotifyFromName = "NATT Notification"
)

// SMTPSecurities lists the supported security modes.
func SMTPSecurities() []SMTPSecurity { return []SMTPSecurity{SMTPStartTLS, SMTPTLS, SMTPNone} }

// Notify configures the daily e-mail digest. The SMTP password is never part
// of the configuration; the server reads it from the environment.
type Notify struct {
	Enabled     bool
	SMTPEnabled bool
	Host        string
	Port        int
	Security    SMTPSecurity
	Username    string
	From        string
	FromName    string
	// Time is the local HH:MM send time; Timezone is an IANA name, where
	// empty means the server's local zone.
	Time     string
	Timezone string
}

// Normalize fills defaults so equivalent settings compare equally.
func (n *Notify) Normalize() {
	if n.Security == "" {
		n.Security = SMTPStartTLS
	}
	if n.Time == "" {
		n.Time = DefaultNotifyTime
	}
	if n.FromName == "" {
		n.FromName = DefaultNotifyFromName
	}
}

// EffectiveFromName returns the configured sender name or its default.
func (n Notify) EffectiveFromName() string {
	if n.FromName == "" {
		return DefaultNotifyFromName
	}
	return n.FromName
}

// EffectivePort returns the configured port or the default for the security mode.
func (n Notify) EffectivePort() int {
	if n.Port != 0 {
		return n.Port
	}
	switch n.Security {
	case SMTPTLS:
		return 465
	case SMTPNone:
		return 25
	}
	return 587
}

// ValidEmail reports whether value is a bare e-mail address.
func ValidEmail(value string) error {
	addr, err := mail.ParseAddress(value)
	if err != nil || addr.Address != value || addr.Name != "" || len(value) > 254 {
		return fmt.Errorf("invalid e-mail address %q", value)
	}
	return nil
}

// ValidFromName validates a display name for an e-mail From header.
func ValidFromName(value string) error {
	if len(value) > 255 || strings.TrimSpace(value) == "" || !utf8.ValidString(value) ||
		strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return fmt.Errorf("invalid SMTP sender name")
	}
	return nil
}

// ParseClock validates an HH:MM time of day.
func ParseClock(value string) (string, error) {
	parsed, err := time.Parse("15:04", value)
	if err != nil || parsed.Format("15:04") != value {
		return "", fmt.Errorf("invalid time %q; use HH:MM (24-hour)", value)
	}
	return value, nil
}

// LoadTimezone resolves an IANA zone name; empty means the local zone.
func LoadTimezone(name string) (*time.Location, error) {
	if name == "" {
		return time.Local, nil
	}
	if strings.EqualFold(name, "local") {
		return nil, fmt.Errorf("invalid timezone %q; use an IANA name such as Europe/Stockholm", name)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("unknown timezone %q; use an IANA name such as Europe/Stockholm", name)
	}
	return loc, nil
}
