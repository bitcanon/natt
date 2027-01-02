package mind

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

const (
	// MaxCheckins and MaxRecoveries bound the data set.
	MaxCheckins   = 3700
	MaxRecoveries = 20000
	maxMinutes    = 24 * 60
)

// Scale names the wording used for a 1-5 level.
type Scale int

const (
	// ScaleEnergy runs from very low to excellent.
	ScaleEnergy Scale = iota
	// ScaleLoad runs from not at all to extremely.
	ScaleLoad
)

var scaleLabels = map[Scale][5]string{
	ScaleEnergy: {"Very low", "Low", "Moderate", "Good", "Excellent"},
	ScaleLoad:   {"Not at all", "Slightly", "Moderately", "Very", "Extremely"},
}

// Label returns the wording for level (1-5), or "-" when it was not answered.
func (s Scale) Label(level int) string {
	if level < 1 || level > 5 {
		return "-"
	}
	return scaleLabels[s][level-1]
}

// Dimension is one aspect of mental load that a check-in can describe.
type Dimension struct {
	Key      string
	Label    string
	Question string
	Scale    Scale
}

// Dimensions lists the optional detail questions in the order they are asked.
var Dimensions = []Dimension{
	{"noise", "Racing thoughts", "How noisy or racing do your thoughts feel?", ScaleLoad},
	{"worry", "Worry and overthinking", "How much are you worrying or overthinking?", ScaleLoad},
	{"procrastination", "Procrastination", "How much are you putting things off?", ScaleLoad},
	{"perfectionism", "Perfectionism", "How much is perfectionism getting in the way?", ScaleLoad},
	{"exhaustion", "Emotional exhaustion", "How emotionally drained do you feel?", ScaleLoad},
	{"recovery", "Recovery", "How recovered do you feel, physically and mentally?", ScaleEnergy},
}

// Level returns a pointer to the level for a dimension key, or nil.
func Level(c *model.DailyCheckin, key string) *int {
	switch key {
	case "energy":
		return &c.Energy
	case "overload":
		return &c.Overload
	case "noise":
		return &c.Noise
	case "worry":
		return &c.Worry
	case "procrastination":
		return &c.Procrastination
	case "perfectionism":
		return &c.Perfectionism
	case "exhaustion":
		return &c.Exhaustion
	case "recovery":
		return &c.Recovery
	}
	return nil
}

// ParseLevel accepts 1-5, or an empty answer meaning not answered (0).
func ParseLevel(word string) (int, error) {
	word = strings.TrimSpace(word)
	if word == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(word)
	if err != nil || n < 1 || n > 5 {
		return 0, fmt.Errorf("answer 1 to 5, or press Enter to skip")
	}
	return n, nil
}

func stamp(now time.Time) time.Time { return now.UTC().Truncate(time.Second) }

// RecordCheckin saves c for c.Date, replacing an earlier check-in that day.
func RecordCheckin(d *model.MindData, c model.DailyCheckin) error {
	if _, err := time.Parse(time.DateOnly, c.Date); err != nil {
		return fmt.Errorf("invalid check-in date %q", c.Date)
	}
	answered := false
	for _, key := range append([]string{"energy", "overload"}, dimensionKeys()...) {
		level := *Level(&c, key)
		if level < 0 || level > 5 {
			return fmt.Errorf("%s must be 1 to 5", key)
		}
		answered = answered || level != 0
	}
	note, err := CleanText(c.Note)
	if err != nil {
		return err
	}
	c.Note = note
	if !answered && note == "" {
		return errors.New("nothing to record")
	}
	for i := range d.Checkins {
		if d.Checkins[i].Date == c.Date {
			d.Checkins[i] = c
			return nil
		}
	}
	if len(d.Checkins) >= MaxCheckins {
		return fmt.Errorf("check-in history is full (%d days)", MaxCheckins)
	}
	d.Checkins = append(d.Checkins, c)
	sort.SliceStable(d.Checkins, func(i, j int) bool { return d.Checkins[i].Date < d.Checkins[j].Date })
	return nil
}

func dimensionKeys() []string {
	keys := make([]string, len(Dimensions))
	for i, dim := range Dimensions {
		keys[i] = dim.Key
	}
	return keys
}

// CheckinOn returns the check-in for date, if there is one.
func CheckinOn(d model.MindData, date string) (model.DailyCheckin, bool) {
	for _, c := range d.Checkins {
		if c.Date == date {
			return c, true
		}
	}
	return model.DailyCheckin{}, false
}

// ParseClock validates a local HH:MM time and returns it zero-padded.
func ParseClock(word string) (string, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(word))
	if err != nil {
		return "", fmt.Errorf("invalid time %q; use HH:MM", word)
	}
	return t.Format("15:04"), nil
}

