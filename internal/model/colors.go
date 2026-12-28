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

var defaultColors = map[string]string{
	"prompt": "cyan", "keyword": "cyan", "heading": "cyan", "label": "cyan",
	"prompt-context": "bright-blue", "prompt-separator": "white", "prompt-project-name": "cyan", "prompt-parentheses": "white", "prompt-dirty": "yellow", "prompt-symbol": "green",
	"error": "red", "success": "green", "status-active": "cyan", "status-archived": "blue",
	"status-completed": "green", "status-in-progress": "yellow", "status-pending": "white",
	"task-id": "cyan", "priority-high": "red", "priority-normal": "yellow", "priority-low": "green",
	"due-overdue": "red", "due-today": "yellow", "due-future": "green",
}

// Colors holds shared presentation preferences. Empty overrides use defaults.
type Colors struct {
	Disabled  bool
	Overrides map[string]string
}

func ColorRoles() []string { return slices.Clone(colorRoles) }
func ColorNames() []string { return slices.Clone(colorNames) }

func (c Colors) Color(role string) string {
	if color := c.Overrides[role]; color != "" {
		return color
	}
	return defaultColors[role]
}
