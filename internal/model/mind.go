package model

import "time"

// MindType is what a captured mind entry represents.
type MindType string

const (
	MindTask    MindType = "task"
	MindWorry   MindType = "worry"
	MindIdea    MindType = "idea"
	MindThought MindType = "thought"
)

// MindStatus is the lifecycle state of a mind entry. Entries start in the
// inbox until the user has decided what they are.
type MindStatus string

const (
	MindInbox     MindStatus = "inbox"
	MindOpen      MindStatus = "open"
	MindDone      MindStatus = "done"
	MindResolved  MindStatus = "resolved"
	MindDismissed MindStatus = "dismissed"
)

// MindControl records how much influence the user has over an entry.
type MindControl string

const (
	ControlUnset     MindControl = ""
	ControlAct       MindControl = "act"
	ControlInfluence MindControl = "influence"
	ControlNone      MindControl = "none"
)

// MindActionable is a tri-state answer: not yet decided, yes, or no.
type MindActionable string

const (
	ActionableUnset MindActionable = ""
	ActionableYes   MindActionable = "yes"
	ActionableNo    MindActionable = "no"
)

// MindEntry is something that occupies the user's mind. It is private to its
// owner and is never part of the running configuration. TaskID links an entry
// to a regular task without replacing the original capture; zero means none.
type MindEntry struct {
	ID          int
	Title       string
	Description string
	Type        MindType
	Status      MindStatus
	Priority    TaskPriority
	Actionable  MindActionable
	Control     MindControl
	Due         string
	Notes       []string
	Tags        []string
	TaskID      int
	// Focus is the local date (YYYY-MM-DD) the entry was chosen as a daily
	// priority; it lapses on its own when the day ends.
	Focus       string
	CompletedAt time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// MindData is one user's complete Mind Management data set.
type MindData struct {
	NextID         int
	Entries        []MindEntry
	Checkins       []DailyCheckin
	NextRecoveryID int
	Recoveries     []RecoveryEntry
}

// DailyCheckin is an optional, informal note of how the day feels. Every
// level is 1 to 5 and 0 means not answered. It is a reflection aid, not a
// score or an assessment of any kind.
type DailyCheckin struct {
	Date     string
	Energy   int
	Overload int
	// The remaining levels describe the mental load in more detail.
	Noise           int
	Worry           int
	Procrastination int
	Perfectionism   int
	Exhaustion      int
	Recovery        int
	Note            string
}

// RecoveryType is the kind of recovery an entry records or plans.
type RecoveryType string

const (
	RecoveryBreak    RecoveryType = "break"
	RecoveryDowntime RecoveryType = "downtime"
	RecoveryStop     RecoveryType = "stop"
)

// RecoveryStatus says whether a recovery entry is still ahead or has happened.
type RecoveryStatus string

const (
	RecoveryPlanned RecoveryStatus = "planned"
	RecoveryTaken   RecoveryStatus = "taken"
)

// RecoveryEntry is a break, downtime, or a time to stop working. Time is a
// local HH:MM and Minutes is zero when no duration was given.
type RecoveryEntry struct {
	ID        int
	Date      string
	Type      RecoveryType
	Status    RecoveryStatus
	Time      string
	Minutes   int
	Note      string
	CreatedAt time.Time
}

// Clone returns a deep copy.
func (d MindData) Clone() MindData {
	d.Entries = append([]MindEntry(nil), d.Entries...)
	for i := range d.Entries {
		d.Entries[i].Notes = append([]string(nil), d.Entries[i].Notes...)
		d.Entries[i].Tags = append([]string(nil), d.Entries[i].Tags...)
	}
	d.Checkins = append([]DailyCheckin(nil), d.Checkins...)
	d.Recoveries = append([]RecoveryEntry(nil), d.Recoveries...)
	return d
}
