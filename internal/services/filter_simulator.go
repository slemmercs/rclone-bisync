package services

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

const maxSimulatedItems = 1000

// CompiledRule encapsulates a parsed filter directive with its compiled regex.
type CompiledRule struct {
	Raw      string
	Operator string
	Pattern  string
	Regex    *regexp.Regexp
	Line     int
	Valid    bool
	Error    string
}

// FilterSimulatorService evaluates and previews filter and exclude rules against local & remote filesystems.
type FilterSimulatorService struct {
	Config   *config.Config
	Client   *client.RcloneClient
	Explorer *ExplorerService
	Profiles *profiles.Service
	Logger   *logger.Logger
}

// NewFilterSimulatorService constructs a FilterSimulatorService instance.
func NewFilterSimulatorService(
	cfg *config.Config,
	c *client.RcloneClient,
	exp *ExplorerService,
	profs *profiles.Service,
	log *logger.Logger,
) *FilterSimulatorService {
	return &FilterSimulatorService{
		Config:   cfg,
		Client:   c,
		Explorer: exp,
		Profiles: profs,
		Logger:   log,
	}
}

// GlobToRegex converts an Rclone glob pattern to an equivalent regular expression.
func GlobToRegex(pattern string) (*regexp.Regexp, error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return nil, fmt.Errorf("empty filter pattern")
	}

	isRooted := strings.HasPrefix(pattern, "/")
	if isRooted {
		pattern = strings.TrimPrefix(pattern, "/")
	}

	isDirPattern := strings.HasSuffix(pattern, "/")
	if isDirPattern {
		pattern = strings.TrimSuffix(pattern, "/")
	}

	var sb strings.Builder
	if isRooted {
		sb.WriteString("^")
	} else {
		sb.WriteString("(?:^|.*/)")
	}

	inClass := false
	i := 0
	for i < len(pattern) {
		c := pattern[i]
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
			sb.WriteByte('[')
		case ']':
			inClass = false
			sb.WriteByte(']')
		case '{':
			sb.WriteString("(?:")
		case ',':
			if !inClass {
				sb.WriteByte('|')
			} else {
				sb.WriteByte(',')
			}
		case '}':
			sb.WriteString(")")
		case '.', '+', '(', ')', '^', '$', '|', '\\':
			if inClass {
				sb.WriteByte(c)
			} else {
				sb.WriteByte('\\')
				sb.WriteByte(c)
			}
		default:
			sb.WriteByte(c)
		}
		i++
	}

	if isDirPattern {
		sb.WriteString("(?:/.*)?$")
	} else {
		sb.WriteString("$")
	}

	return regexp.Compile(sb.String())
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

		re, err := GlobToRegex(pat)
		if err != nil {
			entry.Valid = false
			entry.Error = err.Error()
		} else {
			compiled = append(compiled, &CompiledRule{
				Raw:      raw,
				Operator: op,
				Pattern:  pat,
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

// Simulate executes filter evaluation across local and remote directory trees without side effects.
func (s *FilterSimulatorService) Simulate(
	ctx context.Context,
	req models.FilterSimulationRequest,
) (*models.FilterSimulationResponse, error) {
	localPath := req.LocalPath
	remoteTarget := req.Remote
	if req.RemotePath != "" {
		remoteTarget = req.RemotePath
	}

	if req.ProfileID != "" && s.Profiles != nil {
		if p, err := s.Profiles.Get(req.ProfileID); err == nil && p != nil {
			if localPath == "" {
				localPath = p.LocalPath
			}
			if remoteTarget == "" {
				remoteTarget = p.FullRemoteTarget()
			}
			if len(req.FilterRules) == 0 && len(req.ExcludePatterns) == 0 && len(p.ExcludePatterns) > 0 {
				req.ExcludePatterns = p.ExcludePatterns
			}
		}
	}

	entries, compiled := s.ParseFilterRules(req.FilterRules, req.ExcludePatterns)
	allValid := true
	for _, e := range entries {
		if !e.Valid {
			allValid = false
			break
		}
	}

	resp := &models.FilterSimulationResponse{
		Status:      "success",
		Valid:       allValid,
		ParsedRules: entries,
		Items:       []models.SimulatedFileEntry{},
	}

	if !allValid {
		resp.Status = "error"
		resp.Error = "one or more filter rules failed syntax validation"
		return resp, nil
	}

	count := 0
	cleanSub := filepath.Clean(strings.Trim(req.SubPath, "/\\"))
	if cleanSub == "." || cleanSub == "/" || cleanSub == "\\" {
		cleanSub = ""
	}
	if strings.Contains(cleanSub, "..") || filepath.IsAbs(cleanSub) {
		resp.Status = "error"
		resp.Error = "invalid sub_path: directory traversal forbidden"
		return resp, nil
	}

	if localPath != "" && !req.RemoteSide {
		baseAbs, err := filepath.Abs(localPath)
		if err != nil {
			resp.Status = "error"
			resp.Error = "invalid local path"
			return resp, nil
		}
		baseClean := filepath.Clean(baseAbs)
		basePrefix := baseClean + string(filepath.Separator)
		cleanTarget := baseClean
		if cleanSub != "" {
			cleanTarget = filepath.Clean(filepath.Join(baseClean, cleanSub))
			if !strings.HasPrefix(cleanTarget, basePrefix) {
				resp.Status = "error"
				resp.Error = "sub_path escapes local path confinement"
				return resp, nil
			}
		}

		if fi, sErr := os.Stat(cleanTarget); sErr == nil && fi.IsDir() {
			_ = filepath.Walk(cleanTarget, func(path string, info os.FileInfo, err error) error {
				if err != nil || count >= maxSimulatedItems {
					return nil
				}
				cleanItem := filepath.Clean(path)
				if !strings.HasPrefix(cleanItem, basePrefix) && cleanItem != baseClean {
					return nil
				}
				rel, rErr := filepath.Rel(baseClean, cleanItem)
				if rErr != nil || rel == "." || strings.HasPrefix(rel, "..") {
					return nil
				}
				count++
				isDir := info.IsDir()
				status, matched := s.EvaluateItem(rel, isDir, compiled)
				resp.Items = append(resp.Items, models.SimulatedFileEntry{
					Path:        rel,
					Name:        info.Name(),
					Side:        "local",
					IsDir:       isDir,
					Size:        info.Size(),
					Status:      status,
					MatchedRule: matched,
				})
				return nil
			})
		}
	}

	if req.RemoteSide && remoteTarget != "" && s.Explorer != nil {
		listing := s.Explorer.BrowsePathWithOptions(ctx, remoteTarget, cleanSub, BrowseOptions{})
		for _, raw := range listing.Items {
			if count >= maxSimulatedItems {
				break
			}
			name, _ := raw["name"].(string)
			path, _ := raw["path"].(string)
			isDir, _ := raw["is_dir"].(bool)
			var size int64
			if sz, ok := raw["size"].(float64); ok {
				size = int64(sz)
			}
			if path == "" {
				path = name
			}
			count++
			status, matched := s.EvaluateItem(path, isDir, compiled)
			resp.Items = append(resp.Items, models.SimulatedFileEntry{
				Path:        path,
				Name:        name,
				Side:        "remote",
				IsDir:       isDir,
				Size:        size,
				Status:      status,
				MatchedRule: matched,
			})
		}
	}

	for _, item := range resp.Items {
		switch item.Status {
		case "INCLUDED":
			resp.IncludedCount++
		case "EXCLUDED":
			resp.ExcludedCount++
		case "SKIPPED":
			resp.SkippedCount++
		}
	}

	return resp, nil
}
