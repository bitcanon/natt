package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/bitcanon/natt/internal/config"
	"github.com/gofrs/flock"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

const (
	defaultServerListen = "127.0.0.1:2222"
	defaultClientPort   = "2222"
	defaultSettings     = "# Uncomment settings to override system and executable settings.\n" +
		"# server:\n#   listen: " + defaultServerListen + "\n" +
		"# client:\n#   port: " + defaultClientPort + "\n#   identity: \"\"\n" +
		"# storage:\n#   flash: /absolute/path/to/flash\n"
)

type cliSettings struct {
	listen   string
	port     string
	identity string
	flash    string
}

func defaultCLISettingsPath(paths config.Paths) string {
	return filepath.Join(paths.Directory, "config.yaml")
}

func displayCLISettingsPath(paths config.Paths) string {
	path := defaultCLISettingsPath(paths)
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		if relative, err := filepath.Rel(home, path); err == nil &&
			relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative) {
			return filepath.Join("~", relative)
		}
	}
	switch runtime.GOOS {
	case "windows":
		return filepath.Join("%APPDATA%", "natt", "config.yaml")
	case "darwin", "ios":
		return filepath.Join("$HOME", "Library", "Application Support", "natt", "config.yaml")
	case "plan9":
		return filepath.Join("$home", "lib", "natt", "config.yaml")
	default:
		if os.Getenv("XDG_CONFIG_HOME") != "" {
			return filepath.Join("$XDG_CONFIG_HOME", "natt", "config.yaml")
		}
		return filepath.Join("$HOME", ".config", "natt", "config.yaml")
	}
}

func initializeCLISettings(paths config.Paths) (resultErr error) {
	if err := ensureConfigDir(paths.Directory); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(paths.Directory, "cli-settings.lock"))
	if err := lock.Lock(); err != nil {
		return fmt.Errorf("lock CLI settings initialization: %w", err)
	}
	defer func() {
		if err := lock.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("unlock CLI settings initialization: %w", err))
		}
	}()

	path := defaultCLISettingsPath(paths)
	if _, err := os.Lstat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check CLI settings %q: %w", path, err)
	}
	content := []byte(defaultSettings)
	legacyPath := filepath.Join(paths.Directory, "cli.yaml")
	legacy, err := os.ReadFile(legacyPath)
	if err == nil {
		content = legacy
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read previous CLI settings %q: %w", legacyPath, err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("create CLI settings %q: %w", path, err)
	}
	if _, err := file.Write(content); err != nil {
		err = errors.Join(fmt.Errorf("write CLI settings %q: %w", path, err), file.Close())
		return errors.Join(err, removeIncompleteSettings(path))
	}
	if err := file.Sync(); err != nil {
		err = errors.Join(fmt.Errorf("sync CLI settings %q: %w", path, err), file.Close())
		return errors.Join(err, removeIncompleteSettings(path))
	}
	if err := file.Close(); err != nil {
		return errors.Join(fmt.Errorf("close CLI settings %q: %w", path, err), removeIncompleteSettings(path))
	}
	return nil
}

func removeIncompleteSettings(path string) error {
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove incomplete CLI settings %q: %w", path, err)
	}
	return nil
}

func loadCLISettings(paths config.Paths, configFile string, cmd *cobra.Command) (cliSettings, error) {
	var settings cliSettings
	var err error
	if configFile != "" {
		settings, err = loadCLISettingsLayers(cmd, []settingsFile{{path: configFile}})
	} else {
		var files []settingsFile
		if runtime.GOOS != "windows" {
			files = append(files, settingsFile{path: "/etc/natt/config.yaml", optional: true})
		}
		executable, exeErr := os.Executable()
		if exeErr != nil {
			return cliSettings{}, fmt.Errorf("find executable for CLI settings: %w", exeErr)
		}
		files = append(files,
			settingsFile{path: filepath.Join(filepath.Dir(executable), "config.yaml"), optional: true},
			settingsFile{path: defaultCLISettingsPath(paths)},
		)
		settings, err = loadCLISettingsLayers(cmd, files)
	}
	if err != nil {
		return cliSettings{}, err
	}
	if settings.flash == "" {
		settings.flash = filepath.Join(paths.Directory, "flash")
	}
	return settings, nil
}

type settingsFile struct {
	path     string
	optional bool
}

func loadCLISettingsLayers(cmd *cobra.Command, files []settingsFile) (cliSettings, error) {
	v := viper.New()
	v.SetDefault("server.listen", defaultServerListen)
	v.SetDefault("client.port", defaultClientPort)
	v.SetDefault("client.identity", "")
	v.SetEnvPrefix("NATT")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	for key, flag := range map[string]string{"server.listen": "listen", "client.port": "port", "client.identity": "identity"} {
		if f := cmd.Flags().Lookup(flag); f != nil {
			if err := v.BindPFlag(key, f); err != nil {
				return cliSettings{}, fmt.Errorf("bind CLI setting %s: %w", key, err)
			}
		}
	}
	for _, file := range files {
		layer := viper.New()
		layer.SetConfigFile(file.path)
		if err := layer.ReadInConfig(); err != nil {
			if file.optional && errors.Is(err, os.ErrNotExist) {
				continue
			}
			return cliSettings{}, fmt.Errorf("read CLI settings %q: %w", file.path, err)
		}
		for _, key := range layer.AllKeys() {
			switch key {
			case "server.listen", "client.port", "client.identity", "storage.flash":
			default:
				return cliSettings{}, fmt.Errorf("unknown CLI setting %q in %q", key, file.path)
			}
			if layer.Get(key) == nil {
				return cliSettings{}, fmt.Errorf("CLI setting %q in %q must not be null", key, file.path)
			}
		}
		if err := v.MergeConfigMap(layer.AllSettings()); err != nil {
			return cliSettings{}, fmt.Errorf("merge CLI settings %q: %w", file.path, err)
		}
	}
	listen, ok := v.Get("server.listen").(string)
	if !ok || strings.TrimSpace(listen) == "" {
		return cliSettings{}, fmt.Errorf("server.listen must be a non-empty address")
	}
	identity, ok := v.Get("client.identity").(string)
	if !ok {
		return cliSettings{}, fmt.Errorf("client.identity must be a path string")
	}
	var port string
	switch value := v.Get("client.port").(type) {
	case string:
		port = value
	case int, int64, uint, uint64:
		port = fmt.Sprint(value)
	default:
		return cliSettings{}, fmt.Errorf("client.port must be a port number")
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return cliSettings{}, fmt.Errorf("invalid SSH port %q", port)
	}
	flash := ""
	if raw := v.Get("storage.flash"); raw != nil {
		var ok bool
		flash, ok = raw.(string)
		if !ok || strings.TrimSpace(flash) == "" || !filepath.IsAbs(flash) {
			return cliSettings{}, fmt.Errorf("storage.flash must be an absolute directory path")
		}
	}
	return cliSettings{listen: listen, port: port, identity: identity, flash: flash}, nil
}
