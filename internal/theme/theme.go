// Package theme validates flash theme paths and parses color declarations.
package theme

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/bitcanon/natt/internal/model"
)

const Prefix = "flash:themes/"

// Path validates a theme path and returns its filename.
func Path(path string) (string, error) {
	if !strings.HasPrefix(strings.ToLower(path), Prefix) {
		return "", fmt.Errorf("invalid theme path %q; expected flash:themes/<name>.theme", path)
	}
	name := path[len(Prefix):]
	if len(name) <= len(".theme") || len(name) > 200 || name[0] == '.' || name[0] == '-' || !strings.HasSuffix(name, ".theme") {
		return "", fmt.Errorf("invalid theme path %q; expected flash:themes/<name>.theme", path)
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return "", fmt.Errorf("invalid theme path %q; expected flash:themes/<name>.theme", path)
		}
	}
	return name, nil
}

// Color validates and normalizes a color value.
func Color(value string) (string, error) {
	color := strings.ToLower(value)
	if strings.HasPrefix(color, "#") {
		if len(color) != 7 {
			return "", fmt.Errorf("invalid color %q; expected #RRGGBB", value)
		}
		if _, err := hex.DecodeString(color[1:]); err != nil {
			return "", fmt.Errorf("invalid color %q; expected #RRGGBB", value)
		}
	} else if !slices.Contains(model.ColorNames(), color) {
		return "", fmt.Errorf("invalid color %q", value)
	}
	return color, nil
}

// Format serializes a nonempty palette as theme declarations.
func Format(palette map[string]string) (string, error) {
	if len(palette) == 0 {
		return "", fmt.Errorf("theme contains no color commands")
	}
	var result strings.Builder
	count := 0
	for _, role := range model.ColorRoles() {
		if value, ok := palette[role]; ok {
			color, err := Color(value)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&result, "color %s %s\n", role, color)
			count++
		}
	}
	if count != len(palette) {
		return "", fmt.Errorf("palette contains an unknown color role")
	}
	return result.String(), nil
}

// Parse reads color commands as data, never as executable CLI commands.
// Most roles omitted from a theme are left uncolored; file-listing roles can
// fall back to existing interface colors at render time.
func Parse(input io.Reader) (map[string]string, error) {
	palette := make(map[string]string)
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 256*1024)
	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "!") || strings.HasPrefix(text, "#") {
			continue
		}
		words := strings.Fields(strings.ToLower(text))
		if len(words) == 2 && (words[0] == "conf" && words[1] == "t" || words[0] == "color" && words[1] == "enable") ||
			len(words) == 1 && words[0] == "end" {
			continue
		}
		if len(words) != 3 || words[0] != "color" {
			return nil, fmt.Errorf("line %d: expected color <role> <color|#RRGGBB>", line)
		}
		role, color := words[1], words[2]
		if !slices.Contains(model.ColorRoles(), role) {
			return nil, fmt.Errorf("line %d: unknown color role %q", line, role)
		}
		color, err := Color(color)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		if _, exists := palette[role]; exists {
			return nil, fmt.Errorf("line %d: duplicate color role %q", line, role)
		}
		palette[role] = color
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read theme: %w", err)
	}
	if len(palette) == 0 {
		return nil, fmt.Errorf("theme contains no color commands")
	}
	return palette, nil
}