// AddRecovery stores a recovery entry and assigns its ID. Planning a stop time
// replaces any earlier stop time for the same day, since there is only one.
func AddRecovery(d *model.MindData, r model.RecoveryEntry, now time.Time) (model.RecoveryEntry, error) {
	switch r.Type {
	case model.RecoveryBreak, model.RecoveryDowntime, model.RecoveryStop:
	default:
		return model.RecoveryEntry{}, fmt.Errorf("invalid recovery type %q", r.Type)
	}
	switch r.Status {
	case model.RecoveryPlanned, model.RecoveryTaken:
	default:
		return model.RecoveryEntry{}, fmt.Errorf("invalid recovery status %q", r.Status)
	}
	if r.Minutes < 0 || r.Minutes > maxMinutes {
		return model.RecoveryEntry{}, fmt.Errorf("duration must be between 1 and %d minutes", maxMinutes)
	}
	if r.Time != "" {
		var err error
		if r.Time, err = ParseClock(r.Time); err != nil {
			return model.RecoveryEntry{}, err
		}
	}
	if r.Status == model.RecoveryPlanned && r.Time == "" {
		return model.RecoveryEntry{}, errors.New("a planned entry needs a time")
	}
	note, err := CleanText(r.Note)
	if err != nil {
		return model.RecoveryEntry{}, err
	}
	r.Note = note
	if r.Type == model.RecoveryStop {
		kept := d.Recoveries[:0]
		for _, old := range d.Recoveries {
			if old.Type != model.RecoveryStop || old.Date != r.Date {
				kept = append(kept, old)
			}
		}
		d.Recoveries = kept
	}
	if len(d.Recoveries) >= MaxRecoveries {
		return model.RecoveryEntry{}, fmt.Errorf("recovery history is full (%d entries)", MaxRecoveries)
	}
	d.NextRecoveryID = max(d.NextRecoveryID, 1)
	for _, old := range d.Recoveries {
		d.NextRecoveryID = max(d.NextRecoveryID, old.ID+1)
	}
	r.ID = d.NextRecoveryID
	d.NextRecoveryID++
	r.CreatedAt = stamp(now)
	d.Recoveries = append(d.Recoveries, r)
	return r, nil
}

func findRecovery(d *model.MindData, id int) *model.RecoveryEntry {
	for i := range d.Recoveries {
		if d.Recoveries[i].ID == id {
			return &d.Recoveries[i]
		}
	}
	return nil
}

// MarkTaken records that a planned break or stop has happened.
func MarkTaken(d *model.MindData, id int) error {
	r := findRecovery(d, id)
	if r == nil || r.Status != model.RecoveryPlanned {
		return fmt.Errorf("no planned recovery entry %d", id)
	}
	r.Status = model.RecoveryTaken
	return nil
}

// RemoveRecovery deletes a recovery entry.
func RemoveRecovery(d *model.MindData, id int) error {
	for i := range d.Recoveries {
		if d.Recoveries[i].ID == id {
			d.Recoveries = append(d.Recoveries[:i], d.Recoveries[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("recovery entry %d not found", id)
}

// RecoveryOn returns the recovery entries for date, ordered by time then ID.
func RecoveryOn(d model.MindData, date string) []model.RecoveryEntry {
	var list []model.RecoveryEntry
	for _, r := range d.Recoveries {
		if r.Date == date {
			list = append(list, r)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Time != list[j].Time {
			return list[i].Time < list[j].Time
		}
		return list[i].ID < list[j].ID
	})
	return list
}

// BreaksTaken counts breaks and downtime that actually happened on date.
func BreaksTaken(d model.MindData, date string) int {
	n := 0
	for _, r := range RecoveryOn(d, date) {
		if r.Status == model.RecoveryTaken && r.Type != model.RecoveryStop {
			n++
		}
	}
	return n
}

// Reminders returns gentle messages for planned items whose time has come.
// Nothing is returned for items already marked as taken.
func Reminders(d model.MindData, now time.Time) []string {
	var messages []string
	clock := now.Format("15:04")
	for _, r := range RecoveryOn(d, Date(now)) {
		if r.Status != model.RecoveryPlanned || r.Time > clock {
			continue
		}
		if r.Type == model.RecoveryStop {
			messages = append(messages, fmt.Sprintf("It is past %s, your time to stop working. Rest is part of the work.", r.Time))
		} else {
			messages = append(messages, fmt.Sprintf("Your break planned for %s is due; mark it with: recovery taken %d.", r.Time, r.ID))
		}
	}
	return messages
}
