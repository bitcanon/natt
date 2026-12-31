package auth

import (
	"strings"

	"github.com/bitcanon/natt/internal/model"
)

// DefaultProject names the unassigned-task project, which is open to everyone.
const DefaultProject = "default"

// Access is the level of project access granted to a user.
type Access int

const (
	AccessNone Access = iota
	AccessRead
	AccessWrite
)

// Decision explains how a project access level was reached.
type Decision struct {
	Access Access
	// List and Seq identify the matching entry; both are empty for built-in rules.
	List   string
	Seq    int
	Reason string
}

// FindAccessList returns the named access list, ignoring case.
func FindAccessList(cfg model.Config, name string) *model.AccessList {
	for i := range cfg.AccessLists {
		if strings.EqualFold(cfg.AccessLists[i].Name, name) {
			return &cfg.AccessLists[i]
		}
	}
	return nil
}

// EvaluateProject resolves a user's access to a project. Administrators and
// the default project are always fully accessible; otherwise the user's access
// groups are searched in order and the first matching entry wins, ending in an
// implicit deny.
func EvaluateProject(cfg model.Config, user model.User, project string) Decision {
	if user.Privilege == model.PrivilegeAdmin {
		return Decision{Access: AccessWrite, Reason: "administrator"}
	}
	if project == "" || strings.EqualFold(project, DefaultProject) {
		return Decision{Access: AccessWrite, Reason: "default project"}
	}
	for _, group := range user.AccessGroups {
		list := FindAccessList(cfg, group)
		if list == nil {
			continue
		}
		for _, entry := range list.Entries {
			if !strings.EqualFold(entry.Project, model.AnyProject) && !strings.EqualFold(entry.Project, project) {
				continue
			}
			decision := Decision{List: list.Name, Seq: entry.Seq}
			switch {
			case !entry.Permit:
				decision.Reason = "deny"
			case entry.ReadOnly:
				decision.Access, decision.Reason = AccessRead, "permit read-only"
			default:
				decision.Access, decision.Reason = AccessWrite, "permit"
			}
			return decision
		}
	}
	return Decision{Reason: "implicit deny"}
}
