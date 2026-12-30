package model

import "slices"

var colorRoles = []string{
	"prompt", "prompt-context", "prompt-separator", "prompt-project-name", "prompt-parentheses", "prompt-dirty", "prompt-shared", "prompt-symbol", "keyword", "heading", "label", "error", "success",
	"status-active", "status-archived", "status-completed", "status-in-progress", "status-pending",
	"task-id", "priority-high", "priority-normal", "priority-low", "due-overdue", "due-today", "due-future",
	"file-size", "file-date", "file-time", "file-name", "directory-name",
	"chat-time", "chat-user", "chat-separator",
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
func (c Colors) Color(role string) string {
	if color, ok := c.Palette[role]; ok {
		return color
	}
	switch role {
	case "prompt-shared":
		return c.Palette["prompt-dirty"]
	case "file-size", "file-date", "file-time":
		return c.Palette["label"]
	case "file-name":
		return c.Palette["keyword"]
	case "directory-name":
		return c.Palette["heading"]
	case "chat-time":
		return c.Color("file-time")
	case "chat-user":
		return c.Color("prompt-shared")
	case "chat-separator":
		if len(c.Palette) > 0 {
			return "white"
		}
		return ""
	default:
		return ""
	}
}
