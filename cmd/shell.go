package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"os/user"
	"strconv"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
	"github.com/bitcanon/natt/internal/theme"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

// The repeated home sequence identifies a clear after Bubble Tea flushes it.
const clearScreenSequence = ansi.CursorHomePosition + ansi.EraseEntireScreen + ansi.CursorHomePosition

type shellOutput struct {
	io.Writer
	cleared chan struct{}
	done    chan struct{}
}

func (w *shellOutput) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	if n != len(p) && err == nil {
		err = io.ErrShortWrite
	}
	if err == nil && bytes.Contains(p, []byte(clearScreenSequence)) {
		select {
		case w.cleared <- struct{}{}:
		default:
		}
	}
	return n, err
}

type terminalShellOutput struct {
	term.File
	*shellOutput
}

func (w terminalShellOutput) Write(p []byte) (int, error) { return w.shellOutput.Write(p) }

func newShellOutput(output io.Writer) (*shellOutput, io.Writer) {
	w := &shellOutput{Writer: output, cleared: make(chan struct{}, 1), done: make(chan struct{})}
	if file, ok := output.(term.File); ok {
		return w, terminalShellOutput{File: file, shellOutput: w}
	}
	return w, w
}

type shellModel struct {
	session       *interpreter.Session
	input         textinput.Model
	history       []string
	pos           int
	draft         string
	quit          bool
	confirm       bool
	deleteTask    int
	deleteProject *interpreter.ProjectDeleteConfirmation
	flashConfirm  *interpreter.FlashConfirmation
	width         int
	height        int
	page          string
	pageSpans     []interpreter.OutputSpan
	paging        bool
	pageBusy      bool
	pageQueue     []pageAdvance
	pageQuit      bool
	passwordStage int
	passwordFirst string
	notesEditing  bool
	notesLines    []string
	clearing      bool
	clearInput    []tea.Msg
	output        *shellOutput
	colorProfile  colorprofile.Profile
	promptText    string
	promptSpans   []interpreter.OutputSpan
	promptColorOn bool
	promptStyled  bool
	cursorColor   color.Color
	commandFailed bool
	pendingChat   *nruntime.ChatMessage
}

type pagePrintedMsg struct{}
type screenClearedMsg struct{}
type chatReceivedMsg struct{ message nruntime.ChatMessage }

type pageAdvance uint8

const (
	pageScreen pageAdvance = iota
	pageLine
)

func runShell(session *interpreter.Session) error {
	currentUser, err := user.Current()
	if err != nil {
		return fmt.Errorf("find current user for local shell: %w", err)
	}
	if currentUser.Username == "" {
		return fmt.Errorf("find current user for local shell: username is empty")
	}
	session.SetLocalUser(currentUser.Username)
	if err := session.StartInteractive(); err != nil {
		return err
	}
	defer session.Close()
	input := newShellInput(session)
	output, writer := newShellOutput(os.Stdout)
	defer close(output.done)
	m := shellModel{session: session, input: input, output: output, colorProfile: localColorProfile()}
	m.setSessionPrompt()
	m.syncPromptStyle()
	if _, err := tea.NewProgram(m, tea.WithOutput(writer)).Run(); err != nil {
		return fmt.Errorf("run interactive prompt: %w", err)
	}
	return nil
}

func newShellInput(session *interpreter.Session) textinput.Model {
	input := textinput.New()
	input.Prompt = session.Prompt()
	input.Focus()
	return input
}

func (m shellModel) Init() tea.Cmd { return tea.Batch(textinput.Blink, m.waitForChat()) }

func (m shellModel) waitForChat() tea.Cmd {
	inbox := m.session.ChatMessages()
	if inbox == nil || m.output == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case message, ok := <-inbox:
			if ok {
				return chatReceivedMsg{message}
			}
			return nil
		case <-m.output.done:
			return nil
		}
	}
}

