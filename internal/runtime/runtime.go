package runtime

import (
	"fmt"
	"maps"
	"reflect"
	"strings"
	"sync"

	"github.com/bitcanon/natt/internal/model"
)

// Runtime holds independent startup and running configurations in memory.
type Runtime struct {
	commandMu   sync.Mutex
	sessionMu   sync.Mutex
	interactive map[uint64]*interactiveSession
	chatMutes   map[string]map[string]struct{}
	visitors    map[string]map[uint64]ResourceVisitor
	editLocks   map[string]sessionOwner
	// saveMu serializes startup-config writes so an older snapshot can never
	// replace a newer one. It is independent of mu, so readers and updaters
	// never wait for disk I/O.
	saveMu        sync.Mutex
	mu            sync.RWMutex
	startup       model.Config
	running       model.Config
	palette       map[string]string
	overrides     map[string]string
	colorRevision uint64
	logger        Logger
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

// RunningWithPalette returns a matching configuration and palette snapshot.
func (r *Runtime) RunningWithPalette() (model.Config, map[string]string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.running.Clone(), maps.Clone(r.palette)
}

// Colors returns an independent snapshot of terminal color preferences.
func (r *Runtime) Colors() model.Colors {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return model.Colors{Palette: r.effectiveColors()}
}

func (r *Runtime) effectiveColors() map[string]string {
	palette := maps.Clone(r.palette)
	if palette == nil && len(r.overrides) > 0 {
		palette = make(map[string]string, len(r.overrides))
	}
	maps.Copy(palette, r.overrides)
	return palette
}

// ColorSnapshot captures the effective palette and its revision.
func (r *Runtime) ColorSnapshot() (map[string]string, uint64) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	palette := r.effectiveColors()
	colors := model.Colors{Palette: palette}
	for _, role := range model.ColorRoles() {
		if _, ok := palette[role]; !ok {
			if color := colors.Color(role); color != "" {
				palette[role] = color
			}
		}
	}
	return palette, r.colorRevision
}

// SetColorOverride sets a temporary shared color.
func (r *Runtime) SetColorOverride(role, value string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.overrides == nil {
		r.overrides = make(map[string]string)
	}
	if r.overrides[role] != value {
		r.overrides[role] = value
		r.colorRevision++
	}
}

// ClearColorOverrides removes a single preview, or all previews when role is empty.
func (r *Runtime) ClearColorOverrides(role string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if role == "" && len(r.overrides) > 0 {
		r.overrides = nil
		r.colorRevision++
	} else if _, ok := r.overrides[role]; ok {
		delete(r.overrides, role)
		r.colorRevision++
	}
}

// SetTheme atomically changes the selected theme and its loaded palette.
func (r *Runtime) SetTheme(path string, palette map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.running.Theme = path
	r.palette = maps.Clone(palette)
	r.overrides = nil
	r.colorRevision++
}

// SelectWrittenTheme selects a saved palette if its preview has not changed.
func (r *Runtime) SelectWrittenTheme(path string, palette map[string]string, revision uint64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.colorRevision != revision {
		return false
	}
	r.running.Theme = path
	r.palette = maps.Clone(palette)
	r.overrides = nil
	r.colorRevision++
	return true
}

// ReplaceRunning atomically replaces running-config and its loaded palette.
func (r *Runtime) ReplaceRunning(cfg model.Config, palette map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cfg = cfg.Clone()
	cfg.Normalize()
	r.running = cfg
	r.palette = maps.Clone(palette)
	r.overrides = nil
	r.colorRevision++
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

// Saved records the saved snapshot without discarding concurrent running changes.
func (r *Runtime) Saved(saved model.Config) {
	r.mu.Lock()
	defer r.mu.Unlock()
	saved = saved.Clone()
	saved.Normalize()
	r.startup = saved.Clone()
	r.running.Version = saved.Version
	r.running.NextTaskID = max(r.running.NextTaskID, saved.NextTaskID)
}

// WithSaveLock runs a startup-config write while excluding other writers.
func (r *Runtime) WithSaveLock(write func() error) error {
	r.saveMu.Lock()
	defer r.saveMu.Unlock()
	return write()
}

// SaveUserWork persists running tasks and the signed-in user's own theme on
// top of startup-config, leaving other unsaved running changes pending. The
// snapshot is taken after acquiring the
// save lock, so the last writer always stores the newest tasks.
func (r *Runtime) SaveUserWork(version, user string, save func(model.Config) error) error {
	r.saveMu.Lock()
	defer r.saveMu.Unlock()
	r.mu.RLock()
	snapshot := r.startup.Clone()
	running := r.running.Clone()
	r.mu.RUnlock()
	snapshot.Tasks = running.Tasks
	snapshot.NextTaskID = max(running.NextTaskID, snapshot.NextTaskID)
	for _, current := range running.Users {
		if !strings.EqualFold(current.Name, user) {
			continue
		}
		for i := range snapshot.Users {
			if strings.EqualFold(snapshot.Users[i].Name, user) {
				snapshot.Users[i].Theme = current.Theme
			}
		}
	}
	if version != "" {
		snapshot.Version = version
	}
	snapshot.Normalize()
	if err := checkTaskReferences(snapshot); err != nil {
		return err
	}
	if err := save(snapshot); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.startup = snapshot.Clone()
	r.running.Version = snapshot.Version
	r.running.NextTaskID = max(r.running.NextTaskID, snapshot.NextTaskID)
	return nil
}

func checkTaskReferences(cfg model.Config) error {
	has := func(names []string, name string) bool {
		for _, existing := range names {
			if strings.EqualFold(existing, name) {
				return true
			}
		}
		return false
	}
	var projects, tags, users []string
	for _, p := range cfg.Projects {
		projects = append(projects, p.Name)
	}
	for _, t := range cfg.Tags {
		tags = append(tags, t.Name)
	}
	for _, u := range cfg.Users {
		users = append(users, u.Name)
	}
	for _, task := range cfg.Tasks {
		if task.Project != "" && !has(projects, task.Project) {
			return fmt.Errorf("project %q is not in startup-config; an administrator must run write memory", task.Project)
		}
		for _, tag := range task.Tags {
			if !has(tags, tag) {
				return fmt.Errorf("tag %q is not in startup-config; an administrator must run write memory", tag)
			}
		}
		for _, user := range []string{task.Owner, task.Assignee} {
			if user != "" && !has(users, user) {
				return fmt.Errorf("user %q is not in startup-config; an administrator must run write memory", user)
			}
		}
	}
	return nil
}

// SetStartup updates startup-config without changing running-config.
func (r *Runtime) SetStartup(startup model.Config) {
	r.mu.Lock()
	defer r.mu.Unlock()
	startup = startup.Clone()
	startup.Normalize()
	r.startup = startup
}

// Reload replaces both configurations and their active palette.
func (r *Runtime) Reload(startup model.Config, palette map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	startup = startup.Clone()
	startup.Normalize()
	r.startup = startup.Clone()
	r.running = startup
	r.palette = maps.Clone(palette)
	r.overrides = nil
	r.colorRevision++
}
