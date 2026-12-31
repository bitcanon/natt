package cmd

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/interpreter"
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
	root := &cobra.Command{
		Use: "natt [user@]host", Short: "Not Another Task Tool",
		Version: appVersionDisplay(), SilenceErrors: true, SilenceUsage: true,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			return runSSHClient(settings.port, settings.identity, login, args[0])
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
			return withState(paths, settings.flash, func(_ *nruntime.Runtime, _ interpreter.Store, session *interpreter.Session) error {
				return runShell(session)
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
			return withState(paths, settings.flash, func(state *nruntime.Runtime, store interpreter.Store, _ *interpreter.Session) error {
				return serveCommand(settings.listen, paths, state, store, storage.Flash{Directory: settings.flash})
			})
		},
	}
	serve.Flags().String("listen", defaultServerListen, "SSH listen address")
	root.AddCommand(shell, serve, newCompletionCommand(root))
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
	store := storage.FlashStartup{Flash: flash}
	if err := migrateStartup(paths.LegacyStartupConfig, flashDirectory, store); err != nil {
		return err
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
	state.SetLogger(&storage.LogBuffer{Flash: flash})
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
	return run(state, store, session)
}

func migrateStartup(legacyPath, flashDirectory string, store storage.FlashStartup) error {
	target := filepath.Join(flashDirectory, interpreter.StartupFlashName)
	if _, err := os.Lstat(target); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check flash startup-config: %w", err)
	}
	if _, err := os.Lstat(legacyPath); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("check previous startup-config: %w", err)
	}
	cfg, err := (storage.File{Path: legacyPath}).Load()
	if err != nil {
		return fmt.Errorf("migrate startup-config: %w", err)
	}
	if err := store.Initialize(cfg); err != nil {
		return fmt.Errorf("migrate startup-config: %w", err)
	}
	backup, err := os.CreateTemp(filepath.Dir(legacyPath), "startup.config.migrated-*")
	if err != nil {
		return fmt.Errorf("reserve previous startup-config backup: %w", err)
	}
	backupPath := backup.Name()
	if err := backup.Close(); err != nil {
		return errors.Join(fmt.Errorf("close previous startup-config backup: %w", err), os.Remove(backupPath))
	}
	if err := os.Rename(legacyPath, backupPath); err != nil {
		return errors.Join(fmt.Errorf("preserve previous startup-config %q: %w", legacyPath, err), os.Remove(backupPath))
	}
	return nil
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
