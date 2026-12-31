package model

// AnyProject matches every project in an access list entry.
const AnyProject = "any"

// AccessEntry is one numbered permit or deny rule of an access list.
type AccessEntry struct {
	Seq      int
	Permit   bool
	Project  string
	ReadOnly bool
}

// AccessList is a named, ordered set of project access rules.
type AccessList struct {
	Name    string
	Remark  string
	Entries []AccessEntry
}
