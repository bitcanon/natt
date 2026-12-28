package interpreter

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/bitcanon/natt/internal/model"
)

const usageColor = "usage: color enable | color <role> <color|#RRGGBB> | no color enable | no color <role>"

func (s *Session) configureColor(args []string, remove bool) error {
	if len(args) == 1 && matchesKeyword(args[0], "enable") {
		return s.runtime.Update(func(cfg *model.Config) error {
			cfg.Colors.Disabled = remove
			return nil
		})
	}
	if remove && len(args) == 1 || !remove && len(args) == 2 {
		role, err := resolve(args[0], model.ColorRoles())
		if err != nil {
			return fmt.Errorf("invalid color role %q: %w", args[0], err)
		}
		if remove {
			return s.runtime.Update(func(cfg *model.Config) error {
				delete(cfg.Colors.Overrides, role)
				return nil
			})
		}
		color := args[1]
		if strings.HasPrefix(color, "#") {
			if len(color) != 7 {
				return fmt.Errorf("invalid color %q; expected #RRGGBB", color)
			}
			if _, err := hex.DecodeString(color[1:]); err != nil {
				return fmt.Errorf("invalid color %q; expected #RRGGBB", color)
			}
			color = strings.ToLower(color)
		} else {
			color, err = resolve(color, model.ColorNames())
			if err != nil {
				return fmt.Errorf("invalid color %q: %w", args[1], err)
			}
		}
		return s.runtime.Update(func(cfg *model.Config) error {
			if cfg.Colors.Overrides == nil {
				cfg.Colors.Overrides = make(map[string]string)
			}
			cfg.Colors.Overrides[role] = color
			return nil
		})
	}
	return fmt.Errorf(usageColor)
}

// Colors returns the current shared terminal color preferences.
func (s *Session) Colors() model.Colors { return s.runtime.Colors() }
