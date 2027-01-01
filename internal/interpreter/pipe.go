package interpreter

import (
	"fmt"
	"regexp"
	"strings"
)

const usagePipe = "usage: <command> | include|exclude|begin <text>"

var pipeFilterChoices = []Completion{
	{"begin", "Show lines starting at the first match"},
	{"exclude", "Exclude matching lines"},
	{"include", "Include matching lines"},
}

type outputFilter struct {
	kind string
	re   *regexp.Regexp
}

// splitPipe splits an unquoted "| filter text" suffix from a command line.
func splitPipe(line string) (string, *outputFilter, error) {
	if i := pipeIndex(line); i >= 0 {
		filter, err := parseFilter(line[i+1:])
		return line[:i], filter, err
	}
	return line, nil, nil
}

func pipeIndex(line string) int {
	var quote rune
	escaped := false
	for i, r := range line {
		switch {
		case escaped:
			escaped = false
		case quote != 0:
			if r == '\\' && quote == '"' {
				escaped = true
			} else if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '|':
			return i
		}
	}
	return -1
}

func parseFilter(text string) (*outputFilter, error) {
	fields := strings.Fields(text)
	if len(fields) < 2 {
		return nil, fmt.Errorf(usagePipe)
	}
	kinds := make([]string, len(pipeFilterChoices))
	for i, choice := range pipeFilterChoices {
		kinds[i] = choice.Value
	}
	kind, err := resolve(fields[0], kinds)
	if err != nil {
		return nil, fmt.Errorf(usagePipe)
	}
	pattern := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), fields[0]))
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return nil, fmt.Errorf("invalid filter expression: %v", err)
	}
	return &outputFilter{kind: kind, re: re}, nil
}

// apply keeps the matching lines and remaps the styling spans onto them.
func (f *outputFilter) apply(result Result) Result {
	if result.Output == "" {
		return result
	}
	var out strings.Builder
	var spans []OutputSpan
	started := false
	for start := 0; start < len(result.Output); {
		end := len(result.Output)
		if i := strings.IndexByte(result.Output[start:], '\n'); i >= 0 {
			end = start + i + 1
		}
		match := f.re.MatchString(strings.TrimSuffix(result.Output[start:end], "\n"))
		keep := match
		switch f.kind {
		case "exclude":
			keep = !match
		case "begin":
			started = started || match
			keep = started
		}
		if keep {
			offset := out.Len() - start
			for _, span := range result.Spans {
				if span.Start >= start && span.End <= end {
					spans = append(spans, OutputSpan{Start: span.Start + offset, End: span.End + offset, Role: span.Role})
				}
			}
			out.WriteString(result.Output[start:end])
		}
		start = end
	}
	result.Output, result.Spans = out.String(), spans
	result.PageOutput = result.PageOutput && result.Output != ""
	return result
}
