package interpreter

import (
	"regexp"
	"strings"

	"github.com/bitcanon/natt/internal/model"
)

// usageResult returns help text styled as a usage line.
func usageResult(text string) Result { return messageResult(text, model.RoleHelpUsage) }

// configResult styles configuration-style text, such as show running-config
// output and flash files displayed with more.
func configResult(text string) Result {
	var out outputBuilder
	for _, line := range strings.SplitAfter(text, "\n") {
		body := strings.TrimSuffix(line, "\n")
		switch {
		case body == "":
		case body == "!":
			out.styled(body, model.RoleConfigSeparator)
		case strings.HasPrefix(body, "Building configuration") || strings.HasPrefix(body, "Current configuration :"):
			out.styled(body, model.RoleConfigHeader)
		default:
			styleConfigLine(&out, body)
		}
		out.WriteString(line[len(body):])
	}
	return out.result()
}

// styleConfigLine splits one configuration line into words, keeping quoted
// strings intact, and styles each word by what it is.
func styleConfigLine(out *outputBuilder, line string) {
	index := 0
	command := true
	for pos := 0; pos < len(line); {
		if line[pos] == ' ' || line[pos] == '\t' {
			out.WriteByte(line[pos])
			pos++
			continue
		}
		end := pos
		quoted := line[pos] == '"'
		for end < len(line) {
			if quoted && line[end] == '\\' && end+1 < len(line) {
				end += 2
				continue
			}
			if quoted && end > pos && line[end] == '"' {
				end++
				break
			}
			if !quoted && (line[end] == ' ' || line[end] == '\t') {
				break
			}
			end++
		}
		word := line[pos:end]
		switch {
		case quoted:
			out.styled(word, model.RoleConfigString)
		case command:
			out.styled(word, model.RoleConfigCommand)
			command = index == 0 && word == "no"
		case isNumber(word):
			out.styled(word, model.RoleConfigNumber)
		default:
			out.styled(word, model.RoleConfigArgument)
		}
		index++
		pos = end
	}
}

func isNumber(word string) bool {
	if word == "" {
		return false
	}
	for _, r := range word {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// logLine matches "*<timestamp>: %<facility>-<severity>-<event>: <message>".
var logLine = regexp.MustCompile(`^(\*.+?): (%.+?)-(\d)-(.+?): (.*)$`)

func styleLogLine(out *outputBuilder, line string) {
	match := logLine.FindStringSubmatch(line)
	if match == nil {
		out.styled(line, model.RoleLogMessage)
		return
	}
	out.styled(match[1], model.RoleLogTimestamp)
	out.WriteString(": ")
	out.styled(match[2], model.RoleLogFacility)
	out.WriteByte('-')
	out.styled(match[3], model.RoleLogSeverity)
	out.WriteByte('-')
	out.styled(match[4], model.RoleLogEvent)
	out.WriteString(": ")
	out.styled(match[5], model.RoleLogMessage)
}

// ConfirmPromptSpans styles the question and the [y/N] choices of a
// confirmation prompt.
func ConfirmPromptSpans(prompt string) []OutputSpan {
	choices := strings.LastIndex(prompt, "[")
	if choices < 0 {
		return []OutputSpan{{Start: 0, End: len(strings.TrimRight(prompt, " ")), Role: model.RoleConfirmQuestion}}
	}
	spans := []OutputSpan{}
	if question := len(strings.TrimRight(prompt[:choices], " ")); question > 0 {
		spans = append(spans, OutputSpan{Start: 0, End: question, Role: model.RoleConfirmQuestion})
	}
	return append(spans, OutputSpan{Start: choices, End: len(strings.TrimRight(prompt, " ")), Role: model.RoleConfirmChoices})
}
