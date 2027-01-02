package cmd

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/bitcanon/natt/internal/auth"
	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/storage"
	"github.com/charmbracelet/x/term"
	"github.com/gofrs/flock"
	"github.com/spf13/cobra"
)

var buildVersion string
var sourceVersion string
var sourceBuild string

func appVersion() string {
	if version := strings.TrimSpace(buildVersion); version != "" {
		return version
	}
	if sourceVersion != "" {
		return sourceVersion
	}
	return "dev"
}

// SetVersionMetadata supplies the version and build number embedded in the binary.
func SetVersionMetadata(metadata string) error {
	fields := strings.Fields(metadata)
	if len(fields) != 2 || !validCalendarVersion(fields[0]) || !validBuildNumber(fields[1]) {
		return fmt.Errorf("invalid embedded version metadata")
	}
	sourceVersion, sourceBuild = fields[0], fields[1]
	return nil
}

func appVersionDisplay() string {
	if sourceBuild == "" {
		return appVersion()
	}
	return fmt.Sprintf("%s (build %s)", appVersion(), sourceBuild)
}

// Execute starts the outer CLI.
func Execute() error {
	paths, err := config.UserPaths()
	if err != nil {
		return err
	}
	if err := initializeCLISettings(paths); err != nil {
		return err
	}
	return newRootCommand().Execute()
}

func newRootCommand() *cobra.Command {
	var configFile, login string
	var exec execOptions
	root := &cobra.Command{
		Use: "natt [user@]host", Short: "Not Another Task Tool",
		Version: appVersionDisplay(), SilenceErrors: true, SilenceUsage: true,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(exec.commands) > 0 && len(args) == 0 {
				paths, err := config.UserPaths()
				if err != nil {
					return err
				}
				settings, err := loadCLISettings(paths, configFile, cmd)
				if err != nil {
					return err
				}
				return withState(paths, settings.flash, func(_ *nruntime.Runtime, _ interpreter.Store, session *interpreter.Session) error {
					return runCommands(session, exec, cmd.OutOrStdout(), cmd.ErrOrStderr())
				})
			}
			if len(exec.commands) == 0 && (exec.json || exec.yes) {
				return fmt.Errorf("--json and --yes require --command")
			}
			if len(args) == 0 {
				return cmd.Help()
			}
			paths, err := config.UserPaths()
			if err != nil {
				return err
			}
			settings, err := loadCLISettings(paths, configFile, cmd)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("identity") && settings.identity == "" {
				return fmt.Errorf("--identity requires a non-empty path")
			}
			if cmd.Flags().Changed("login") && login == "" {
				return fmt.Errorf("--login requires a non-empty username")
			}
			return runSSHClient(settings.port, settings.identity, login, args[0], exec, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	root.SetVersionTemplate("natt {{.Version}}\n")
	settingsDescription := "CLI settings file"
	if paths, err := config.UserPaths(); err != nil {
		settingsDescription += fmt.Sprintf(" (default unavailable: %v)", err)
	} else {
		settingsDescription += fmt.Sprintf(" (default: %s)", displayCLISettingsPath(paths))
	}
	root.PersistentFlags().StringVar(&configFile, "config", "", settingsDescription)
	root.Flags().StringP("port", "p", defaultClientPort, "SSH server port")
	root.Flags().StringP("identity", "i", "", "SSH private key path")
	root.Flags().StringArrayVarP(&exec.commands, "command", "c", nil, "Run a command and exit (repeatable; local changes are saved automatically)")
	root.Flags().BoolVar(&exec.json, "json", false, "Print results as JSON (with --command)")
	root.Flags().BoolVar(&exec.yes, "yes", false, "Confirm prompts automatically (with --command)")
	root.Flags().StringVarP(&login, "login", "l", "", "SSH login username")

	shell := &cobra.Command{
		Use: "shell", Short: "Start a local interactive shell", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
				return fmt.Errorf("interactive prompt requires a terminal")
			}
			paths, err := config.UserPaths()
			if err != nil {
				return err
			}
			settings, err := loadCLISettings(paths, configFile, cmd)
			if err != nil {
				return err
			}
			return withState(paths, settings.flash, func(state *nruntime.Runtime, _ interpreter.Store, session *interpreter.Session) error {
				return runShell(session, state)
			})
		},
	}
	serve := &cobra.Command{
		Use: "serve", Short: "Start the SSH server", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			paths, err := config.UserPaths()
			if err != nil {
				return err
			}
			settings, err := loadCLISettings(paths, configFile, cmd)
			if err != nil {
				return err
			}
			if enabled, _ := cmd.Flags().GetBool("syslog"); enabled {
				syslogOutput = os.Stderr
				defer func() { syslogOutput = nil }()
			}
			return withState(paths, settings.flash, func(state *nruntime.Runtime, store interpreter.Store, _ *interpreter.Session) error {
				return serveCommand(settings.listen, paths, state, store, storage.Flash{Directory: settings.flash})
			})
		},
	}
	serve.Flags().Bool("syslog", false, "Write events to stderr in syslog format (<PRI>natt: ...) for journald/rsyslog")
	serve.Flags().String("listen", defaultServerListen, "SSH listen address")
	root.AddCommand(shell, serve, newSetPasswordCommand(&configFile), newGenerateCommand(&configFile), newCompletionCommand(root))
	var initHelpFlags func(*cobra.Command)
	initHelpFlags = func(command *cobra.Command) {
		command.InitDefaultHelpFlag()
		for _, child := range command.Commands() {
			initHelpFlags(child)
		}
	}
	initHelpFlags(root)
	return root
}

