package notify

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

type fakeSender struct {
	sent []Message
	err  error
}

func (f *fakeSender) Send(_ context.Context, _ model.Notify, _ string, msg Message) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, msg)
	return nil
}

func testConfig() model.Config {
	cfg := model.Default()
	cfg.Notify = model.Notify{Enabled: true, Host: "smtp.example.com", From: "natt@example.com", Security: model.SMTPStartTLS, Time: "08:00", Timezone: "UTC"}
	cfg.Users = []model.User{{Name: "alice", Email: "alice@example.com"}, {Name: "bob", Email: "bob@example.com", NotifyOff: true}}
	cfg.Tasks = []model.Task{
		{ID: 1, Title: "Today", Assignee: "alice", Status: model.TaskPending, Priority: model.PriorityHigh, Due: "2026-03-10"},
		{ID: 2, Title: "Late", Owner: "alice", Status: model.TaskInProgress, Priority: model.PriorityNormal, Due: "2026-03-08"},
		{ID: 3, Title: "Done", Assignee: "alice", Status: model.TaskCompleted, Due: "2026-03-01"},
		{ID: 4, Title: "Future", Assignee: "alice", Status: model.TaskPending, Due: "2026-03-11"},
		{ID: 5, Title: "Reassigned", Owner: "alice", Assignee: "bob", Status: model.TaskPending, Due: "2026-03-10"},
	}
	return cfg
}

func TestDigest(t *testing.T) {
	cfg := testConfig()
	d := BuildDigest(cfg, cfg.Users[0], "2026-03-10")
	if len(d.Today) != 1 || d.Today[0].ID != 1 || len(d.Overdue) != 1 || d.Overdue[0].ID != 2 {
		t.Fatalf("unexpected digest %+v", d)
	}
	msg, ok := Compose("NATT", cfg.Users[0], d, "2026-03-10")
	if !ok || !strings.Contains(msg.Body, "2 days late") || msg.Subject != "[NATT] 1 due today, 1 overdue" {
		t.Fatalf("unexpected message %+v", msg)
	}
	if _, ok := Compose("NATT", cfg.Users[1], BuildDigest(cfg, model.User{Name: "nobody"}, "2026-03-10"), "2026-03-10"); ok {
		t.Fatal("empty digest produced a message")
	}
}

func TestSchedulerSendsOncePerDayAndRetries(t *testing.T) {
	cfg := testConfig()
	sender := &fakeSender{}
	state := filepath.Join(t.TempDir(), "state.json")
	newScheduler := func() *Scheduler {
		return &Scheduler{Config: func() model.Config { return cfg }, Sender: sender, Password: func() string { return "" }, StatePath: state}
	}
	at := func(h, m int) time.Time { return time.Date(2026, 3, 10, h, m, 0, 0, time.UTC) }
	s := newScheduler()
	s.Tick(context.Background(), at(7, 59))
	if len(sender.sent) != 0 {
		t.Fatal("sent before the scheduled time")
	}
	s.Tick(context.Background(), at(8, 0))
	s.Tick(context.Background(), at(9, 0))
	newScheduler().Tick(context.Background(), at(10, 0))
	if len(sender.sent) != 1 || sender.sent[0].To != "alice@example.com" {
		t.Fatalf("expected one digest for alice, got %+v", sender.sent)
	}
	next := time.Date(2026, 3, 11, 8, 0, 0, 0, time.UTC)
	cfg.Tasks[3].Due = "2026-03-11"
	newScheduler().Tick(context.Background(), next)
	if len(sender.sent) != 2 {
		t.Fatalf("expected a digest the next day, got %d", len(sender.sent))
	}

	sender.err = errors.New("down")
	failing := newScheduler()
	failing.Tick(context.Background(), next.AddDate(0, 0, 1))
	sender.err = nil
	failing.Tick(context.Background(), next.AddDate(0, 0, 1).Add(time.Minute))
	if len(sender.sent) != 2 {
		t.Fatal("retried before the backoff elapsed")
	}
	failing.Tick(context.Background(), next.AddDate(0, 0, 1).Add(11*time.Minute))
	if len(sender.sent) != 3 {
		t.Fatalf("expected retry after backoff, got %d", len(sender.sent))
	}
}

func TestSchedulerUserOverride(t *testing.T) {
	cfg := testConfig()
	cfg.Users[0].NotifyTime = "10:00"
	cfg.Users[0].NotifyTimezone = "Asia/Tokyo"
	sender := &fakeSender{}
	s := &Scheduler{Config: func() model.Config { return cfg }, Sender: sender, Password: func() string { return "" }}
	// 00:30 UTC is 09:30 in Tokyo, 20:30 UTC on the previous day is 05:30 there.
	s.Tick(context.Background(), time.Date(2026, 3, 10, 0, 30, 0, 0, time.UTC))
	if len(sender.sent) != 0 {
		t.Fatal("sent before the user's local time")
	}
	s.Tick(context.Background(), time.Date(2026, 3, 10, 1, 0, 0, 0, time.UTC))
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Body, "2026-03-10") {
		t.Fatalf("unexpected sends %+v", sender.sent)
	}
}
