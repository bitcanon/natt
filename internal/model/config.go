package model

import (
	"sort"
	"strings"
)

// Config contains the configuration shared by the shell and storage.
type Config struct {
	Version    string
	Hostname   string
	Projects   []Project
	Tags       []Tag
	Tasks      []Task
	NextTaskID int
}

// Default returns an empty configuration with the default hostname.
func Default() Config {
	return Config{Hostname: "NATT"}
}

// Clone returns an independent copy of the configuration.
func (c Config) Clone() Config {
	copy := c
	copy.Projects = append([]Project(nil), c.Projects...)
	copy.Tags = append([]Tag(nil), c.Tags...)
	copy.Tasks = append([]Task(nil), c.Tasks...)
	for i := range copy.Tasks {
		copy.Tasks[i].Tags = append([]string(nil), c.Tasks[i].Tags...)
	}
	return copy
}

// Normalize orders resources so equivalent configurations compare equally.
func (c *Config) Normalize() {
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
		sort.Slice(c.Tasks[i].Tags, func(a, b int) bool {
			return strings.ToLower(c.Tasks[i].Tags[a]) < strings.ToLower(c.Tasks[i].Tags[b])
		})
	}
	sort.Slice(c.Tasks, func(i, j int) bool { return c.Tasks[i].ID < c.Tasks[j].ID })
}
