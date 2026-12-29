package model

import "slices"

var colorRoles = []string{
	"prompt", "prompt-context", "prompt-separator", "prompt-project-name", "prompt-parentheses", "prompt-dirty", "prompt-symbol", "keyword", "heading", "label", "error", "success",
	"status-active", "status-archived", "status-completed", "status-in-progress", "status-pending",
	"task-id", "priority-high", "priority-normal", "priority-low", "due-overdue", "due-today", "due-future",
}

var colorNames = []string{
	"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
	"bright-black", "bright-red", "bright-green", "bright-yellow", "bright-blue", "bright-magenta", "bright-cyan", "bright-white",
}

// Colors is a runtime palette; it is not part of the persisted configuration.
type Colors struct {
	Palette map[string]string
}

func ColorRoles() []string { return slices.Clone(colorRoles) }
func ColorNames() []string { return slices.Clone(colorNames) }

// Color returns the selected color, or an empty string for uncolored output.
func (c Colors) Color(role string) string { return c.Palette[role] }
