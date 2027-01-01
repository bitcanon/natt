package interpreter

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bitcanon/natt/internal/model"
	"github.com/bitcanon/natt/internal/notify"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

type notificationTestSender struct {
	messages []notify.Message
	password string
	err      error
	started  chan struct{}
	release  chan struct{}
}

func (s *notificationTestSender) Send(ctx context.Context, _ model.Notify, password string, message notify.Message) error {
	if s.started != nil {
		close(s.started)
		select {
		case <-s.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.password = password
	s.messages = append(s.messages, message)
	return s.err
}

func TestNotificationAuthorizationAndCompletion(t *testing.T) {
	cfg := model.Default()
	cfg.Notify = model.Notify{Host: "smtp.example.com", From: "sender@example.com", Username: "mailer", SMTPEnabled: true}
	cfg.Users = []model.User{
		{Name: "admin", Privilege: model.PrivilegeAdmin, Email: "admin@example.com"},
		{Name: "alice", Privilege: model.PrivilegeUser, Email: "alice@example.com", NotifyOff: true},
		{Name: "bob", Privilege: model.PrivilegeReadOnly, Email: "bob@example.com"},
	}
	cfg.Tasks = []model.Task{
		{ID: 1, Title: "Alice task", Assignee: "alice", Status: model.TaskPending, Due: "2000-01-01"},
		{ID: 2, Title: "Bob task", Assignee: "bob", Status: model.TaskPending, Due: "2000-01-01"},
		{ID: 3, Title: "Shared task", Owner: "alice", Assignee: "bob", Status: model.TaskPending, Due: "2000-01-01"},
	}
	state := nruntime.New(cfg)
	sender := &notificationTestSender{}
	t.Setenv("NATT_SMTP_PASSWORD", "test-password")
	admin := New(state, "test")
	admin.notifySender = sender
	if err := admin.SetRemoteUser("admin"); err != nil {
		t.Fatal(err)
	}
	user := New(state, "test")
	user.notifySender = sender
	if err := user.SetRemoteUser("alice"); err != nil {
		t.Fatal(err)
	}
	viewer := New(state, "test")
	viewer.notifySender = sender
	if err := viewer.SetRemoteUser("bob"); err != nil {
		t.Fatal(err)
	}
	if got := user.Status().Text; !strings.Contains(got, "2 overdue") {
		t.Fatalf("owned and assigned tasks missing from infobar: %q", got)
	}
	for _, tc := range []struct {
		session *Session
		command string
		want    string
	}{
		{admin, "notify test alice", "alice@example.com"},
		{admin, "notify test", "admin@example.com"},
		{user, "notify test", "alice@example.com"},
		{user, "notify test ALICE", "alice@example.com"},
		{viewer, "notify test", "bob@example.com"},
	} {
		result, err := tc.session.Execute(tc.command)
		if err != nil || len(sender.messages) == 0 || sender.messages[len(sender.messages)-1].To != tc.want ||
			!strings.Contains(result.Output, "sent") {
			t.Fatalf("%s: %+v, %v, sent=%+v", tc.command, result, err, sender.messages)
		}
		body := sender.messages[len(sender.messages)-1].Body
		if tc.want == "alice@example.com" && (!strings.Contains(body, "Alice task") ||
			!strings.Contains(body, "Shared task") || strings.Contains(body, "Bob task")) {
			t.Fatalf("%s: incorrect digest %q", tc.command, body)
		}
		if tc.want == "bob@example.com" && (!strings.Contains(body, "Shared task") || strings.Contains(body, "Alice task")) {
			t.Fatalf("%s: incorrect digest %q", tc.command, body)
		}
	}
	if sender.password != "test-password" {
		t.Fatal("SMTP password was not passed to the sender")
	}
	before := len(sender.messages)
	for _, tc := range []struct {
		session *Session
		command string
	}{
		{user, "notify test bob"},
		{viewer, "notify test alice"},
		{admin, "notify test missing"},
		{admin, "notify test alice extra"},
	} {
		if _, err := tc.session.Execute(tc.command); err == nil {
			t.Errorf("%s unexpectedly succeeded", tc.command)
		}
	}
	if len(sender.messages) != before {
		t.Fatal("invalid or unauthorized request sent a message")
	}
	if err := state.Update(func(cfg *model.Config) error { cfg.Notify.SMTPEnabled = false; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Execute("notify test alice"); err == nil || !strings.Contains(err.Error(), "SMTP is disabled") {
		t.Fatalf("disabled SMTP test = %v", err)
	}
	if len(sender.messages) != before {
		t.Fatal("disabled SMTP sent a message")
	}
	if err := state.Update(func(cfg *model.Config) error { cfg.Notify.SMTPEnabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if !user.CanExecute("notify test ") || !user.CanExecute("notify test alice ") || user.CanExecute("notify test bob ") {
		t.Fatal("test notification executable preview is incorrect")
	}
	choices := user.Complete("notify test ")
	if len(choices) != 1 || choices[0] != "alice" {
		t.Fatalf("user completion = %v", choices)
	}
	if choices := admin.Complete("notify test "); strings.Join(choices, ",") != "admin,alice,bob" {
		t.Fatalf("administrator completion = %v", choices)
	}
	if len(sender.messages) != before {
		t.Fatal("completion sent a test message")
	}
	local := New(state, "test")
	local.notifySender = sender
	if _, err := local.Execute("notify test"); err == nil {
		t.Fatal("local console without a matching user accepted an implicit target")
	}
	local.SetLocalUser("ALICE")
	if _, err := local.Execute("notify test"); err != nil {
		t.Fatal(err)
	}
	if _, err := local.Execute("notify test bob"); err != nil {
		t.Fatal(err)
	}
	result, err := local.Execute("notify test alice | include absent")
	if err != nil || result.Output != "" {
		t.Fatalf("filtered test notification = %+v, %v", result, err)
	}
}

func TestDueNoticeMatchesNotificationDigest(t *testing.T) {
	now := time.Date(2027, 1, 1, 15, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		name       string
		globalZone string
		userZone   string
		notice     string
		included   []string
		excluded   []string
	}{
		{"global timezone", "Asia/Tokyo", "", "1 overdue, 2 due today", []string{"Owned task", "Assigned task", "Both task"}, []string{"Other task", "Completed task"}},
		{"user timezone", "UTC", "Asia/Tokyo", "1 overdue, 2 due today", []string{"Owned task", "Assigned task", "Both task"}, []string{"Other task", "Completed task"}},
		{"user overrides global", "Asia/Tokyo", "UTC", "1 due today", []string{"Assigned task"}, []string{"Owned task", "Both task", "Other task", "Completed task"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := model.Default()
			cfg.Notify = model.Notify{Enabled: true, SMTPEnabled: true, Host: "smtp.example.com", From: "sender@example.com", Time: "00:00", Timezone: tc.globalZone}
			cfg.Users = []model.User{{Name: "bjorn", Email: "bjorn@example.com", NotifyTimezone: tc.userZone}}
			cfg.Tasks = []model.Task{
				{ID: 1, Title: "Owned task", Owner: "BJORN", Assignee: "anna", Status: model.TaskPending, Due: "2027-01-02"},
				{ID: 2, Title: "Assigned task", Owner: "anna", Assignee: "bjorn", Status: model.TaskPending, Due: "2027-01-01"},
				{ID: 3, Title: "Both task", Owner: "bjorn", Assignee: "BJORN", Status: model.TaskPending, Due: "2027-01-02"},
				{ID: 4, Title: "Other task", Owner: "anna", Status: model.TaskPending, Due: "2027-01-01"},
				{ID: 5, Title: "Completed task", Owner: "bjorn", Status: model.TaskCompleted, Due: "2027-01-01"},
			}
			session := New(nruntime.New(cfg), "test")
			if err := session.SetRemoteUser("bjorn"); err != nil {
				t.Fatal(err)
			}
			var out outputBuilder
			session.appendDueNotice(&out, now)
			if out.String() != " - "+tc.notice {
				t.Fatalf("infobar notice = %q", out.String())
			}
			sender := &notificationTestSender{}
			if err := notify.SendTest(context.Background(), sender, cfg, "", cfg.Users[0], now); err != nil {
				t.Fatal(err)
			}
			if len(sender.messages) != 1 {
				t.Fatalf("test messages = %+v", sender.messages)
			}
			msg := sender.messages[0]
			for _, title := range tc.included {
				if strings.Count(msg.Body, title) != 1 {
					t.Errorf("digest should contain %q exactly once: %s", title, msg.Body)
				}
			}
			for _, title := range tc.excluded {
				if strings.Contains(msg.Body, title) {
					t.Errorf("digest should exclude %q: %s", title, msg.Body)
				}
			}
			scheduler := &notify.Scheduler{Config: func() model.Config { return cfg }, Sender: sender, Password: func() string { return "" }}
			scheduler.Tick(context.Background(), now)
			if len(sender.messages) != 2 || sender.messages[1] != msg {
				t.Fatalf("scheduled digest differs from test: %+v", sender.messages)
			}
		})
	}
}

func TestNotificationErrorsAndCommandLock(t *testing.T) {
	cfg := model.Default()
	cfg.Notify = model.Notify{Host: "smtp.example.com", From: "sender@example.com", SMTPEnabled: true}
	cfg.Users = []model.User{{Name: "alice", Privilege: model.PrivilegeUser, Email: "alice@example.com"}}
	state := nruntime.New(cfg)
	session := New(state, "test")
	if err := session.SetRemoteUser("alice"); err != nil {
		t.Fatal(err)
	}
	sender := &notificationTestSender{err: errors.New("SMTP failed")}
	session.notifySender = sender
	if _, err := session.Execute("notify test"); err == nil || !strings.Contains(err.Error(), "SMTP failed") {
		t.Fatalf("SMTP error = %v", err)
	}
	if err := state.Update(func(cfg *model.Config) error { cfg.Users[0].NotifyTimezone = "invalid/timezone"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Execute("notify test"); err == nil || !strings.Contains(err.Error(), "timezone") {
		t.Fatalf("recipient timezone error = %v", err)
	}
	if got := session.Status().Text; !strings.Contains(got, "invalid notification timezone") {
		t.Fatalf("infobar did not report invalid timezone: %q", got)
	}
	if err := state.Update(func(cfg *model.Config) error { cfg.Users[0].NotifyTimezone = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := state.Update(func(cfg *model.Config) error { cfg.Users[0].Email = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Execute("notify test"); err == nil || !strings.Contains(err.Error(), "no email") {
		t.Fatalf("missing email = %v", err)
	}
	if err := state.Update(func(cfg *model.Config) error { cfg.Users[0].Email = "alice@example.com"; return nil }); err != nil {
		t.Fatal(err)
	}
	blocked := &notificationTestSender{started: make(chan struct{}), release: make(chan struct{})}
	session.notifySender = blocked
	done := make(chan error, 1)
	go func() { _, err := session.Execute("notify test"); done <- err }()
	select {
	case <-blocked.started:
	case <-time.After(3 * time.Second):
		close(blocked.release)
		t.Fatal("sender did not start")
	}
	other := New(state, "test")
	otherDone := make(chan error, 1)
	go func() { _, err := other.Execute("show status"); otherDone <- err }()
	select {
	case err := <-otherDone:
		if err != nil {
			close(blocked.release)
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		close(blocked.release)
		t.Fatal("SMTP delivery held the shared command lock")
	}
	close(blocked.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
