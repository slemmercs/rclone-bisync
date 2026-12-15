package services_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func TestFilterSimulator_GlobToRegex(t *testing.T) {
	tests := []struct {
		pattern string
		match   []string
		noMatch []string
	}{
		{
			pattern: "*.tmp",
			match:   []string{"file.tmp", "dir/file.tmp", "a/b/c.tmp"},
			noMatch: []string{"file.txt", "file.tmp.bak"},
		},
		{
			pattern: "/root.jpg",
			match:   []string{"root.jpg"},
			noMatch: []string{"dir/root.jpg", "a/b/root.jpg"},
		},
		{
			pattern: "temp/**",
			match:   []string{"temp/file.txt", "temp/sub/file.txt", "a/temp/file.txt"},
			noMatch: []string{"temporary/file.txt"},
		},
		{
			pattern: "*.{jpg,png}",
			match:   []string{"image.jpg", "dir/photo.png"},
			noMatch: []string{"document.pdf", "image.gif"},
		},
	}

	for _, tt := range tests {
		re, err := services.GlobToRegex(tt.pattern)
		if err != nil {
			t.Fatalf("pattern %q compilation failed: %v", tt.pattern, err)
		}
		for _, m := range tt.match {
			if !re.MatchString(m) {
				t.Errorf("pattern %q expected to match %q", tt.pattern, m)
			}
		}
		for _, nm := range tt.noMatch {
			if re.MatchString(nm) {
				t.Errorf("pattern %q expected NOT to match %q", tt.pattern, nm)
			}
		}
	}
}

func TestFilterSimulator_EvaluateItem(t *testing.T) {
	svc := services.NewFilterSimulatorService(nil, nil, nil, nil, nil)

	// Case 1: Canary protection always skips
	status, matched := svc.EvaluateItem("sub/RCLONE_TEST", false, nil)
	if status != "SKIPPED" || matched != "canary protection" {
		t.Fatalf("expected canary to be SKIPPED, got %s (%s)", status, matched)
	}

	// Case 2: Only exclude rules -> default is INCLUDED
	_, compiledExcl := svc.ParseFilterRules([]string{"- *.tmp"}, nil)
	st1, _ := svc.EvaluateItem("file.tmp", false, compiledExcl)
	if st1 != "EXCLUDED" {
		t.Fatalf("expected file.tmp EXCLUDED, got %s", st1)
	}
	st2, _ := svc.EvaluateItem("file.txt", false, compiledExcl)
	if st2 != "INCLUDED" {
		t.Fatalf("expected file.txt INCLUDED, got %s", st2)
	}

	// Case 3: Include rule present -> default is EXCLUDED
	_, compiledIncl := svc.ParseFilterRules([]string{"+ *.jpg"}, nil)
	st3, _ := svc.EvaluateItem("photo.jpg", false, compiledIncl)
	if st3 != "INCLUDED" {
		t.Fatalf("expected photo.jpg INCLUDED, got %s", st3)
	}
	st4, _ := svc.EvaluateItem("other.txt", false, compiledIncl)
	if st4 != "EXCLUDED" {
		t.Fatalf("expected other.txt EXCLUDED by default, got %s", st4)
	}
}

func TestFilterSimulator_SimulateLocalDirectory(t *testing.T) {
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	_ = os.MkdirAll(dataDir, 0750)

	// Create test files in dataDir
	_ = os.WriteFile(filepath.Join(dataDir, "photo.jpg"), []byte("jpg data"), 0600)
	_ = os.WriteFile(filepath.Join(dataDir, "notes.txt"), []byte("text data"), 0600)
	_ = os.WriteFile(filepath.Join(dataDir, "trash.tmp"), []byte("tmp data"), 0600)
	_ = os.WriteFile(filepath.Join(dataDir, "RCLONE_TEST"), []byte("canary"), 0600)

	logFile := filepath.Join(tmpDir, "bisync.log")
	testLogger, _ := logger.New(logFile, false)
	cfg := &config.Config{BaseDir: tmpDir}

	pStore, _ := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), "")
	profSvc := profiles.NewService(pStore, nil, nil)
	_, err := profSvc.Create(context.Background(), &profiles.Profile{
		ID:         "prof-filter",
		Name:       "Filter Test",
		Remote:     "local",
		RemotePath: filepath.Join(tmpDir, "remote"),
		LocalPath:  dataDir,
	})
	if err != nil {
		t.Fatalf("failed to create profile: %v", err)
	}

	svc := services.NewFilterSimulatorService(cfg, nil, nil, profSvc, testLogger)

	resp, err := svc.Simulate(context.Background(), models.FilterSimulationRequest{
		ProfileID:       "prof-filter",
		FilterRules:     []string{"+ *.jpg", "- *.tmp"},
		ExcludePatterns: []string{"trash.*"},
	})
	if err != nil {
		t.Fatalf("simulation failed: %v", err)
	}

	if !resp.Valid || resp.Status != "success" {
		t.Fatalf("expected valid success response, got %+v", resp)
	}

	// Check counts: photo.jpg INCLUDED, trash.tmp EXCLUDED, notes.txt EXCLUDED (due to + rule), RCLONE_TEST SKIPPED
	if resp.IncludedCount != 1 {
		t.Errorf("expected 1 included, got %d", resp.IncludedCount)
	}
	if resp.ExcludedCount != 2 {
		t.Errorf("expected 2 excluded, got %d", resp.ExcludedCount)
	}
	if resp.SkippedCount != 1 {
		t.Errorf("expected 1 skipped (canary), got %d", resp.SkippedCount)
	}
}