func (m *shellModel) flushChat() tea.Cmd {
	if m.pendingChat == nil || m.clearing || m.paging || m.quit {
		return nil
	}
	message := *m.pendingChat
	m.pendingChat = nil
	name := message.From.Name
	if message.ShowSession && message.From.Label != "" {
		name += " (" + message.From.Label + ")"
	}
	colors := m.session.Colors()
	text := colorText("["+message.SentAt.Format("15:04")+"]", "chat-time", colors, m.colorProfile) + " " +
		colorText(name, "chat-user", colors, m.colorProfile) +
		colorText("#", "chat-separator", colors, m.colorProfile) + " " + message.Text
	return tea.Sequence(tea.Println(text), m.waitForChat())
}

func (m shellModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.syncPromptStyle()
	if received, ok := msg.(chatReceivedMsg); ok {
		m.pendingChat = &received.message
		command := m.flushChat()
		return m, command
	}
	if _, ok := msg.(screenClearedMsg); ok {
		pending := m.clearInput
		m.clearing = false
		m.clearInput = nil
		var commands []tea.Cmd
		for _, input := range pending {
			updated, command := m.Update(input)
			m = updated.(shellModel)
			commands = append(commands, command)
		}
		commands = append(commands, m.flushChat())
		return m, tea.Sequence(commands...)
	}
	if m.clearing {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg:
			m.clearInput = append(m.clearInput, msg)
			return m, nil
		}
	}
	if _, ok := msg.(pagePrintedMsg); ok {
		m.pageBusy = false
		if m.page == "" || m.pageQuit {
			m.page = ""
			m.pageSpans = nil
			m.paging = false
			m.pageQueue = nil
			m.pageQuit = false
			command := m.flushChat()
			return m, command
		}
		if len(m.pageQueue) > 0 {
			advance := m.pageQueue[0]
			m.pageQueue = m.pageQueue[1:]
			return m.nextPage(advance)
		}
		return m, nil
	}
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		if size.Width > 0 {
			m.width = size.Width
			m.syncInputWidth()
		}
		if size.Height > 0 {
			m.height = size.Height
		}
	}
	if paste, ok := msg.(tea.PasteMsg); ok && strings.ContainsAny(paste.Content, "\r\n") {
		return m.pasteLines(paste.Content)
	}
	if key, ok := msg.(tea.KeyPressMsg); ok {
		if key.String() == "ctrl+l" {
			m.clearing = true
			return m, tea.Sequence(tea.Raw(clearScreenSequence), tea.ClearScreen, func() tea.Msg {
				select {
				case <-m.output.cleared:
					return screenClearedMsg{}
				case <-m.output.done:
					return nil
				}
			})
		}
		if m.passwordStage != 0 {
			switch key.String() {
			case "ctrl+c", "ctrl+d", "esc":
				m.resetPassword()
				return m, tea.Println("Password change cancelled.")
			case "enter":
				password := m.input.Value()
				m.input.SetValue("")
				if m.passwordStage == 1 {
					if password == "" {
						return m, tea.Println(m.colorText("% Password must not be empty.", "error"))
					}
					m.passwordFirst = password
					m.passwordStage = 2
					m.input.Prompt = "Confirm password: "
					return m, nil
				}
				if password != m.passwordFirst {
					m.resetPassword()
					return m, tea.Println(m.colorText("% Passwords do not match.", "error"))
				}
				err := m.session.SetPassword(password)
				m.resetPassword()
				if err != nil {
					return m, tea.Println(m.colorText("% "+err.Error(), "error"))
				}
				return m, tea.Println(m.colorText("Password updated.", "success"))
			}
			var command tea.Cmd
			m.input, command = m.input.Update(msg)
			return m, command
		}
		if m.notesEditing {
			switch key.String() {
			case "ctrl+c", "ctrl+d", "esc":
				m.notesEditing = false
				m.notesLines = nil
				m.input.SetValue("")
				m.setSessionPrompt()
				return m, tea.Println("Notes editing cancelled.")
			case "enter":
				line := m.input.Value()
				display := line
				m.input.SetValue("")
				if line == "." {
					err := m.session.SetTaskNotes(m.notesLines)
					m.notesEditing = false
					m.notesLines = nil
					m.setSessionPrompt()
					if err != nil {
						m.commandFailed = true
						return m, tea.Println("> .\n" + m.colorText("% "+err.Error(), "error"))
					}
					m.commandFailed = false
					return m, tea.Println("> .")
				}
				if strings.HasSuffix(line, ".") && strings.Trim(strings.TrimSuffix(line, "."), "\\") == "" && len(line) > 1 {
					line = line[1:]
				}
				m.notesLines = append(m.notesLines, line)
				return m, tea.Println("> " + display)
			}
			var command tea.Cmd
			m.input, command = m.input.Update(msg)
			return m, command
		}
		if m.paging {
			if m.pageBusy {
				switch key.String() {
				case "space", "enter":
					if !m.pageQuit {
						advance := pageScreen
						if key.String() == "enter" {
							advance = pageLine
						}
						m.pageQueue = append(m.pageQueue, advance)
					}
				case "q", "ctrl+c":
					m.pageQueue = nil
					m.pageQuit = true
				}
				return m, nil
			}
			switch key.String() {
			case "space":
				return m.nextPage(pageScreen)
			case "enter":
				return m.nextPage(pageLine)
			case "q", "ctrl+c":
				m.page = ""
				m.pageSpans = nil
				m.paging = false
				command := m.flushChat()
				return m, command
			default:
				return m, nil
			}
		}
		switch key.String() {
		case "ctrl+c":
			m.input.SetValue("")
			m.pos = len(m.history)
			if m.confirm {
				m.confirm = false
				m.setSessionPrompt()
				message := m.cancelConfirmation()
				return m, tea.Println(message)
			}
			return m, nil
		case "ctrl+d":
			if m.input.Value() == "" {
				if m.confirm {
					m.confirm = false
					m.setSessionPrompt()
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
			if !m.confirm && !m.session.InChat() && (key.String() == "tab" || !inQuote(m.input.Value(), m.input.Position())) {
				return m.complete(key.String() == "?")
			}
		case "enter":
			m.commandFailed = false
			line := m.input.Value()
			prompt := m.input.Prompt
			promptSpans := append([]interpreter.OutputSpan(nil), m.currentPromptSpans()...)
			transcript := prompt + line
			sensitive := m.session.IsPasswordCommand(line)
			if sensitive && len(strings.Fields(line)) > 1 {
				transcript = m.input.Prompt + "password [redacted]"
			}
			if m.confirm {
				answer := strings.ToLower(strings.TrimSpace(line))
				m.input.SetValue("")
				if answer != "" && answer != "y" && answer != "yes" && answer != "n" && answer != "no" {
					return m, tea.Println(transcript + "\nPlease answer yes or no.")
				}
				m.confirm = false
				m.setSessionPrompt()
				if answer == "y" || answer == "yes" {
					var result interpreter.Result
					var err error
					if m.flashConfirm != nil {
						confirmation := m.flashConfirm
						m.flashConfirm = nil
						result, err = m.session.ConfirmFlash(confirmation)
					} else if m.deleteTask != 0 {
						id := m.deleteTask
						m.deleteTask = 0
						result, err = m.session.ConfirmDeleteTask(id)
					} else if m.deleteProject != nil {
						confirmation := m.deleteProject
						m.deleteProject = nil
						result, err = m.session.ConfirmDeleteProject(confirmation)
					} else {
						result, err = m.session.ConfirmReload()
					}
					m.setSessionPrompt()
					if err != nil {
						m.commandFailed = true
						return m, tea.Println(transcript + "\n" + m.colorText("% "+err.Error(), "error"))
					}
					return m, tea.Println(transcript + "\n" + strings.TrimSuffix(result.Output, "\n"))
				}
				message := m.cancelConfirmation()
				return m, tea.Println(transcript + "\n" + message)
			}
			if strings.TrimSpace(line) != "" && !sensitive {
				m.history = append(m.history, line)
				m.pos = len(m.history)
				m.draft = ""
			}
			wasChatting := m.session.InChat()
			result, err := m.session.Execute(line)
			m.syncPromptStyle()
			m.setSessionPrompt()
			m.input.SetValue("")
			if err != nil {
				if wasChatting {
					m.input.SetValue(line)
					m.input.CursorEnd()
				}
				m.commandFailed = true
				errorText := m.colorText("% "+err.Error(), "error")
				if errors.Is(err, nruntime.ErrChatMuted) {
					errorText = colorText("% "+err.Error(), "error",
						model.Colors{Palette: map[string]string{"error": "red"}}, m.colorProfile)
				}
				return m, tea.Println(m.render(transcript, promptSpans) + "\n" + errorText)
			}
			if result.RequestPassword {
				m.passwordStage = 1
				m.input.EchoMode = textinput.EchoNone
				m.input.Prompt = "Password: "
				return m, tea.Println(m.render(transcript, promptSpans))
			}
			if result.RequestNotes {
				m.notesEditing = true
				m.notesLines = nil
				m.input.Prompt = "> "
				return m, tea.Println(m.render(transcript, promptSpans) + "\nEnter notes. Finish with a single \".\" on its own line. (Ctrl+C to cancel.)")
			}
			if result.ConfirmReload {
				m.confirm = true
				m.input.Prompt = "Discard unsaved changes? [y/N] "
				return m, tea.Println(m.render(transcript, promptSpans))
			}
			if result.ConfirmDeleteTask != 0 {
				m.confirm = true
				m.deleteTask = result.ConfirmDeleteTask
				m.input.Prompt = fmt.Sprintf("Delete task %d? [y/N] ", m.deleteTask)
				return m, tea.Println(m.render(transcript, promptSpans))
			}
			if result.ConfirmDeleteProject != nil {
				m.confirm = true
				m.deleteProject = result.ConfirmDeleteProject
				m.input.Prompt = result.ConfirmDeleteProject.Prompt
				return m, tea.Println(m.render(transcript, promptSpans) + "\n" + strings.TrimSuffix(result.Output, "\n"))
			}
			if result.ConfirmFlash != nil {
				m.confirm = true
				m.flashConfirm = result.ConfirmFlash
				m.input.Prompt = result.ConfirmFlash.Prompt
				return m, tea.Println(m.render(transcript, promptSpans))
			}
			if result.Output != "" {
				transcript += "\n" + strings.TrimSuffix(result.Output, "\n")
			}
			spans := promptSpans
			offset := len(transcript) - len(strings.TrimSuffix(result.Output, "\n"))
			for _, span := range result.Spans {
				span.Start += offset
				span.End += offset
				spans = append(spans, span)
			}
			if result.PageOutput {
				m.page = transcript
				m.pageSpans = spans
				return m.nextPage(pageScreen)
			}
			if result.Exit {
				m.quit = true
				return m, tea.Sequence(tea.Println(m.render(transcript, spans)), tea.Quit)
			}
			return m, tea.Println(m.render(transcript, spans))
		}
	}
	var command tea.Cmd
	m.input, command = m.input.Update(msg)
	return m, command
}

func (m shellModel) pasteLines(content string) (tea.Model, tea.Cmd) {
	if m.confirm || m.passwordStage != 0 || m.paging {
		return m, tea.Println("% Multiline paste is unavailable during confirmation, password entry, or paging.")
	}
	content = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(content)
	parts := strings.Split(content, "\n")
	value := []rune(m.input.Value())
	position := m.input.Position()
	prefix, suffix := string(value[:position]), string(value[position:])
	var commands []tea.Cmd
	for i := 0; i < len(parts)-1; i++ {
		line := parts[i]
		if i == 0 {
			line = prefix + line
		}
		m.input.SetValue(line)
		m.input.CursorEnd()
		wasEditingNotes := m.notesEditing
		wasChatting := m.session.InChat()
		updated, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(shellModel)
		commands = append(commands, command)
		if m.commandFailed || m.confirm || m.passwordStage != 0 || m.paging || m.quit ||
			wasEditingNotes && !m.notesEditing || wasChatting != m.session.InChat() {
			if !m.quit && (strings.Join(parts[i+1:], "\n") != "" || suffix != "") {
				commands = append(commands, tea.Println("% Paste stopped; remaining lines were not run."))
			}
			return m, tea.Sequence(commands...)
		}
	}
	last := parts[len(parts)-1]
	m.input.SetValue(last + suffix)
	m.input.SetCursor(len([]rune(last)))
	return m, tea.Sequence(commands...)
}

func (m *shellModel) resetPassword() {
	m.passwordStage = 0
	m.passwordFirst = ""
	m.input.SetValue("")
	m.input.EchoMode = textinput.EchoNormal
	m.setSessionPrompt()
}

func (m shellModel) nextPage(advance pageAdvance) (tea.Model, tea.Cmd) {
	width, height := m.width, m.height
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}
	rows := max(1, height-1)
	if advance == pageLine {
		rows = 1
	}
	page, rest := splitPage(m.page, width, rows)
	m.page = rest
	print := tea.Println(m.render(strings.TrimSuffix(page, "\n"), m.pageSpans))
	var remaining []interpreter.OutputSpan
	for _, span := range m.pageSpans {
		if span.End > len(page) {
			span.Start = max(0, span.Start-len(page))
			span.End -= len(page)
			remaining = append(remaining, span)
		}
	}
	m.pageSpans = remaining
	if !m.paging && rest == "" {
		return m, print
	}
	m.paging = true
	m.pageBusy = true
	return m, tea.Sequence(print, func() tea.Msg { return pagePrintedMsg{} })
}

