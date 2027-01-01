package notify

import (
	"context"
	"errors"
	"net"
	"net/mail"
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
	cfg.Notify = model.Notify{Enabled: true, SMTPEnabled: true, Host: "smtp.example.com", From: "natt@example.com", Security: model.SMTPStartTLS, Time: "08:00", Timezone: "UTC"}
	cfg.Users = []model.User{{Name: "alice", Email: "alice@example.com"}, {Name: "bob", Email: "bob@example.com", NotifyOff: true}}
	cfg.Tasks = []model.Task{
		{ID: 1, Title: "Today", Owner: "ALICE", Assignee: "alice", Status: model.TaskPending, Priority: model.PriorityHigh, Due: "2026-03-10"},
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
	if len(d.Today) != 2 || d.Today[0].ID != 1 || d.Today[1].ID != 5 || len(d.Overdue) != 1 || d.Overdue[0].ID != 2 {
		t.Fatalf("unexpected digest %+v", d)
	}
	msg, ok := Compose("NATT", cfg.Users[0], d, "2026-03-10")
	if !ok || !strings.Contains(msg.Body, "2 days overdue") || msg.Subject != "[NATT] 2 due today, 1 overdue" {
		t.Fatalf("unexpected message %+v", msg)
	}
	bob := BuildDigest(cfg, cfg.Users[1], "2026-03-10")
	if len(bob.Today) != 1 || bob.Today[0].ID != 5 {
		t.Fatalf("assignee did not receive shared task: %+v", bob)
	}
	if _, ok := Compose("NATT", cfg.Users[1], BuildDigest(cfg, model.User{Name: "nobody"}, "2026-03-10"), "2026-03-10"); ok {
		t.Fatal("empty digest produced a message")
	}
}

func TestComposeDailyBriefing(t *testing.T) {
	cfg := model.Config{Tasks: []model.Task{
		{ID: 7, Title: "Login screen", Project: "mobile-app", Owner: "bjorn", Priority: model.PriorityHigh, Due: "2027-01-01"},
		{ID: 15, Title: "Replace backup disk", Project: "homelab", Owner: "bjorn", Priority: model.PriorityNormal, Due: "2026-12-31"},
		{ID: 12, Title: "Fix payment timeout", Project: "mobile-app", Owner: "bjorn", Priority: model.PriorityHigh, Due: "2026-12-30"},
	}}
	user := model.User{Name: "bjorn", Email: "bjorn@example.com"}
	msg, ok := Compose("NATT", user, BuildDigest(cfg, user, "2027-01-01"), "2027-01-01")
	want := "NATT // DAILY BRIEFING\n" +
		"----------------------------------------\n\n" +
		"Hello bjorn,\n\n" +
		"[!] 2 OVERDUE   [>] 1 DUE TODAY\n\n" +
		"OVERDUE\n" +
		"  mobile-app\n" +
		"  #12 Fix payment timeout       HIGH\n" +
		"      Dec 30 · 2 days overdue\n\n" +
		"  homelab\n" +
		"  #15 Replace backup disk     NORMAL\n" +
		"      Dec 31 · 1 day overdue\n\n" +
		"DUE TODAY\n" +
		"  mobile-app\n" +
		"  #7  Login screen              HIGH\n" +
		"      Jan 01 · Today\n\n" +
		"----------------------------------------\n" +
		"Run \"show task <id>\" in NATT for details.\n\n" +
		"NATT // Stay on top of things.\n"
	if !ok || msg.Body != want {
		t.Fatalf("briefing:\n%s\nwant:\n%s", msg.Body, want)
	}
}

func TestComposeGroupsProjectsWithoutLosingTitles(t *testing.T) {
	user := model.User{Name: "bjorn", Email: "bjorn@example.com"}
	longTitle := "A long task title with unicode 字 that must remain complete"
	cfg := model.Config{Tasks: []model.Task{
		{ID: 1, Title: longTitle, Project: "Mobile-App", Owner: "bjorn", Priority: model.PriorityHigh, Due: "2027-01-01"},
		{ID: 2, Title: "Default task", Owner: "bjorn", Priority: model.PriorityNormal, Due: "2027-01-01"},
		{ID: 3, Title: "Another task", Project: "mobile-app", Owner: "bjorn", Priority: model.PriorityLow, Due: "2027-01-01"},
	}}
	msg, ok := Compose("NATT", user, BuildDigest(cfg, user, "2027-01-01"), "2027-01-01")
	if !ok || !strings.Contains(msg.Body, longTitle+"  HIGH") ||
		strings.Count(strings.ToLower(msg.Body), "  mobile-app\n") != 1 ||
		!strings.Contains(msg.Body, "  default\n") ||
		strings.Contains(msg.Body, "\nOVERDUE\n") {
		t.Fatalf("project grouping or task formatting: %q", msg.Body)
	}
	if strings.Index(msg.Body, "Another task") > strings.Index(msg.Body, "  default\n") {
		t.Fatalf("tasks from the same project were not grouped: %q", msg.Body)
	}
}

func TestSendTestDoesNotAffectDigestSchedule(t *testing.T) {
	cfg := testConfig()
	now := time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)
	cfg.Notify.Enabled = false
	cfg.Users[0].NotifyOff = true
	sender := &fakeSender{}
	if err := SendTest(context.Background(), sender, cfg, "", cfg.Users[0], now); err != nil {
		t.Fatal(err)
	}
	cfg.Notify.Enabled = true
	cfg.Users[0].NotifyOff = false
	s := &Scheduler{Config: func() model.Config { return cfg }, Sender: sender, Password: func() string { return "" }}
	s.Tick(context.Background(), now)
	if len(sender.sent) != 2 || sender.sent[0] != sender.sent[1] {
		t.Fatalf("test notification affected the scheduled digest: %+v", sender.sent)
	}
}

