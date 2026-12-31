package model

// TaskStatus is the lifecycle state of a task.
type TaskStatus string

const (
	TaskPending    TaskStatus = "pending"
	TaskInProgress TaskStatus = "in-progress"
	TaskCompleted  TaskStatus = "completed"
)

// TaskPriority is the priority shared by tasks and projects.
type TaskPriority string

const (
	PriorityLow    TaskPriority = "low"
	PriorityNormal TaskPriority = "normal"
	PriorityHigh   TaskPriority = "high"
)

// Task is an item of work. An empty Project denotes the implicit default.
// An empty Owner denotes a task that predates multi-user support; any
// non-read-only user may edit it.
type Task struct {
	ID            int
	Title         string
	Owner         string
	Assignee      string
	Project       string
	Tags          []string
	Status        TaskStatus
	Priority      TaskPriority
	Due           string
	CompletedDate string
	URL           string
	TicketID      string
	Notes         []string
}
