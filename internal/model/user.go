package model

type Privilege string

const (
	PrivilegeAdmin    Privilege = "admin"
	PrivilegeUser     Privilege = "user"
	PrivilegeReadOnly Privilege = "read-only"
)

type User struct {
	Name         string
	Privilege    Privilege
	PasswordHash string
	SSHKeys      []string
	// AccessGroups names the access lists that grant project access, in order.
	AccessGroups []string
	// Theme is a personal flash theme path; empty uses the shared theme.
	Theme      string
	InfobarTop bool
	// InfobarDueOff hides the personal overdue and due-today count from the infobar.
	InfobarDueOff bool
	// Email receives the daily digest. NotifyOff opts out; NotifyTime and
	// NotifyTimezone override the shared schedule when non-empty.
	Email          string
	NotifyOff      bool
	NotifyTime     string
	NotifyTimezone string
}