func TestSendTestTimezoneAndEmptyDigest(t *testing.T) {
	now := time.Date(2026, 3, 9, 15, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		name       string
		globalZone string
		userZone   string
		wantToday  bool
	}{
		{"global zone", "Asia/Tokyo", "", true},
		{"user override", "UTC", "Asia/Tokyo", true},
		{"override global", "Asia/Tokyo", "UTC", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig()
			cfg.Notify.Time = "00:00"
			cfg.Notify.Timezone = tc.globalZone
			cfg.Users[0].NotifyTimezone = tc.userZone
			cfg.Tasks = cfg.Tasks[:1]
			sender := &fakeSender{}
			if err := SendTest(context.Background(), sender, cfg, "", cfg.Users[0], now); err != nil {
				t.Fatal(err)
			}
			if len(sender.sent) != 1 {
				t.Fatalf("messages = %+v", sender.sent)
			}
			msg := sender.sent[0]
			if tc.wantToday {
				if !strings.Contains(msg.Body, "DUE TODAY\n") || !strings.Contains(msg.Body, "Mar 10 · Today") || !strings.Contains(msg.Body, "#1") {
					t.Fatalf("expected task due today: %+v", msg)
				}
			} else if !strings.Contains(msg.Subject, "all clear") || !strings.Contains(msg.Body, "[!] 0 OVERDUE   [>] 0 DUE TODAY") || !strings.Contains(msg.Body, "chill") {
				t.Fatalf("expected cheerful empty digest: %+v", msg)
			}
			s := &Scheduler{Config: func() model.Config { return cfg }, Sender: sender, Password: func() string { return "" }}
			s.Tick(context.Background(), now)
			if tc.wantToday {
				if len(sender.sent) != 2 || sender.sent[1] != msg {
					t.Fatalf("scheduled digest differs from test: %+v", sender.sent)
				}
			} else if len(sender.sent) != 1 {
				t.Fatalf("scheduler sent an empty digest: %+v", sender.sent)
			}
		})
	}
}

