package services

import (
	"fmt"
	"regexp"
	"strings"
)

// GlobToRegex converts an Rclone glob pattern to an equivalent regular expression
// and indicates whether the pattern targets directories only.
func GlobToRegex(pattern string) (*regexp.Regexp, error) {
	re, _, err := GlobToRegexWithMeta(pattern)
	return re, err
}

// GlobToRegexWithMeta converts an Rclone glob pattern to an equivalent regular expression
// and returns whether the pattern was a directory-only pattern (ends with `/`).
func GlobToRegexWithMeta(pattern string) (*regexp.Regexp, bool, error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return nil, false, fmt.Errorf("empty filter pattern")
	}

	isRooted := strings.HasPrefix(pattern, "/")
	if isRooted {
		pattern = strings.TrimPrefix(pattern, "/")
	}

	isDirPattern := strings.HasSuffix(pattern, "/")
	if isDirPattern {
		pattern = strings.TrimSuffix(pattern, "/")
	}

	hasLeadingDoublestar := strings.HasPrefix(pattern, "**/")
	if hasLeadingDoublestar {
		pattern = strings.TrimPrefix(pattern, "**/")
	}

	var sb strings.Builder
	if isRooted && !hasLeadingDoublestar {
		sb.WriteString("^")
	} else {
		sb.WriteString("(?:^|.*/)")
	}

	inClass := false
	braceDepth := 0
	i := 0
	for i < len(pattern) {
		c := pattern[i]

		if inClass {
			if c == ']' {
				inClass = false
				sb.WriteByte(']')
			} else {
				sb.WriteByte(c)
			}
			i++
			continue
		}

		switch c {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				i++
				if i+1 < len(pattern) && pattern[i+1] == '/' {
					i++
					sb.WriteString("(?:.*/)?")
				} else {
					sb.WriteString(".*")
				}
			} else {
				sb.WriteString("[^/]*")
			}
		case '?':
			sb.WriteString("[^/]")
		case '[':
			inClass = true
			if i+1 < len(pattern) && pattern[i+1] == '!' {
				i++
				sb.WriteString("[^")
			} else {
				sb.WriteByte('[')
			}
		case '{':
			braceDepth++
			sb.WriteString("(?:")
		case ',':
			if braceDepth > 0 {
				sb.WriteByte('|')
			} else {
				sb.WriteByte(',')
			}
		case '}':
			if braceDepth > 0 {
				braceDepth--
				sb.WriteString(")")
			} else {
				sb.WriteString("\\}")
			}
		case '.', '+', '(', ')', '^', '$', '|', '\\':
			sb.WriteByte('\\')
			sb.WriteByte(c)
		default:
			sb.WriteByte(c)
		}
		i++
	}

	if inClass {
		return nil, isDirPattern, fmt.Errorf("unclosed character class '[' in pattern %q", pattern)
	}
	if braceDepth > 0 {
		return nil, isDirPattern, fmt.Errorf("unclosed brace '{' in pattern %q", pattern)
	}

	if isDirPattern {
		sb.WriteString("(?:/.*)?$")
	} else {
		sb.WriteString("$")
	}

	re, err := regexp.Compile(sb.String())
	return re, isDirPattern, err
}
