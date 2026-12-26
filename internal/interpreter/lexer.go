package interpreter

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func tokenize(line string) ([]string, error) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "!") || strings.HasPrefix(line, "#") {
		return nil, nil
	}
	var words []string
	for len(line) > 0 {
		line = strings.TrimLeftFunc(line, unicode.IsSpace)
		if line == "" {
			break
		}
		var word strings.Builder
		for len(line) > 0 {
			r, size := utf8.DecodeRuneInString(line)
			if unicode.IsSpace(r) {
				break
			}
			switch r {
			case '"':
				escaped := false
				end := -1
				for i := 1; i < len(line); i++ {
					if escaped {
						escaped = false
					} else if line[i] == '\\' {
						escaped = true
					} else if line[i] == '"' {
						end = i
						break
					}
				}
				if end < 0 {
					return nil, fmt.Errorf("unterminated quoted string")
				}
				value, err := strconv.Unquote(line[:end+1])
				if err != nil {
					return nil, fmt.Errorf("invalid quoted string: %w", err)
				}
				word.WriteString(value)
				line = line[end+1:]
			case '\'':
				end := strings.IndexByte(line[1:], '\'')
				if end < 0 {
					return nil, fmt.Errorf("unterminated quoted string")
				}
				word.WriteString(line[1 : end+1])
				line = line[end+2:]
			case '\\':
				line = line[size:]
				if line == "" {
					return nil, fmt.Errorf("unfinished escape")
				}
				_, escapedSize := utf8.DecodeRuneInString(line)
				word.WriteString(line[:escapedSize])
				line = line[escapedSize:]
			default:
				word.WriteString(line[:size])
				line = line[size:]
			}
		}
		words = append(words, word.String())
	}
	return words, nil
}
