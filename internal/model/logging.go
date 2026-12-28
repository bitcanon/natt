package model

import "slices"

const (
	MinLogSize     = 4096
	DefaultLogSize = 1048576
	MaxLogSize     = 16777216
)

var loggingLevels = []string{"emergencies", "alerts", "critical", "errors", "warnings", "notifications", "informational", "debugging"}

// LoggingLevels returns the supported severity levels in severity order.
func LoggingLevels() []string {
	return slices.Clone(loggingLevels)
}

// LoggingSeverity returns the numeric severity for a level.
func LoggingSeverity(level string) (int, bool) {
	for severity, name := range loggingLevels {
		if name == level {
			return severity, true
		}
	}
	return 0, false
}

// Logging configures the persistent event buffer.
type Logging struct {
	Disabled bool
	Level    string
	Size     int
}

func (l *Logging) Normalize() {
	if l.Level == "" {
		l.Level = "informational"
	}
	if l.Size == 0 {
		l.Size = DefaultLogSize
	}
}
