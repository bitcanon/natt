package cmd

import (
	"image/color"
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

var ansiColors = map[string]int{
	"black": 0, "red": 1, "green": 2, "yellow": 3,
	"blue": 4, "magenta": 5, "cyan": 6, "white": 7,
	"bright-black": 8, "bright-red": 9, "bright-green": 10, "bright-yellow": 11,
	"bright-blue": 12, "bright-magenta": 13, "bright-cyan": 14, "bright-white": 15,
}

func localColorProfile() colorprofile.Profile {
	if os.Getenv("NO_COLOR") != "" || !term.IsTerminal(os.Stdout.Fd()) {
		return colorprofile.NoTTY
	}
	return colorprofile.Detect(os.Stdout, os.Environ())
}

func remoteColorProfile(terminal string) colorprofile.Profile {
	return colorprofile.Env([]string{"TERM=" + terminal})
}

func terminalColor(value string, profile colorprofile.Profile) color.Color {
	if code, ok := ansiColors[value]; ok {
		return profile.Convert(ansi.BasicColor(code))
	}
	if strings.HasPrefix(value, "#") {
		return profile.Convert(lipgloss.Color(value))
	}
	return nil
}

func colorText(text, role string, colors model.Colors, profile colorprofile.Profile) string {
	if profile < colorprofile.ANSI || colors.Disabled || text == "" {
		return text
	}
	color := terminalColor(colors.Color(role), profile)
	if color == nil {
		return text
	}
	return ansi.NewStyle().ForegroundColor(color).String() + text + "\x1b[0m"
}

func renderSpans(text string, spans []interpreter.OutputSpan, colors model.Colors, profile colorprofile.Profile) string {
	if profile < colorprofile.ANSI || colors.Disabled || len(spans) == 0 {
		return text
	}
	var out strings.Builder
	pos := 0
	for _, span := range spans {
		start, end := max(span.Start, pos), min(span.End, len(text))
		if start >= end || start >= len(text) {
			continue
		}
		out.WriteString(text[pos:start])
		out.WriteString(colorText(text[start:end], span.Role, colors, profile))
		pos = end
	}
	out.WriteString(text[pos:])
	return out.String()
}

func promptStyle(colors model.Colors, profile colorprofile.Profile) lipgloss.Style {
	style := lipgloss.NewStyle()
	if profile < colorprofile.ANSI || colors.Disabled {
		return style
	}
	if color := terminalColor(colors.Color("prompt"), profile); color != nil {
		return style.Foreground(color)
	}
	return style
}