func TestFilterSimulator_SyntaxError(t *testing.T) {
	svc := services.NewFilterSimulatorService(nil, nil, nil, nil, nil)
	resp, err := svc.Simulate(context.Background(), models.FilterSimulationRequest{
		FilterRules: []string{"+ [invalid regex"},
	})
	if err != nil {
		t.Fatalf("unexpected execution err: %v", err)
	}
	if resp.Valid {
		t.Fatalf("expected Valid to be false for broken regex")
	}
	if resp.Status != "error" {
		t.Fatalf("expected error status, got %s", resp.Status)
	}
}

func TestFilterSimulator_GlobToRegex_EdgeCases(t *testing.T) {
	// Comma outside brace: "foo,bar" should match literal "foo,bar", not "foo" or "bar"
	re, isDir, err := services.GlobToRegexWithMeta("foo,bar")
	if err != nil {
		t.Fatalf("unexpected compile error: %v", err)
	}
	if isDir {
		t.Errorf("expected isDir=false")
	}
	if !re.MatchString("foo,bar") {
		t.Errorf("expected to match literal 'foo,bar'")
	}
	if re.MatchString("foo") || re.MatchString("bar") {
		t.Errorf("comma outside brace should not act as alternation")
	}

	// Negated character class: [!0-9] should match non-digit
	reNeg, _, err := services.GlobToRegexWithMeta("[!0-9].txt")
	if err != nil {
		t.Fatalf("unexpected compile error: %v", err)
	}
	if !reNeg.MatchString("a.txt") {
		t.Errorf("expected [!0-9].txt to match a.txt")
	}
	if reNeg.MatchString("5.txt") {
		t.Errorf("expected [!0-9].txt NOT to match 5.txt")
	}

	// Literal characters inside character class: [*?{}]
	reClass, _, err := services.GlobToRegexWithMeta("[*?{}].txt")
	if err != nil {
		t.Fatalf("unexpected compile error: %v", err)
	}
	if !reClass.MatchString("*.txt") || !reClass.MatchString("?.txt") || !reClass.MatchString("{.txt") {
		t.Errorf("expected [*?{}].txt to match literal class members")
	}

	// Directory-only pattern: "temp/"
	reDir, isDirPattern, err := services.GlobToRegexWithMeta("temp/")
	if err != nil {
		t.Fatalf("unexpected compile error: %v", err)
	}
	if !isDirPattern {
		t.Errorf("expected isDirPattern=true for 'temp/'")
	}
	if !reDir.MatchString("temp") && !reDir.MatchString("temp/file.txt") {
		t.Errorf("expected dir regex to match dir path")
	}
}

func TestFilterSimulator_DirOnlyRuleEvaluation(t *testing.T) {
	svc := services.NewFilterSimulatorService(nil, nil, nil, nil, nil)
	_, compiled := svc.ParseFilterRules([]string{"- somedir/"}, nil)

	// A file named somedir should NOT match a dir-only rule
	status, _ := svc.EvaluateItem("somedir", false, compiled)
	if status != "INCLUDED" {
		t.Errorf("expected file 'somedir' to be INCLUDED, got %s", status)
	}

	// A directory named somedir SHOULD match
	statusDir, _ := svc.EvaluateItem("somedir", true, compiled)
	if statusDir != "EXCLUDED" {
		t.Errorf("expected dir 'somedir' to be EXCLUDED, got %s", statusDir)
	}
}

