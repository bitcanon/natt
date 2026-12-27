package cmd

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/charmbracelet/x/ansi"
)

type shellModel struct {
	session    *interpreter.Session
	input      textinput.Model
	history    []string
	pos        int
	draft      string
	quit       bool
	confirm    bool
	deleteTask int
}

func runShell(session *interpreter.Session) error {
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	if _, err := tea.NewProgram(shellModel{session: session, input: input}).Run(); err != nil {
		return fmt.Errorf("run interactive prompt: %w", err)
	}
	return nil
}

func (m shellModel) Init() tea.Cmd { return textinput.Blink }

func (m shellModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "ctrl+l":
			// The inline renderer only clears its own view, not earlier output.
			return m, tea.Sequence(tea.Raw(ansi.CursorHomePosition+ansi.EraseEntireScreen), tea.ClearScreen)
		case "ctrl+c":
			m.input.SetValue("")
			m.pos = len(m.history)
			if m.confirm {
				m.confirm = false
				m.input.Prompt = m.session.Prompt()
				message := m.cancelConfirmation()
				return m, tea.Println(message)
			}
			return m, nil
		case "ctrl+d":
			if m.input.Value() == "" {
				if m.confirm {
					m.confirm = false
					m.input.Prompt = m.session.Prompt()
					message := m.cancelConfirmation()
					return m, tea.Println(message)
				}
				m.quit = true
				return m, tea.Quit
			}
		case "up":
			if m.pos > 0 {
				if m.pos == len(m.history) {
					m.draft = m.input.Value()
				}
				m.pos--
				m.input.SetValue(m.history[m.pos])
				m.input.CursorEnd()
			}
			return m, nil
		case "down":
			if m.pos < len(m.history) {
				m.pos++
				value := m.draft
				if m.pos < len(m.history) {
					value = m.history[m.pos]
				}
				m.input.SetValue(value)
				m.input.CursorEnd()
			}
			return m, nil
		case "tab", "?":
			if !m.confirm && (key.String() == "tab" || !inQuote(m.input.Value(), m.input.Position())) {
				return m.complete(key.String() == "?")
			}
		case "enter":
			line := m.input.Value()
			transcript := m.input.Prompt + line
			if m.confirm {
				answer := strings.ToLower(strings.TrimSpace(line))
				m.input.SetValue("")
				if answer != "" && answer != "y" && answer != "yes" && answer != "n" && answer != "no" {
					return m, tea.Println(transcript + "\nPlease answer yes or no.")
				}
				m.confirm = false
				m.input.Prompt = m.session.Prompt()
				if answer == "y" || answer == "yes" {
					var result interpreter.Result
					var err error
					if m.deleteTask != 0 {
						id := m.deleteTask
						m.deleteTask = 0
						result, err = m.session.ConfirmDeleteTask(id)
					} else {
						result, err = m.session.ConfirmReload()
					}
					m.input.Prompt = m.session.Prompt()
					if err != nil {
						return m, tea.Println(transcript + "\n% " + err.Error())
					}
					return m, tea.Println(transcript + "\n" + strings.TrimSuffix(result.Output, "\n"))
				}
				message := m.cancelConfirmation()
				return m, tea.Println(transcript + "\n" + message)
			}
			if strings.TrimSpace(line) != "" {
				m.history = append(m.history, line)
				m.pos = len(m.history)
				m.draft = ""
			}
			result, err := m.session.Execute(line)
			m.input.Prompt = m.session.Prompt()
			if err != nil {
				return m, tea.Println(transcript + "\n% " + err.Error())
			}
			m.input.SetValue("")
			if result.ConfirmReload {
				m.confirm = true
				m.input.Prompt = "Discard unsaved changes? [y/N] "
				return m, tea.Println(transcript)
			}
			if result.ConfirmDeleteTask != 0 {
				m.confirm = true
				m.deleteTask = result.ConfirmDeleteTask
				m.input.Prompt = fmt.Sprintf("Delete task %d? [y/N] ", m.deleteTask)
				return m, tea.Println(transcript)
			}
			if result.Output != "" {
				transcript += "\n" + strings.TrimSuffix(result.Output, "\n")
			}
			if result.Exit {
				m.quit = true
				return m, tea.Sequence(tea.Println(transcript), tea.Quit)
			}
			return m, tea.Println(transcript)
		}
	}
	var command tea.Cmd
	m.input, command = m.input.Update(msg)
	return m, command
}

