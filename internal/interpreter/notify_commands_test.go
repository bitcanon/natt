package interpreter

import (
	"reflect"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func TestNotifyConfigurationRoundTrip(t *testing.T) {
	r := nruntime.New(model.Default())
	s := New(r, "v1")
	execute(t, s, "configure terminal", "notify on", "notify smtp host smtp.example.com", "notify smtp port 465",
		"notify smtp security tls", "notify smtp username mailer", "notify smtp from natt@example.com",
		"notify time 07:30", "notify timezone Europe/Stockholm",
		"user alice", "email alice@example.com", "notify time 09:15", "notify timezone UTC", "notify off", "exit",
		"user bob", "email bob@example.com", "exit")
	cfg := r.Running()
	cfg.Version = "v1"
	body := Format(cfg)
	loaded, err := ParseConfig(strings.NewReader(body))
	if err != nil || !reflect.DeepEqual(cfg, loaded) {
		t.Fatalf("round trip failed: %v\n%s", err, body)
	}
	alice := auth.FindUser(loaded, "alice")
	if alice == nil || alice.Email != "alice@example.com" || !alice.NotifyOff || alice.NotifyTime != "09:15" || alice.NotifyTimezone != "UTC" {
		t.Fatalf("unexpected user %+v", alice)
	}

	execute(t, s, "user alice", "no email", "no notify time", "no notify timezone", "notify on", "exit",
		"no notify on", "no notify time", "no notify smtp username")
	alice = auth.FindUser(r.Running(), "alice")
	n := r.Running().Notify
	if alice.Email != "" || alice.NotifyOff || alice.NotifyTime != "" || n.Enabled || n.Time != model.DefaultNotifyTime || n.Username != "" {
		t.Fatalf("settings not cleared: %+v %+v", alice, n)
	}
}

func TestNotifyRejectsInvalidValues(t *testing.T) {
	s := New(nruntime.New(model.Default()), "v1")
	execute(t, s, "configure terminal")
	for _, line := range []string{
		"notify time 25:00", "notify time 8:00", "notify timezone Mars/Base", "notify smtp port 0", "notify smtp port 70000",
		"notify smtp security plain", "notify smtp from Bob <bob@example.com>", "notify smtp host bad host",
	} {
		if _, err := s.Execute(line); err == nil {
			t.Errorf("%q was accepted", line)
		}
	}
	execute(t, s, "user alice")
	if _, err := s.Execute("email not-an-address"); err == nil {
		t.Error("invalid e-mail was accepted")
	}
}
