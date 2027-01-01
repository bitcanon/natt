package notify

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

const (
	tickInterval = 30 * time.Second
	retryDelay   = 10 * time.Minute
)

// Scheduler sends each user's digest once per local day at the configured time.
type Scheduler struct {
	Config   func() model.Config
	Sender   Sender
	Password func() string
	// StatePath persists the last-sent date per user so restarts never
	// duplicate or skip a day. Empty keeps the state in memory only.
	StatePath string
	Logf      func(format string, args ...any)

	mu      sync.Mutex
	sent    map[string]string
	loaded  bool
	retryAt map[string]time.Time
}

func (s *Scheduler) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	}
}

func (s *Scheduler) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.sent = map[string]string{}
	s.retryAt = map[string]time.Time{}
	if s.StatePath == "" {
		return
	}
	data, err := os.ReadFile(s.StatePath)
	if err == nil {
		err = json.Unmarshal(data, &s.sent)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		s.logf("notify: ignoring unreadable state file: %v", err)
		s.sent = map[string]string{}
	}
}

func (s *Scheduler) save() error {
	if s.StatePath == "" {
		return nil
	}
	data, err := json.Marshal(s.sent)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.StatePath), ".notify-state-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), s.StatePath)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// Run checks the schedule until ctx ends.
func (s *Scheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()
	for {
		s.Tick(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// schedule resolves a user's effective send time and zone.
func schedule(cfg model.Config, user model.User) (string, *time.Location, error) {
	clock, zone := cfg.Notify.Time, cfg.Notify.Timezone
	if user.NotifyTime != "" {
		clock = user.NotifyTime
	}
	if user.NotifyTimezone != "" {
		zone = user.NotifyTimezone
	}
	loc, err := model.LoadTimezone(zone)
	return clock, loc, err
}

// DigestDate returns today's date in the user's effective notification timezone.
func DigestDate(cfg model.Config, user model.User, now time.Time) (string, error) {
	_, loc, err := schedule(cfg, user)
	if err != nil {
		return "", err
	}
	return now.In(loc).Format(dateLayout), nil
}

// Tick sends every digest that is due at now.
func (s *Scheduler) Tick(ctx context.Context, now time.Time) {
	cfg := s.Config()
	n := cfg.Notify
	if !n.Enabled || !n.SMTPEnabled || n.Host == "" || n.From == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	for _, user := range cfg.Users {
		if ctx.Err() != nil {
			return
		}
		if user.Email == "" || user.NotifyOff {
			continue
		}
		key := strings.ToLower(user.Name)
		clock, loc, err := schedule(cfg, user)
		if err != nil {
			continue
		}
		local := now.In(loc)
		today := local.Format(dateLayout)
		if s.sent[key] == today || local.Format("15:04") < clock || now.Before(s.retryAt[key]) {
			continue
		}
		msg, ok := Compose(cfg.Hostname, user, BuildDigest(cfg, user, today), today)
		if ok {
			if err := s.Sender.Send(ctx, n, s.Password(), msg); err != nil {
				s.retryAt[key] = now.Add(retryDelay)
				s.logf("notify: sending digest to %s failed: %v", user.Name, err)
				continue
			}
			s.logf("notify: sent digest to %s", user.Name)
		}
		s.sent[key] = today
		delete(s.retryAt, key)
		if err := s.save(); err != nil {
			s.logf("notify: saving state failed: %v", err)
		}
	}
}