// newMindStore returns the private per-user Mind Management store, kept in its
// own directory apart from the startup-config and flash.
func newMindStore(paths config.Paths) *storage.MindStore {
	return &storage.MindStore{Directory: filepath.Join(paths.Directory, "mind")}
}

// Reported reports whether err was already written to standard output.
func Reported(err error) bool {
	var reported silentError
	return errors.As(err, &reported)
}

// syslogOutput receives syslog-formatted events when serve runs with --syslog.
var syslogOutput io.Writer

func withState(paths config.Paths, flashDirectory string, run func(*nruntime.Runtime, interpreter.Store, *interpreter.Session) error) (resultErr error) {
	if err := ensureConfigDir(paths.Directory); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(paths.Directory, "startup.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return fmt.Errorf("lock configuration: %w", err)
	}
	if !locked {
		return fmt.Errorf("configuration is in use by another NATT process")
	}
	defer func() {
		if err := lock.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("unlock configuration: %w", err))
		}
	}()
	flash := storage.Flash{Directory: flashDirectory}
	if err := flash.Ensure(); err != nil {
		return err
	}
	flashLock := flock.New(filepath.Join(flashDirectory, ".natt.lock"))
	locked, err = flashLock.TryLock()
	if err != nil {
		return fmt.Errorf("lock flash storage: %w", err)
	}
	if !locked {
		return fmt.Errorf("flash storage is in use by another NATT process")
	}
	defer func() {
		if err := flashLock.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("unlock flash storage: %w", err))
		}
	}()
	var startupErrors []string
	if err := flash.EnsureThemes(); err != nil {
		startupErrors = append(startupErrors, fmt.Sprintf("prepare bundled themes: %v", err))
	}
	flashStartup := storage.FlashStartup{Flash: flash}
	store := provisionedStartup{FlashStartup: flashStartup, configDirectory: paths.Directory}
	if err := store.ensureExample(); err != nil {
		startupErrors = append(startupErrors, fmt.Sprintf("prepare example configuration: %v", err))
	}
	startup, err := store.Load()
	if err != nil {
		return err
	}
	state := nruntime.New(startup)
	if startup.Theme != "" {
		palette, err := flash.LoadTheme(startup.Theme)
		if err != nil {
			startupErrors = append(startupErrors, fmt.Sprintf("load startup theme: %v; using colorless output", err))
			state.SetTheme("", nil)
		} else {
			state.SetTheme(startup.Theme, palette)
		}
	}
	for _, user := range startup.Users {
		if user.Theme == "" {
			continue
		}
		if _, err := flash.LoadTheme(user.Theme); err != nil {
			startupErrors = append(startupErrors, fmt.Sprintf("load theme for user %q: %v; using shared theme", user.Name, err))
		}
	}
	state.SetLogger(&storage.LogBuffer{Flash: flash, Syslog: syslogOutput})
	if err := state.ResizeLog(state.Running().Logging.Size); err != nil {
		log.Printf("resize log buffer: %v", err)
	}
	for _, message := range startupErrors {
		log.Print(message)
		if err := state.Log(3, "SYS", "STARTUP_ERROR", message); err != nil {
			log.Printf("record startup error: %v", err)
		}
	}
	if err := state.Log(5, "SYS", "START", "NATT started"); err != nil {
		log.Printf("log startup: %v", err)
	}
	defer func() {
		if err := state.Log(5, "SYS", "STOP", "NATT stopped"); err != nil {
			log.Printf("log shutdown: %v", err)
		}
	}()
	session := interpreter.New(state, appVersion())
	session.SetBuildNumber(sourceBuild)
	session.SetStore(store)
	session.SetFlashStore(flash)
	session.SetMindStore(newMindStore(paths))
	return run(state, store, session)
}

const initialAdminPassword = "natt"

type provisionedStartup struct {
	storage.FlashStartup
	configDirectory string
}

