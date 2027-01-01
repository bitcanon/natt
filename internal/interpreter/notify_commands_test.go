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

func TestNestedNotifyConfiguration(t *testing.T) {
	r := nruntime.New(model.Default())
	s := New(r, "v1")
	execute(t, s, "configure terminal", "notify")
	if got := s.Prompt(); got != "NATT(config-notify)# " {
		t.Fatalf("notification prompt = %q", got)
	}
	if !s.CanExecute("smtp") || !s.CanExecute("enable") || s.CanExecute("on") {
		t.Fatal("notification mode executable commands are incorrect")
	}
	execute(t, s, "enable", "smtp")
	if got := s.Prompt(); got != "NATT(config-notify-smtp)*# " {
		t.Fatalf("SMTP prompt = %q", got)
	}
	for _, line := range []string{"enable", "host smtp.example.com", "port 465", "security tls", "username mailer", "from natt@example.com", `from-name "NATT, Team"`} {
		if !s.CanExecute(line) {
			t.Errorf("%q is not executable", line)
		}
	}
	if choices := s.Complete("security "); !reflect.DeepEqual(choices, []string{"none", "starttls", "tls"}) {
		t.Fatalf("security choices = %v", choices)
	}
	if choices := s.Complete("no "); !reflect.DeepEqual(choices, []string{"enable", "from", "from-name", "host", "port", "security", "username"}) {
		t.Fatalf("SMTP reset choices = %v", choices)
	}
	for _, line := range []string{`from-name ""`, `from-name "Bad\r\nBcc: other@example.com"`} {
		if _, err := s.Execute(line); err == nil {
			t.Errorf("%q was accepted", line)
		}
	}
	execute(t, s, "enable", "host smtp.example.com", "port 465", "security tls", "username mailer",
		"from natt@example.com", `from-name "NATT, Team"`)
	execute(t, s, "no enable")
	if r.Running().Notify.SMTPEnabled {
		t.Fatal("no enable did not disable SMTP")
	}
	execute(t, s, "enable", "no from-name")
	if got := r.Running().Notify.FromName; got != model.DefaultNotifyFromName {
		t.Fatalf("reset sender name = %q", got)
	}
	execute(t, s, `from-name "NATT, Team"`, "exit", "time 07:30", "timezone Europe/Stockholm", "exit",
		"user alice", "email alice@example.com", "no notify enable", "exit", "end")
	if got := s.Prompt(); got != "NATT*# " {
		t.Fatalf("exit prompt = %q", got)
	}
	cfg := r.Running()
	cfg.Version = "v1"
	body := Format(cfg)
	want := "notify\n enable\n smtp\n  enable\n  host smtp.example.com\n  port 465\n  security tls\n  username mailer\n  from natt@example.com\n  from-name \"NATT, Team\"\n !\n time 07:30\n timezone Europe/Stockholm\n!\n"
	if !strings.Contains(body, want) || !strings.Contains(body, " no notify enable\n") {
		t.Fatalf("nested configuration =\n%s", body)
	}
	loaded, err := ParseConfig(strings.NewReader(body))
	if err != nil || !reflect.DeepEqual(cfg, loaded) {
		t.Fatalf("nested round trip failed: %v\n%s", err, body)
	}
	result, err := s.Execute("show running-config notify")
	if err != nil || result.Output != want {
		t.Fatalf("show running-config notify = %q, %v", result.Output, err)
	}
	execute(t, s, "configure terminal", "notify", "smtp", "no enable", "no host", "no port", "no security",
		"no username", "no from", "no from-name", "exit", "no enable", "no time", "no timezone", "end")
	if got, want := r.Running().Notify, model.Default().Notify; !reflect.DeepEqual(got, want) {
		t.Fatalf("reset notify = %+v, want %+v", got, want)
	}
}

func TestLegacyNotifyConfigurationMigration(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		input := "version v1\nnotify smtp host smtp.example.com\nnotify smtp from natt@example.com\n"
		if enabled {
			input += "notify on\n"
		}
		input += "user alice\n notify off\n!\nend\n"
		cfg, err := ParseConfig(strings.NewReader(input))
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.Notify.SMTPEnabled || cfg.Notify.Enabled != enabled || !cfg.Users[0].NotifyOff {
			t.Fatalf("legacy settings changed: %+v %+v", cfg.Notify, cfg.Users)
		}
		output := Format(cfg)
		if strings.Contains(output, "notify on") || strings.Contains(output, "notify off") || !strings.Contains(output, "  enable\n") {
			t.Fatalf("legacy configuration not migrated:\n%s", output)
		}
		roundTrip, err := ParseConfig(strings.NewReader(output))
		if err != nil || !reflect.DeepEqual(cfg, roundTrip) {
			t.Fatalf("migrated round trip: %v\n%s", err, output)
		}
	}
	for _, suffix := range []string{
		"notify\n smtp\n !\n!\n",
		"notify\n smtp host other.example.com\n!\n",
		"notify\n no smtp enable\n!\n",
		"no notify smtp enable\n",
		"notify smtp enable\nno notify smtp enable\n",
	} {
		input := "version v1\nnotify smtp host smtp.example.com\n" + suffix + "end\n"
		cfg, err := ParseConfig(strings.NewReader(input))
		if err != nil || cfg.Notify.SMTPEnabled {
			t.Fatalf("explicitly disabled SMTP must override legacy migration: %+v, %v", cfg.Notify, err)
		}
		output := Format(cfg)
		loaded, err := ParseConfig(strings.NewReader(output))
		if err != nil || !reflect.DeepEqual(cfg, loaded) {
			t.Fatalf("disabled SMTP round trip: %v\n%s", err, output)
		}
	}
}
