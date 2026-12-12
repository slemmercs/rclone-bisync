package services_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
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
