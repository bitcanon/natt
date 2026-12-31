package model

// ProjectStatus is the lifecycle state of a project.
type ProjectStatus string

const (
	ProjectActive    ProjectStatus = "active"
	ProjectCompleted ProjectStatus = "completed"
	ProjectArchived  ProjectStatus = "archived"
)

// Project is a named group of future tasks.
type Project struct {
	Name        string
	Description string
	Status      ProjectStatus
	Color       string
	Owner       string
	Priority    TaskPriority
	Due         string
	URL         string
}