func TestSendTestValidatesSettings(t *testing.T) {
	cfg := testConfig()
	sender := &fakeSender{}
	for _, tc := range []struct {
		name string
		edit func(*model.Notify, *model.User)
		want string
	}{
		{"missing host", func(n *model.Notify, _ *model.User) { n.Host = "" }, "SMTP host"},
		{"missing sender", func(n *model.Notify, _ *model.User) { n.From = "" }, "sender"},
		{"missing recipient", func(_ *model.Notify, u *model.User) { u.Email = "" }, "no email"},
		{"invalid recipient", func(_ *model.Notify, u *model.User) { u.Email = "invalid" }, "invalid email"},
		{"missing password", func(n *model.Notify, _ *model.User) { n.Username = "mailer" }, "NATT_SMTP_PASSWORD"},
		{"disabled SMTP", func(n *model.Notify, _ *model.User) { n.SMTPEnabled = false }, "SMTP is disabled"},
		{"invalid sender name", func(n *model.Notify, _ *model.User) { n.FromName = "Bad\r\nBcc: attacker@example.com" }, "sender name"},
		{"invalid timezone", func(_ *model.Notify, u *model.User) { u.NotifyTimezone = "invalid/timezone" }, "timezone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings, user := cfg.Notify, cfg.Users[0]
			tc.edit(&settings, &user)
			testCfg := cfg
			testCfg.Notify = settings
			if err := SendTest(context.Background(), sender, testCfg, "", user, time.Now()); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("SendTest error = %v", err)
			}
		})
	}
	if len(sender.sent) != 0 {
		t.Fatal("invalid configuration reached the SMTP sender")
	}
}

func TestSMTPFromDisplayName(t *testing.T) {
	for _, tc := range []struct {
		name string
		want string
	}{
		{"", model.DefaultNotifyFromName},
		{"NATT, Team", "NATT, Team"},
		{"Meddelanden från NATT", "Meddelanden från NATT"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			settings := model.Notify{From: "natt@example.com", FromName: tc.name}
			raw := format(settings, Message{To: "alice@example.com", Subject: "Test", Body: "Hello\n"}, time.Now())
			message, err := mail.ReadMessage(strings.NewReader(string(raw)))
			if err != nil {
				t.Fatal(err)
			}
			from, err := mail.ParseAddress(message.Header.Get("From"))
			if err != nil || from.Name != tc.want || from.Address != settings.From {
				t.Fatalf("From = %+v, %v", from, err)
			}
		})
	}
	err := (SMTPSender{}).Send(context.Background(), model.Notify{
		SMTPEnabled: true, Host: "127.0.0.1", From: "natt@example.com",
		FromName: "Bad\r\nBcc: attacker@example.com",
	}, "", Message{To: "alice@example.com"})
	if err == nil || !strings.Contains(err.Error(), "sender name") {
		t.Fatalf("invalid sender name was not rejected before delivery: %v", err)
	}
}

func TestSMTPDisabledDoesNotSendOrMarkSchedule(t *testing.T) {
	cfg := testConfig()
	cfg.Notify.SMTPEnabled = false
	now := time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)
	sender := &fakeSender{}
	if err := SendTest(context.Background(), sender, cfg, "", cfg.Users[0], now); err == nil || !strings.Contains(err.Error(), "SMTP is disabled") {
		t.Fatalf("disabled SMTP test = %v", err)
	}
	s := &Scheduler{Config: func() model.Config { return cfg }, Sender: sender, Password: func() string { return "" }}
	s.Tick(context.Background(), now)
	if len(sender.sent) != 0 {
		t.Fatal("disabled SMTP sent a message")
	}
	cfg.Notify.SMTPEnabled = true
	s.Tick(context.Background(), now)
	if len(sender.sent) != 1 {
		t.Fatalf("disabled SMTP changed the schedule: %+v", sender.sent)
	}
}

func TestSMTPRespectsContextDeadline(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	release := make(chan struct{})
	defer close(release)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			defer conn.Close()
			select {
			case <-release:
			case <-time.After(3 * time.Second):
			}
		}
	}()
	settings := model.Notify{
		Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port,
		From: "natt@example.com", Security: model.SMTPNone, SMTPEnabled: true,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	err = SendTest(ctx, SMTPSender{}, model.Config{Hostname: "NATT", Notify: settings}, "", model.User{Name: "alice", Email: "alice@example.com"}, time.Now())
	if err == nil || time.Since(started) > 2*time.Second {
		t.Fatalf("SMTP did not respect context deadline: %v", err)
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
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Body, "Mar 10 · Today") {
		t.Fatalf("unexpected sends %+v", sender.sent)
	}
}
