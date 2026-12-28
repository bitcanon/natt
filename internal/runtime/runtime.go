package runtime

import (
	"maps"
	"reflect"
	"sync"

	"github.com/bitcanon/natt/internal/model"
)

// Runtime holds independent startup and running configurations in memory.
type Runtime struct {
	mu      sync.RWMutex
	startup model.Config
	running model.Config
	logger  Logger
}

// Logger persists and reads event messages.
type Logger interface {
	Record(model.Logging, int, string, string, string) error
	Read() ([]string, error)
	Resize(int) error
}

func (r *Runtime) ResizeLog(size int) error {
	r.mu.RLock()
	logger := r.logger
	r.mu.RUnlock()
	if logger == nil {
		return nil
	}
	return logger.Resize(size)
}

func (r *Runtime) SetLogger(logger Logger) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logger = logger
}

func (r *Runtime) Log(severity int, facility, event, message string) error {
	r.mu.RLock()
	logger, settings := r.logger, r.running.Logging
	r.mu.RUnlock()
	if logger == nil {
		return nil
	}
	return logger.Record(settings, severity, facility, event, message)
}

func (r *Runtime) Logs() ([]string, error) {
	r.mu.RLock()
	logger := r.logger
	r.mu.RUnlock()
	if logger == nil {
		return nil, nil
	}
	return logger.Read()
}

// New initializes running-config from a startup-config snapshot.
func New(startup model.Config) *Runtime {
	startup = startup.Clone()
	startup.Normalize()
	return &Runtime{startup: startup.Clone(), running: startup.Clone()}
}

// Startup returns a snapshot of startup-config.
func (r *Runtime) Startup() model.Config {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.startup.Clone()
}

// Running returns a snapshot of running-config.
func (r *Runtime) Running() model.Config {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.running.Clone()
}

// Colors returns an independent snapshot of terminal color preferences.
func (r *Runtime) Colors() model.Colors {
	r.mu.RLock()
	defer r.mu.RUnlock()
	colors := r.running.Colors
	colors.Overrides = maps.Clone(colors.Overrides)
	return colors
}

// Update applies a successful change to running-config only.
func (r *Runtime) Update(change func(*model.Config) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := r.running.Clone()
	if err := change(&next); err != nil {
		return err
	}
	next.Normalize()
	r.running = next.Clone()
	return nil
}

// Dirty reports whether running-config differs from startup-config.
func (r *Runtime) Dirty() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return !reflect.DeepEqual(r.running, r.startup)
}

// Saved updates both snapshots after a successful disk write.
func (r *Runtime) Saved(saved model.Config) {
	r.Reload(saved)
}

// SetStartup updates startup-config without changing running-config.
func (r *Runtime) SetStartup(startup model.Config) {
	r.mu.Lock()
	defer r.mu.Unlock()
	startup = startup.Clone()
	startup.Normalize()
	r.startup = startup
}

// Reload replaces both snapshots after successfully loading startup-config.
func (r *Runtime) Reload(startup model.Config) {
	r.mu.Lock()
	defer r.mu.Unlock()
	startup = startup.Clone()
	startup.Normalize()
	r.startup = startup.Clone()
	r.running = startup
}
