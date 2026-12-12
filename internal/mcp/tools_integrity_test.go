package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/slemmercs/rclone-bisync/internal/app"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func TestIntegrityTools_VerifyAndSimulate(t *testing.T) {
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	_ = os.MkdirAll(dataDir, 0750)
	_ = os.WriteFile(filepath.Join(dataDir, "photo.jpg"), []byte("jpg data"), 0600)
	_ = os.WriteFile(filepath.Join(dataDir, "temp.log"), []byte("log data"), 0600)

	// Mock Rclone RC API Server
	rcServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/operations/check":
			_ = json.NewEncoder(w).Encode(map[string]any{"jobid": 99})
		case "/job/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"finished": true,
				"success":  true,
				"error":    "",
			})
		case "/config/get":
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "drive"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer rcServer.Close()

	rcClient := client.NewRcloneClient(rcServer.URL, "", "")
	cfg := &config.Config{BaseDir: tmpDir}

	pStore, _ := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), "")
	profSvc := profiles.NewService(pStore, nil, nil)
	_, err := profSvc.Create(context.Background(), &profiles.Profile{
		ID:         "prof-mcp-verify",
		Name:       "MCP Verify Test",
		Remote:     "drive",
		RemotePath: "backup",
		LocalPath:  dataDir,
	})
	if err != nil {
		t.Fatalf("failed to create profile: %v", err)
	}

	integritySvc := services.NewIntegrityService(cfg, rcClient, nil, profSvc, nil)
	integritySvc.SetPollSleep(10 * time.Millisecond)

	filterSvc := services.NewFilterSimulatorService(cfg, rcClient, nil, profSvc, nil)

	ctr := &app.Container{
		Config:                 cfg,
		Client:                 rcClient,
		ProfileService:         profSvc,
		IntegrityService:       integritySvc,
		FilterSimulatorService: filterSvc,
	}

	srv, err := NewServer(ctr, ServerConfig{
		Version:  "v1.0.0-test",
		ReadOnly: false,
	})
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	// 1. bisync_verify_integrity (start)
	res, err := callMCP(srv.handleVerifyIntegrity, map[string]any{
		"profile_id": "prof-mcp-verify",
		"action":     "start",
		"download":   false,
		"one_way":    true,
	})
	if err != nil || res.IsError {
		t.Fatalf("verify start failed: %v, res: %+v", err, res)
	}
	var checkRes models.IntegrityCheckResult
	_ = json.Unmarshal([]byte(res.Content[0].(mcp.TextContent).Text), &checkRes)
	if checkRes.ProfileID != "prof-mcp-verify" || checkRes.JobID != 99 {
		t.Errorf("unexpected check result: %+v", checkRes)
	}

	// 2. bisync_verify_integrity (status)
	res, err = callMCP(srv.handleVerifyIntegrity, map[string]any{
		"profile_id": "prof-mcp-verify",
		"action":     "status",
	})
	if err != nil || res.IsError {
		t.Fatalf("verify status failed: %v, res: %+v", err, res)
	}

	// 3. bisync_simulate_filters
	res, err = callMCP(srv.handleSimulateFilters, map[string]any{
		"profile_id":   "prof-mcp-verify",
		"filter_rules": []any{"+ *.jpg", "- *.log"},
	})
	if err != nil || res.IsError {
		t.Fatalf("filter simulation failed: %v, res: %+v", err, res)
	}
	var simRes models.FilterSimulationResponse
	_ = json.Unmarshal([]byte(res.Content[0].(mcp.TextContent).Text), &simRes)
	if !simRes.Valid || simRes.IncludedCount != 1 || simRes.ExcludedCount != 1 {
		t.Errorf("unexpected simulation response: %+v", simRes)
	}
}