func (m *shellModel) cancelConfirmation() string {
	if m.deleteTask != 0 {
		m.deleteTask = 0
		return "Task deletion cancelled."
	}
	return "Reload cancelled."
}

func (m shellModel) complete(help bool) (tea.Model, tea.Cmd) {
	line := []rune(m.input.Value())
	position := m.input.Position()
	before := string(line[:position])
	display := m.input.Prompt + m.input.Value()
	if help {
		display = m.input.Prompt + before + "?" + string(line[position:])
		choices := append(m.session.ArgumentHelp(before), m.session.CompletionHelp(before)...)
		usage := m.session.CompletionUsage(before)
		canExecute := position == len(line) && (strings.HasSuffix(before, " ") || strings.HasSuffix(before, "\t")) && m.session.CanExecute(before)
		if len(choices) == 0 && usage == "" && !canExecute {
			return m, nil
		}
		width := 0
		for _, choice := range choices {
			width = max(width, lipgloss.Width(choice.Value))
		}
		var output strings.Builder
		if usage != "" {
			fmt.Fprintf(&output, "\n%% %s", usage)
		}
		for _, choice := range choices {
			fmt.Fprintf(&output, "\n  %s%s%s", choice.Value, strings.Repeat(" ", width-lipgloss.Width(choice.Value)+2), choice.Description)
		}
		if canExecute {
			output.WriteString("\n  " + interpreter.ExecutableHint)
		}
		return m, tea.Println(display + output.String())
	}
	matches := m.session.Complete(before)
	if len(matches) == 0 {
		return m, nil
	}
	if len(matches) == 1 {
		start := position
		for start > 0 && !unicode.IsSpace(line[start-1]) {
			start--
		}
		end := position
		for end < len(line) && !unicode.IsSpace(line[end]) {
			end++
		}
		replacement := matches[0]
		if strings.IndexFunc(replacement, unicode.IsSpace) >= 0 || strings.ContainsAny(replacement, "'\"\\") {
			replacement = strconv.Quote(replacement)
		}
		if end == len(line) {
			replacement += " "
		}
		m.input.SetValue(string(line[:start]) + replacement + string(line[end:]))
		m.input.SetCursor(start + len([]rune(replacement)))
		if position == end && end == len(line) && strings.EqualFold(string(line[start:position]), matches[0]) {
			next := m.session.Complete(m.input.Value())
			if len(next) > 0 {
				return m, tea.Println(display + "\n  " + strings.Join(next, "  "))
			}
		}
		return m, nil
	}
	if len(matches) > 1 {
		prefix := []rune(matches[0])
		for _, match := range matches[1:] {
			other := []rune(match)
			i := 0
			for i < len(prefix) && i < len(other) && unicode.ToLower(prefix[i]) == unicode.ToLower(other[i]) {
				i++
			}
			prefix = prefix[:i]
		}
		start := position
		for start > 0 && !unicode.IsSpace(line[start-1]) {
			start--
		}
		typed := line[start:position]
		if len(prefix) > len(typed) && strings.IndexFunc(string(prefix), unicode.IsSpace) < 0 && !strings.ContainsAny(string(prefix), "'\"\\") {
			extension := string(prefix[len(typed):])
			m.input.SetValue(string(line[:position]) + extension + string(line[position:]))
			m.input.SetCursor(position + len([]rune(extension)))
		}
	}
	return m, tea.Println(display + "\n  " + strings.Join(matches, "  "))
}

func inQuote(line string, position int) bool {
	var quote rune
	escaped := false
	for _, r := range []rune(line)[:position] {
		if escaped {
			escaped = false
		} else if r == '\\' && quote != '\'' {
			escaped = true
		} else if quote == 0 && (r == '"' || r == '\'') {
			quote = r
		} else if quote == r {
			quote = 0
		}
	}
	return quote != 0 || escaped
}

func (m shellModel) View() tea.View {
	if m.quit {
		return tea.NewView("")
	}
	return tea.NewView(m.input.View())
}
