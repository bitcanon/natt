package model

import (
	"sort"
	"strings"
)

// Config contains the configuration shared by the shell and storage.
type Config struct {
	Version           string
	Hostname          string
	ConsoleInfobarTop bool
	SSHMaxSessions    int
	Logging           Logging
	Notify            Notify
	Theme             string
	Projects          []Project
	Tags              []Tag
	Tasks             []Task
	Users             []User
	AccessLists       []AccessList
	NextTaskID        int
}

const DefaultSSHMaxSessions = 4
const MaxSSHMaxSessions = 64

// Default returns an empty configuration with the default hostname.
func Default() Config {
	c := Config{Hostname: "NATT"}
	c.Normalize()
	return c
}

// Clone returns an independent copy of the configuration.
func (c Config) Clone() Config {
	copy := c
	copy.Projects = append([]Project(nil), c.Projects...)
	copy.Tags = append([]Tag(nil), c.Tags...)
	copy.Tasks = append([]Task(nil), c.Tasks...)
	copy.Users = append([]User(nil), c.Users...)
	copy.AccessLists = append([]AccessList(nil), c.AccessLists...)
	for i := range copy.Tasks {
		copy.Tasks[i].Tags = append([]string(nil), c.Tasks[i].Tags...)
		copy.Tasks[i].Notes = append([]string(nil), c.Tasks[i].Notes...)
	}
	for i := range copy.Users {
		copy.Users[i].SSHKeys = append([]string(nil), c.Users[i].SSHKeys...)
		copy.Users[i].AccessGroups = append([]string(nil), c.Users[i].AccessGroups...)
	}
	for i := range copy.AccessLists {
		copy.AccessLists[i].Entries = append([]AccessEntry(nil), c.AccessLists[i].Entries...)
	}
	return copy
}

// Normalize orders resources so equivalent configurations compare equally.
func (c *Config) Normalize() {
	c.Logging.Normalize()
	c.Notify.Normalize()
	if c.SSHMaxSessions == 0 {
		c.SSHMaxSessions = DefaultSSHMaxSessions
	}
	if c.Hostname == "" {
		c.Hostname = "NATT"
	}
	if len(c.Projects) == 0 {
		c.Projects = nil
	}
	if len(c.Tags) == 0 {
		c.Tags = nil
	}
	if len(c.Tasks) == 0 {
		c.Tasks = nil
	}
	if len(c.Users) == 0 {
		c.Users = nil
	}
	sort.Slice(c.Projects, func(i, j int) bool {
		return strings.ToLower(c.Projects[i].Name) < strings.ToLower(c.Projects[j].Name)
	})
	sort.Slice(c.Tags, func(i, j int) bool {
		return strings.ToLower(c.Tags[i].Name) < strings.ToLower(c.Tags[j].Name)
	})
	for i := range c.Tasks {
		if len(c.Tasks[i].Tags) == 0 {
			c.Tasks[i].Tags = nil
		}
		if len(c.Tasks[i].Notes) == 0 {
			c.Tasks[i].Notes = nil
		}
		sort.Slice(c.Tasks[i].Tags, func(a, b int) bool {
			return strings.ToLower(c.Tasks[i].Tags[a]) < strings.ToLower(c.Tasks[i].Tags[b])
		})
	}
	sort.Slice(c.Tasks, func(i, j int) bool { return c.Tasks[i].ID < c.Tasks[j].ID })
	sort.Slice(c.Users, func(i, j int) bool {
		return strings.ToLower(c.Users[i].Name) < strings.ToLower(c.Users[j].Name)
	})
	for i := range c.Users {
		if len(c.Users[i].SSHKeys) == 0 {
			c.Users[i].SSHKeys = nil
		}
		sort.Strings(c.Users[i].SSHKeys)
		if len(c.Users[i].AccessGroups) == 0 {
			c.Users[i].AccessGroups = nil
		}
	}
	if len(c.AccessLists) == 0 {
		c.AccessLists = nil
	}
	sort.Slice(c.AccessLists, func(i, j int) bool {
		return strings.ToLower(c.AccessLists[i].Name) < strings.ToLower(c.AccessLists[j].Name)
	})
	for i := range c.AccessLists {
		if len(c.AccessLists[i].Entries) == 0 {
			c.AccessLists[i].Entries = nil
		}
		sort.Slice(c.AccessLists[i].Entries, func(a, b int) bool {
			return c.AccessLists[i].Entries[a].Seq < c.AccessLists[i].Entries[b].Seq
		})
	}
}
