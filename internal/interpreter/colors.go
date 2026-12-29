package interpreter

import (
	"fmt"
	"strings"

	"github.com/bitcanon/natt/internal/model"
	"github.com/bitcanon/natt/internal/theme"
)

func (s *Session) themePalette(path string) (map[string]string, error) {
	if path == "" {
		return nil, nil
	}
	if s.flash == nil {
		return nil, fmt.Errorf("flash storage is unavailable")
	}
	return s.flash.LoadTheme(path)
}

func (s *Session) configureTheme(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: theme flash:themes/<name>.theme")
	}
	name, err := theme.Path(args[0])
	if err != nil {
		return err
	}
	path := theme.Prefix + name
	if s.loading {
		return s.runtime.Update(func(cfg *model.Config) error {
			cfg.Theme = path
			return nil
		})
	}
	palette, err := s.themePalette(path)
	if err != nil {
		return err
	}
	s.runtime.SetTheme(path, palette)
	return nil
}

func (s *Session) previewColor(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: color <role> <color|#RRGGBB>")
	}
	role, err := resolve(args[0], model.ColorRoles())
	if err != nil {
		return err
	}
	value := args[1]
	if !strings.HasPrefix(value, "#") {
		value, err = resolve(value, model.ColorNames())
		if err != nil {
			return err
		}
	}
	value, err = theme.Color(value)
	if err != nil {
		return err
	}
	s.runtime.SetColorOverride(role, value)
	return nil
}

func (s *Session) clearPreviewColor(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("usage: no color [<role>]")
	}
	role := ""
	if len(args) == 1 {
		var err error
		role, err = resolve(args[0], model.ColorRoles())
		if err != nil {
			return err
		}
	}
	s.runtime.ClearColorOverrides(role)
	return nil
}

func (s *Session) writeTheme(args []string) (Result, error) {
	if len(args) != 1 {
		return Result{}, fmt.Errorf("usage: write theme flash:themes/<name>.theme")
	}
	name, err := theme.Path(args[0])
	if err != nil {
		return Result{}, err
	}
	if s.flash == nil {
		return Result{}, fmt.Errorf("flash storage is unavailable")
	}
	path := theme.Prefix + name
	palette, revision := s.runtime.ColorSnapshot()
	if err := s.flash.SaveTheme(path, palette); err != nil {
		return Result{}, err
	}
	if !s.runtime.SelectWrittenTheme(path, palette, revision) {
		return Result{}, fmt.Errorf("theme saved to %s but not selected because colors changed; select it manually", path)
	}
	return messageResult(fmt.Sprintf("Theme saved to %s and selected. Use write memory to save the selection.\n", path), "success"), nil
}

// Colors returns the current shared terminal color preferences.
func (s *Session) Colors() model.Colors { return s.runtime.Colors() }
