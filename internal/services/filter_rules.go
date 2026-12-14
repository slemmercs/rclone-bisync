package services

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

// CompiledRule encapsulates a parsed filter directive with its compiled regex and metadata.
type CompiledRule struct {
	Raw      string
	Operator string
	Pattern  string
	DirOnly  bool
	Regex    *regexp.Regexp
	Line     int
	Valid    bool
	Error    string
}

// ParseFilterRules validates and compiles filter directives and exclude patterns.
func (s *FilterSimulatorService) ParseFilterRules(
	filterRules []string,
	excludePatterns []string,
) ([]models.FilterRuleEntry, []*CompiledRule) {
	var entries []models.FilterRuleEntry
	var compiled []*CompiledRule

	lineNo := 0
	processRule := func(raw, op, pat string) {
		lineNo++
		entry := models.FilterRuleEntry{
			Raw:      raw,
			Operator: op,
			Pattern:  pat,
			Line:     lineNo,
			Valid:    true,
		}

		if op == "!" {
			compiled = nil
			entries = append(entries, entry)
			return
		}

		re, dirOnly, err := GlobToRegexWithMeta(pat)
		if err != nil {
			entry.Valid = false
			entry.Error = err.Error()
		} else {
			compiled = append(compiled, &CompiledRule{
				Raw:      raw,
				Operator: op,
				Pattern:  pat,
				DirOnly:  dirOnly,
				Regex:    re,
				Line:     lineNo,
				Valid:    true,
			})
		}
		entries = append(entries, entry)
	}

	for _, ruleStr := range filterRules {
		trimmed := strings.TrimSpace(ruleStr)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		if trimmed == "!" {
			processRule(trimmed, "!", "")
			continue
		}
		if strings.HasPrefix(trimmed, "+ ") || strings.HasPrefix(trimmed, "+") {
			pat := strings.TrimSpace(strings.TrimPrefix(trimmed, "+"))
			processRule(trimmed, "+", pat)
		} else if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "-") {
			pat := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
			processRule(trimmed, "-", pat)
		} else {
			processRule(trimmed, "-", trimmed)
		}
	}

	for _, excl := range excludePatterns {
		trimmed := strings.TrimSpace(excl)
		if trimmed == "" {
			continue
		}
		processRule("- "+trimmed, "-", trimmed)
	}

	return entries, compiled
}

// EvaluateItem determines whether a relative path is included, excluded, or skipped.
func (s *FilterSimulatorService) EvaluateItem(
	relPath string,
	isDir bool,
	compiled []*CompiledRule,
) (status string, matchedRule string) {
	cleanRel := filepath.ToSlash(strings.Trim(strings.TrimSpace(relPath), "/"))
	if cleanRel == "" {
		return "INCLUDED", "(root directory)"
	}

	baseName := filepath.Base(cleanRel)
	if baseName == "RCLONE_TEST" || strings.HasSuffix(cleanRel, "/RCLONE_TEST") {
		return "SKIPPED", "canary protection"
	}

	hasIncludeRules := false
	for _, r := range compiled {
		if r.Operator == "+" {
			hasIncludeRules = true
			break
		}
	}

	for _, rule := range compiled {
		if rule.DirOnly && !isDir {
			continue
		}
		if rule.Regex != nil && rule.Regex.MatchString(cleanRel) {
			if rule.Operator == "+" {
				return "INCLUDED", rule.Raw
			}
			return "EXCLUDED", rule.Raw
		}
	}

	if hasIncludeRules {
		return "EXCLUDED", "(default: no include matched)"
	}
	return "INCLUDED", "(default: no exclude matched)"
}
