package model

import "slices"

var colorNames = []string{
	"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
	"bright-black", "bright-red", "bright-green", "bright-yellow", "bright-blue", "bright-magenta", "bright-cyan", "bright-white",
}

// Colors is a runtime palette; it is not part of the persisted configuration.
type Colors struct {
	Palette map[string]string
}

func ColorNames() []string { return slices.Clone(colorNames) }

// Color returns the selected color, or an empty string for uncolored output.
// Roles never fall back to another role; omitted roles stay uncolored.
func (c Colors) Color(role string) string { return c.Palette[role] }
