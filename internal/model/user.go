package model

type Privilege string

const (
	PrivilegeAdmin    Privilege = "admin"
	PrivilegeReadOnly Privilege = "read-only"
)

type User struct {
	Name         string
	Privilege    Privilege
	PasswordHash string
	SSHKeys      []string
}
