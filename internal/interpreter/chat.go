package interpreter

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bitcanon/natt/internal/auth"
)

const maxChatMessageBytes = 2048

func chatQuotedRecipient(line string) bool {
	line = strings.TrimLeftFunc(line, unicode.IsSpace)
	index := strings.IndexFunc(line, unicode.IsSpace)
	if index < 0 {
		return false
	}
	rest := strings.TrimLeftFunc(line[index:], unicode.IsSpace)
	return strings.HasPrefix(rest, `"`) || strings.HasPrefix(rest, "'")
}

func parseChat(args []string, quotedRecipient bool) (recipient, message string, list bool, err error) {
	if len(args) == 1 && strings.EqualFold(args[0], "users") && !quotedRecipient {
		return "", "", true, nil
	}
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
		return "", "", false, fmt.Errorf(usageChat)
	}
	recipient = args[0]
	if !utf8.ValidString(recipient) || strings.IndexFunc(recipient, unicode.IsControl) >= 0 {
		return "", "", false, fmt.Errorf("chat messages and recipients must not contain control characters")
	}
	if len(args) == 1 {
		return recipient, "", false, nil
	}
	message = strings.TrimSpace(strings.Join(args[1:], " "))
	if message == "" {
		return "", "", false, fmt.Errorf("chat message must not be empty")
	}
	if len(message) > maxChatMessageBytes {
		return "", "", false, fmt.Errorf("chat message exceeds %d bytes", maxChatMessageBytes)
	}
	if !utf8.ValidString(message) || strings.IndexFunc(message, unicode.IsControl) >= 0 {
		return "", "", false, fmt.Errorf("chat messages and recipients must not contain control characters")
	}
	return recipient, message, false, nil
}

func parseChatMute(args []string, quotedRecipient bool) (target string, mute, action bool, err error) {
	if quotedRecipient || len(args) < 2 ||
		!strings.EqualFold(args[0], "mute") && !strings.EqualFold(args[0], "unmute") {
		return "", false, false, nil
	}
	if len(args) != 2 {
		return "", false, true, fmt.Errorf("usage: chat %s <user>", strings.ToLower(args[0]))
	}
	target, _, _, err = parseChat(args[1:], true)
	return target, strings.EqualFold(args[0], "mute"), true, err
}

// InChat reports whether input is being sent to a chat recipient.
func (s *Session) InChat() bool { return s.chatRecipient != "" }

func (s *Session) chat(args []string, quotedRecipient bool) (Result, error) {
	target, mute, action, err := parseChatMute(args, quotedRecipient)
	if err != nil {
		return Result{}, err
	}
	if action {
		if mute && auth.FindUser(s.runtime.Running(), target) == nil {
			online := false
			for _, user := range s.runtime.ChatUsers() {
				if strings.EqualFold(user.Name, target) {
					online = true
					break
				}
			}
			if !online {
				return Result{}, fmt.Errorf("user %q not found", target)
			}
		}
		changed, err := s.runtime.SetChatMute(s.id, target, mute)
		if err != nil {
			return Result{}, err
		}
		if mute && changed {
			return messageResult(fmt.Sprintf("Muted %s.\n", target), "success"), nil
		}
		if mute {
			return Result{Output: fmt.Sprintf("%s is already muted.\n", target)}, nil
		}
		if changed {
			return messageResult(fmt.Sprintf("Unmuted %s.\n", target), "success"), nil
		}
		return Result{Output: fmt.Sprintf("%s is not muted.\n", target)}, nil
	}
	recipient, message, list, err := parseChat(args, quotedRecipient)
	if err != nil {
		return Result{}, err
	}
	if list {
		var out strings.Builder
		users := s.runtime.ChatUsers()
		if len(users) == 0 {
			return Result{Output: "No users online.\n"}, nil
		}
		out.WriteString("Online sessions:\n")
		for _, user := range users {
			label := user.Label
			if label == "" {
				label = "local"
			}
			fmt.Fprintf(&out, "  %s (%s)\n", user.Name, label)
		}
		return Result{Output: out.String(), PageOutput: true}, nil
	}
	if len(args) == 1 {
		name, err := s.runtime.ChatRecipient(s.id, recipient)
		if err != nil {
			return Result{}, err
		}
		s.chatRecipient = name
		return Result{Output: fmt.Sprintf("Chatting with %s. Type exit to leave.\n", name)}, nil
	}
	if err := s.runtime.SendChat(s.id, recipient, message); err != nil {
		return Result{}, err
	}
	return messageResult(fmt.Sprintf("Message sent to %s.\n", recipient), "success"), nil
}

func (s *Session) chatLine(line string) (Result, error) {
	line = strings.TrimSpace(line)
	if strings.EqualFold(line, "exit") {
		name := s.chatRecipient
		s.chatRecipient = ""
		return Result{Output: fmt.Sprintf("Left chat with %s.\n", name)}, nil
	}
	if line == "" {
		return Result{}, nil
	}
	_, message, _, err := parseChat([]string{s.chatRecipient, line}, true)
	if err != nil {
		return Result{}, err
	}
	return Result{}, s.runtime.SendChat(s.id, s.chatRecipient, message)
}
