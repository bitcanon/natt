package interpreter

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/bitcanon/natt/internal/model"
)

// usageResult returns help text styled as a usage line.
func usageResult(text string) Result { return messageResult(text, model.RoleHelpUsage) }

// configResult styles configuration-style text, such as show running-config
// output and flash files displayed with more.
func configResult(text string, cfg *model.Config) Result {
	var out outputBuilder
	var section string
	var task *model.Task
	var tasks map[int]*model.Task
	if cfg != nil {
		tasks = make(map[int]*model.Task, len(cfg.Tasks))
		for i := range cfg.Tasks {
			tasks[cfg.Tasks[i].ID] = &cfg.Tasks[i]
		}
	}
	now := time.Now()
	for _, line := range strings.SplitAfter(text, "\n") {
		body := strings.TrimSuffix(line, "\n")
		header := body != "" && body[0] != ' ' && body[0] != '\t'
		if header {
			section, task = "", nil
			if cfg != nil {
				words, err := tokenize(body)
				if err == nil && len(words) == 2 {
					switch words[0] {
					case "task":
						id, err := strconv.Atoi(words[1])
						if err == nil {
							task = tasks[id]
							if task != nil {
								section = "task"
							}
						}
					case "project", "tag", "user", "access-list":
						section = words[0]
					}
				}
			}
		}
		switch {
		case body == "":
		case body == "!":
			out.styled(body, model.RoleConfigSeparator)
		case strings.HasPrefix(body, "Current configuration : "):
			const prefix = "Current configuration : "
			size, ok := strings.CutSuffix(strings.TrimPrefix(body, prefix), " bytes")
			if ok && isNumber(size) {
				out.styled(prefix, model.RoleConfigHeader)
				out.styled(size, model.RoleConfigNumber)
				out.styled(" bytes", model.RoleConfigHeader)
			} else {
				out.styled(body, model.RoleConfigHeader)
			}
		case strings.HasPrefix(body, "Building configuration"):
			out.styled(body, model.RoleConfigHeader)
		default:
			styleConfigLine(&out, body, section, header, task, now)
		}
		out.WriteString(line[len(body):])
	}
	return out.result()
}

// styleConfigLine splits one configuration line into words, keeping quoted
// strings intact, and styles each word by what it is.
func styleConfigLine(out *outputBuilder, line, section string, header bool, task *model.Task, now time.Time) {
	index := 0
	command := true
	field := ""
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
		if index == 0 {
			field = word
		}
		role := configValueRole(section, header, field, word, index, task, now)
		switch {
		case role != "":
			out.styled(word, role)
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

func configValueRole(section string, header bool, field, word string, index int, task *model.Task, now time.Time) string {
	if index == 0 {
		if section == "access-list" && !header && isNumber(word) {
			return model.RoleConfigNumber
		}
		return ""
	}
	if header {
		if index != 1 {
			return ""
		}
		if field == "version" {
			return model.RoleConfigNumber
		}
		switch section {
		case "task":
			return model.RoleTaskID
		case "project":
			return model.RoleProjectName
		case "tag":
			return model.RoleTagName
		case "user":
			return model.RoleShowClientUser
		}
		return ""
	}
	if section == "task" || section == "project" {
		if index == 1 {
			switch field {
			case "status":
				return statusRole(word)
			case "priority":
				return priorityRole(word)
			case "due":
				if section == "task" && task != nil {
					return dueRole(*task, now)
				}
				if section == "project" {
					return dueDateRole(word, now)
				}
			}
		}
	}
	switch section {
	case "task":
		switch field {
		case "title":
			return model.RoleTaskTitle
		case "owner":
			return model.RoleTaskOwner
		case "assign":
			return model.RoleTaskAssignee
		case "project":
			return model.RoleTaskProject
		case "tag":
			return model.RoleTaskTags
		case "completed-date":
			return model.RoleTaskCompletedDate
		case "url":
			return model.RoleTaskURL
		case "ticket-id":
			return model.RoleTaskTicketID
		case "notes":
			if index == 1 {
				return model.RoleTaskNoteNumber
			}
			return model.RoleTaskNoteText
		}
	case "project":
		switch field {
		case "description":
			return model.RoleProjectDescription
		case "color":
			return model.RoleProjectColor
		case "owner":
			return model.RoleProjectOwner
		case "url":
			return model.RoleProjectURL
		}
	case "tag":
		if field == "description" {
			return model.RoleTagDescription
		}
	}
	return ""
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