func splitPage(text string, width, rows int) (string, string) {
	row, col := 0, 0
	for i := 0; i < len(text); {
		if text[i] == '\n' {
			i++
			row++
			col = 0
			if row == rows {
				return text[:i], text[i:]
			}
			continue
		}
		cluster, cells := ansi.FirstGraphemeCluster(text[i:], ansi.GraphemeWidth)
		if col > 0 && col+cells > width {
			row++
			if row == rows {
				return text[:i], text[i:]
			}
			col = 0
		}
		col += cells
		i += len(cluster)
	}
	return text, ""
}

func (m *shellModel) cancelConfirmation() string {
	if m.flashConfirm != nil {
		m.flashConfirm = nil
		return "Operation cancelled."
	}
	if m.deleteTask != 0 {
		m.deleteTask = 0
		return "Task deletion cancelled."
	}
	if m.deleteProject != nil {
		m.deleteProject = nil
		return "Project deletion cancelled."
	}
	return "Reload cancelled."
}

func (m shellModel) complete(help bool) (tea.Model, tea.Cmd) {
	line := []rune(m.input.Value())
	position := m.input.Position()
	before := string(line[:position])
	display := m.render(m.input.Prompt+m.input.Value(), m.currentPromptSpans())
	flashChoices, err := m.session.FlashCompletion(before)
	if err != nil {
		return m, tea.Println(display + "\n" + m.colorText("% "+err.Error(), "error"))
	}
	if help {
		display = m.render(m.input.Prompt+before+"?"+string(line[position:]), m.currentPromptSpans())
		choices := m.session.ContextHelp(before)
		ordinaryChoices := len(choices)
		choices = append(choices, flashChoices...)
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
		for i, choice := range choices {
			value := m.colorText(choice.Value, "keyword")
			if i >= ordinaryChoices {
				value = colorFlashCompletion(choice.Value, m.session.Colors(), m.colorProfile)
			}
			fmt.Fprintf(&output, "\n  %s%s%s", value, strings.Repeat(" ", width-lipgloss.Width(choice.Value)+2), choice.Description)
		}
		if canExecute {
			output.WriteString("\n  " + interpreter.ExecutableHint)
		}
		return m, tea.Println(display + output.String())
	}
	matches := m.session.Complete(before)
	for _, choice := range flashChoices {
		matches = append(matches, choice.Value)
	}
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
		if end == len(line) && (replacement != "flash:" && replacement != theme.Prefix || m.session.CanExecute(string(line[:start])+replacement)) {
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
	if m.page != "" {
		if m.width > 0 {
			return tea.NewView(ansi.Truncate("--More--", m.width, ""))
		}
		return tea.NewView("--More--")
	}
	input := m.input
	input.Prompt = m.displayPrompt()
	if m.width > 0 {
		input.SetWidth(max(1, m.width-ansi.StringWidth(input.Prompt)-1))
		input.SetCursor(input.Position())
	}
	status := m.session.Status()
	top := m.session.InfobarTop()
	borderText := "╰─ "
	if top {
		borderText = "╭─ "
	}
	border := m.colorText(borderText, "prompt-parentheses")
	header := border + m.render(status.Text, status.Spans)
	if m.width > 0 && ansi.StringWidth(header) > m.width && status.LockHolder != "" {
		header = border + m.colorText("locked by "+status.LockHolder, "label")
	}
	if m.width > 0 {
		header = ansi.Truncate(header, m.width, "…")
	}
	if top {
		return tea.NewView(header + "\n" + input.View())
	}
	return tea.NewView(input.View() + "\n" + header)
}

func (m *shellModel) setSessionPrompt() {
	m.promptText, m.promptSpans = m.session.PromptWithSpans()
	m.input.Prompt = m.promptText
}

func (m shellModel) currentPromptSpans() []interpreter.OutputSpan {
	if m.confirm || m.passwordStage != 0 || m.input.Prompt != m.promptText {
		return nil
	}
	return m.promptSpans
}

func (m *shellModel) syncPromptStyle() {
	colors := m.session.Colors()
	if !m.confirm && m.passwordStage == 0 && !m.notesEditing {
		prompt, spans := m.session.PromptWithSpans()
		if m.input.Prompt == m.promptText || prompt == m.input.Prompt {
			m.promptText, m.promptSpans = prompt, spans
			m.input.Prompt = prompt
		}
	}
	m.syncInputWidth()
	enabled := m.colorProfile >= colorprofile.ANSI && len(colors.Palette) > 0
	if m.promptStyled && m.promptColorOn == enabled {
		return
	}
	styles := m.input.Styles()
	if !m.promptStyled {
		m.cursorColor = styles.Cursor.Color
	}
	m.promptColorOn, m.promptStyled = enabled, true
	styles.Focused.Prompt = lipgloss.NewStyle()
	styles.Blurred.Prompt = styles.Focused.Prompt
	if !enabled {
		styles.Cursor.Color = lipgloss.NoColor{}
	} else {
		styles.Cursor.Color = m.cursorColor
	}
	m.input.SetStyles(styles)
}

func (m shellModel) displayPrompt() string {
	prompt := m.render(m.input.Prompt, m.currentPromptSpans())
	if m.width > 0 {
		available := max(0, m.width-2)
		if width := ansi.StringWidth(prompt); width > available {
			if available == 0 {
				prompt = ""
			} else {
				prompt = ansi.TruncateLeft(prompt, width-available+1, "…")
			}
		}
	}
	return prompt
}

func (m *shellModel) syncInputWidth() {
	if m.width <= 0 {
		return
	}
	width := max(1, m.width-ansi.StringWidth(m.displayPrompt())-1)
	if m.input.Width() != width {
		m.input.SetWidth(width)
		m.input.SetCursor(m.input.Position())
	}
}

func (m shellModel) colorText(text, role string) string {
	return colorText(text, role, m.session.Colors(), m.colorProfile)
}

func (m shellModel) render(text string, spans []interpreter.OutputSpan) string {
	return renderSpans(text, spans, m.session.Colors(), m.colorProfile)
}