func TestFilterSimulator_LocalConfinementAndSymlinks(t *testing.T) {
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	_ = os.MkdirAll(dataDir, 0750)
	_ = os.WriteFile(filepath.Join(dataDir, "file.txt"), []byte("hello"), 0600)

	cfg := &config.Config{BaseDir: tmpDir}
	pStore, _ := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), "")
	profSvc := profiles.NewService(pStore, nil, nil)
	_, _ = profSvc.Create(context.Background(), &profiles.Profile{
		ID:         "prof-sym",
		Name:       "Symlink Test",
		Remote:     "local",
		RemotePath: filepath.Join(tmpDir, "remote"),
		LocalPath:  dataDir,
	})

	svc := services.NewFilterSimulatorService(cfg, nil, nil, profSvc, nil)

	// 1. Path traversal in sub_path
	resp, err := svc.Simulate(context.Background(), models.FilterSimulationRequest{
		ProfileID: "prof-sym",
		SubPath:   "../forbidden",
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if resp.Status != "error" || !strings.Contains(resp.Error, "directory traversal forbidden") {
		t.Errorf("expected directory traversal error, got %+v", resp)
	}

	// 2. Unknown profile ID
	_, err = svc.Simulate(context.Background(), models.FilterSimulationRequest{
		ProfileID: "non-existent-prof",
	})
	if err == nil {
		t.Errorf("expected error for non-existent profile")
	}
}

func FuzzGlobToRegex(f *testing.F) {
	corpus := []string{
		"*.jpg",
		"**/*.tmp",
		"temp/",
		"/root/**",
		"[!a-z]*",
		"*.{png,jpg,jpeg}",
		"foo,bar",
		"[*?{}].txt",
		"a/b/c/d/*",
	}
	for _, seed := range corpus {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, pattern string) {
		// Pattern should either compile or return a clean error without panic
		re, isDir, err := services.GlobToRegexWithMeta(pattern)
		if err == nil && re == nil {
			t.Errorf("expected non-nil regex when err is nil")
		}
		_ = isDir
	})
}

func TestFilterSimulator_GlobUnclosedBracesAndClasses(t *testing.T) {
	// Unclosed class
	_, err := services.GlobToRegex("[abc")
	if err == nil {
		t.Fatal("expected error for unclosed '['")
	}

	// Unclosed brace
	_, err = services.GlobToRegex("{foo,bar")
	if err == nil {
		t.Fatal("expected error for unclosed '{'")
	}

	// Leading **/ should not emit redundant nested prefix
	re, err := services.GlobToRegex("**/foo.txt")
	if err != nil {
		t.Fatalf("unexpected error for **/foo.txt: %v", err)
	}
	reStr := re.String()
	if strings.Contains(reStr, "(?:^|.*/)(?:.*/)?") {
		t.Fatalf("regex contains redundant backtracking prefix: %s", reStr)
	}
	if !re.MatchString("foo.txt") || !re.MatchString("dir/foo.txt") || !re.MatchString("a/b/c/foo.txt") {
		t.Fatalf("expected **/foo.txt to match root and nested paths, regex: %s", reStr)
	}
}

func TestFilterSimulator_SimulateRemoteTitleCase(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/operations/list" {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"list": []map[string]interface{}{
					{
						"Name":  "data.txt",
						"Path":  "folder/data.txt",
						"IsDir": false,
						"Size":  float64(4096),
					},
					{
						"Name":  "subfolder",
						"Path":  "folder/subfolder",
						"IsDir": true,
						"Size":  float64(-1),
					},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	rcClient := client.NewRcloneClient(srv.URL, "", "")
	expSvc := services.NewExplorerService(&config.Config{}, rcClient, nil)
	svc := services.NewFilterSimulatorService(&config.Config{}, rcClient, expSvc, nil, nil)

	resp, err := svc.Simulate(context.Background(), models.FilterSimulationRequest{
		Remote:      "gdrive",
		RemotePath:  "folder",
		RemoteSide:  true,
		FilterRules: []string{"- *.txt"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(resp.Items))
	}

	item0 := resp.Items[0]
	if item0.Name != "data.txt" {
		t.Errorf("expected item Name 'data.txt', got %q", item0.Name)
	}
	if item0.Path != "folder/data.txt" {
		t.Errorf("expected item Path 'folder/data.txt', got %q", item0.Path)
	}
	if item0.Status != "EXCLUDED" {
		t.Errorf("expected item status EXCLUDED, got %s", item0.Status)
	}
	if item0.Size != 4096 {
		t.Errorf("expected item Size 4096, got %d", item0.Size)
	}

	item1 := resp.Items[1]
	if !item1.IsDir {
		t.Errorf("expected item1 to be directory")
	}
	if !strings.Contains(resp.ScopeNote, "(recursive)") {
		t.Errorf("expected recursive ScopeNote, got: %s", resp.ScopeNote)
	}
}