func cleanConfig(example bool) (model.Config, error) {
	hash, err := auth.HashPassword(initialAdminPassword)
	if err != nil {
		return model.Config{}, fmt.Errorf("initialize administrator: %w", err)
	}
	cfg := model.Default()
	cfg.Version = appVersion()
	cfg.Theme = "flash:themes/natt.theme"
	cfg.Users = []model.User{{Name: "admin", Privilege: model.PrivilegeAdmin, PasswordHash: hash}}
	cfg.NextTaskID = 1
	if example {
		cfg.Projects = []model.Project{
			{Name: "getting-started", Description: "Learn your way around NATT", Status: model.ProjectActive},
			{Name: "homelab", Description: "Example home projects", Status: model.ProjectActive},
		}
		cfg.Tasks = []model.Task{
			{ID: 1, Title: "Explore your projects", Project: "getting-started", Status: model.TaskPending, Priority: model.PriorityNormal},
			{ID: 2, Title: "Create your first task", Project: "getting-started", Status: model.TaskPending, Priority: model.PriorityNormal},
			{ID: 3, Title: "Plan a home project", Project: "homelab", Status: model.TaskPending, Priority: model.PriorityNormal},
		}
		cfg.NextTaskID = 4
	}
	cfg.Normalize()
	return cfg, nil
}

func (s provisionedStartup) ensureExample() error {
	cfg, err := cleanConfig(true)
	if err != nil {
		return err
	}
	return s.Flash.EnsureExample(cfg)
}

func (s provisionedStartup) Load() (model.Config, error) {
	exists, err := s.Flash.Exists(interpreter.StartupFlashName)
	if err != nil {
		return model.Config{}, err
	}
	if exists {
		return s.FlashStartup.Load()
	}
	cfg, err := cleanConfig(true)
	if err != nil {
		return model.Config{}, err
	}
	if err := s.Initialize(cfg); err != nil {
		return model.Config{}, fmt.Errorf("initialize startup-config: %w", err)
	}
	return cfg, nil
}

// Reset prepares and saves a clean or editable example configuration.
func (s provisionedStartup) Reset(kind string, keep *model.User) (model.Config, map[string]string, error) {
	if kind != "" && kind != "example" && kind != "full" {
		return model.Config{}, nil, fmt.Errorf("unknown reset option %q", kind)
	}
	if keep != nil && kind != "" {
		return model.Config{}, nil, fmt.Errorf("retaining an administrator is supported only for a clean reset")
	}
	cfg, err := cleanConfig(false)
	if err != nil {
		return model.Config{}, nil, err
	}
	if keep != nil {
		cfg.Users = []model.User{*keep}
	}
	if kind == "example" {
		example, err := s.Flash.LoadExample()
		if err != nil {
			return model.Config{}, nil, err
		}
		admin := auth.FindUser(example, "admin")
		if admin == nil {
			example.Users = append(example.Users, cfg.Users[0])
		} else {
			*admin = cfg.Users[0]
		}
		example.Version = appVersion()
		example.Normalize()
		cfg = example
	}
	if kind == "full" {
		if err := s.clearFull(); err != nil {
			return model.Config{}, nil, fmt.Errorf("full reset may be incomplete: %w", err)
		}
	} else if kind == "" {
		exists, err := s.Flash.ThemeExists(cfg.Theme)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return model.Config{}, nil, err
		}
		if !exists {
			if err := s.Flash.EnsureThemes(); err != nil {
				return model.Config{}, nil, fmt.Errorf("restore bundled themes: %w", err)
			}
		}
	}
	var palette map[string]string
	if cfg.Theme != "" {
		palette, err = s.Flash.LoadTheme(cfg.Theme)
		if err != nil {
			if kind == "full" {
				return model.Config{}, nil, fmt.Errorf("full reset removed flash files but could not load reset theme: %w", err)
			}
			return model.Config{}, nil, fmt.Errorf("load reset theme: %w", err)
		}
	}
	if err := s.Save(cfg); err != nil {
		if kind == "full" {
			return model.Config{}, nil, fmt.Errorf("full reset removed flash files but could not save reset configuration: %w", err)
		}
		return model.Config{}, nil, fmt.Errorf("save reset configuration: %w", err)
	}
	return cfg, palette, nil
}

func (s provisionedStartup) clearFull() error {
	hostKey := filepath.Join(s.configDirectory, "ssh_host_ed25519_key")
	info, err := os.Lstat(hostKey)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check SSH host key: %w", err)
	}
	if err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("SSH host key is not a regular file")
	}
	if err := s.Flash.ClearManaged(); err != nil {
		return err
	}
	if info != nil {
		if err := os.Remove(hostKey); err != nil {
			return fmt.Errorf("remove SSH host key: %w", err)
		}
	}
	if err := s.Flash.EnsureThemes(); err != nil {
		return err
	}
	return s.ensureExample()
}

func ensureConfigDir(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return fmt.Errorf("create configuration directory: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat configuration directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("configuration path %q is not a directory", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("configuration directory %q must not be writable by group or others", path)
	}
	return nil
}
