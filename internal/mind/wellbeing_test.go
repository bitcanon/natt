package mind

import (
	"strings"
	"testing"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

func TestCheckinRoundTripAndReplace(t *testing.T) {
	var d model.MindData
	c := model.DailyCheckin{Date: "2027-01-02", Energy: 3, Overload: 4, Worry: 5, Recovery: 2, Note: "  long \"week\" "}
	if err := RecordCheckin(&d, c); err != nil {
		t.Fatal(err)
	}
	if err := RecordCheckin(&d, model.DailyCheckin{Date: "2027-01-01", Energy: 1}); err != nil {
		t.Fatal(err)
	}
	c.Energy = 5
	if err := RecordCheckin(&d, c); err != nil || len(d.Checkins) != 2 || d.Checkins[0].Date != "2027-01-01" {
		t.Fatalf("replace: %+v, %v", d.Checkins, err)
	}
	got, err := Parse(strings.NewReader(Format(d)))
	if err != nil || len(got.Checkins) != 2 || got.Checkins[1].Energy != 5 || got.Checkins[1].Note != `long "week"` || got.Checkins[1].Worry != 5 || got.Checkins[1].Recovery != 2 {
		t.Fatalf("round trip: %+v, %v", got.Checkins, err)
	}
	if c, ok := CheckinOn(got, "2027-01-01"); !ok || c.Energy != 1 {
		t.Fatalf("lookup: %+v %v", c, ok)
	}
	for name, bad := range map[string]model.DailyCheckin{
		"empty":    {Date: "2027-01-02"},
		"range":    {Date: "2027-01-02", Energy: 6},
		"negative": {Date: "2027-01-02", Noise: -1},
		"date":     {Date: "soon", Energy: 1},
		"control":  {Date: "2027-01-02", Note: "a\x00b"},
	} {
		if err := RecordCheckin(&d, bad); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestParseLevelAndLabels(t *testing.T) {
	for word, want := range map[string]int{"": 0, " 3 ": 3, "5": 5} {
		if got, err := ParseLevel(word); err != nil || got != want {
			t.Errorf("%q: %d, %v", word, got, err)
		}
	}
	for _, word := range []string{"0", "6", "x"} {
		if _, err := ParseLevel(word); err == nil {
			t.Errorf("%q accepted", word)
		}
	}
	if ScaleEnergy.Label(3) != "Moderate" || ScaleLoad.Label(4) != "Very" || ScaleLoad.Label(0) != "-" {
		t.Fatal("labels")
	}
}

func TestRecovery(t *testing.T) {
	var d model.MindData
	at := time.Date(2027, 1, 2, 17, 30, 0, 0, time.UTC)
	stop, err := AddRecovery(&d, model.RecoveryEntry{Date: "2027-01-02", Type: model.RecoveryStop, Status: model.RecoveryPlanned, Time: "17:00"}, at)
	if err != nil || stop.ID != 1 {
		t.Fatalf("%+v, %v", stop, err)
	}
	// Only one stop time per day.
	stop, err = AddRecovery(&d, model.RecoveryEntry{Date: "2027-01-02", Type: model.RecoveryStop, Status: model.RecoveryPlanned, Time: "9:05"}, at)
	if err != nil || stop.ID != 2 || stop.Time != "09:05" || len(d.Recoveries) != 1 {
		t.Fatalf("stop replace: %+v, %+v, %v", stop, d.Recoveries, err)
	}
	if _, err := AddRecovery(&d, model.RecoveryEntry{Date: "2027-01-02", Type: model.RecoveryBreak, Status: model.RecoveryTaken, Minutes: 10, Note: "walk"}, at); err != nil {
		t.Fatal(err)
	}
	planned, err := AddRecovery(&d, model.RecoveryEntry{Date: "2027-01-02", Type: model.RecoveryBreak, Status: model.RecoveryPlanned, Time: "12:00", Minutes: 20}, at)
	if err != nil {
		t.Fatal(err)
	}
	if n := BreaksTaken(d, "2027-01-02"); n != 1 {
		t.Fatalf("breaks taken = %d", n)
	}
	if got := Reminders(d, at); len(got) != 2 || !strings.Contains(got[0], "stop working") {
		t.Fatalf("reminders: %v", got)
	}
	if got := Reminders(d, at.Add(-10*time.Hour)); len(got) != 0 {
		t.Fatalf("early reminders: %v", got)
	}
	if err := MarkTaken(&d, planned.ID); err != nil || BreaksTaken(d, "2027-01-02") != 2 || len(Reminders(d, at)) != 1 {
		t.Fatalf("mark taken: %v", err)
	}
	if MarkTaken(&d, planned.ID) == nil {
		t.Fatal("taken twice")
	}
	got, err := Parse(strings.NewReader(Format(d)))
	if err != nil || len(got.Recoveries) != 3 || got.NextRecoveryID != d.NextRecoveryID {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
	if list := RecoveryOn(got, "2027-01-02"); list[0].Time != "" || list[1].Time != "09:05" || list[0].Note != "walk" {
		t.Fatalf("order: %+v", list)
	}
	if err := RemoveRecovery(&d, 99); err == nil {
		t.Fatal("missing entry removed")
	}
	if err := RemoveRecovery(&d, planned.ID); err != nil || len(d.Recoveries) != 2 {
		t.Fatal(err)
	}
	for name, bad := range map[string]model.RecoveryEntry{
		"type":     {Date: "2027-01-02", Type: "nap", Status: model.RecoveryTaken},
		"minutes":  {Date: "2027-01-02", Type: model.RecoveryBreak, Status: model.RecoveryTaken, Minutes: 2000},
		"time":     {Date: "2027-01-02", Type: model.RecoveryBreak, Status: model.RecoveryPlanned, Time: "25:00"},
		"no time":  {Date: "2027-01-02", Type: model.RecoveryBreak, Status: model.RecoveryPlanned},
		"negative": {Date: "2027-01-02", Type: model.RecoveryBreak, Status: model.RecoveryTaken, Minutes: -1},
	} {
		if _, err := AddRecovery(&d, bad, at); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestParseRejectsBadWellbeing(t *testing.T) {
	const header = "! natt-mind version 3\n"
	for name, text := range map[string]string{
		"level":     header + "checkin 2027-01-02\n energy 9\n!\n",
		"dup":       header + "checkin 2027-01-02\n energy 1\n!\ncheckin 2027-01-02\n energy 2\n!\n",
		"unknown":   header + "checkin 2027-01-02\n mood 1\n!\n",
		"recovery":  header + "recovery 1\n date 2027-01-02\n!\n",
		"minutes":   header + "recovery 1\n date 2027-01-02\n type break\n status taken\n minutes 0\n!\n",
		"dup-recov": header + "recovery 1\n date 2027-01-02\n type break\n status taken\n!\nrecovery 1\n date 2027-01-02\n type break\n status taken\n!\n",
	} {
		if _, err := Parse(strings.NewReader(text)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
