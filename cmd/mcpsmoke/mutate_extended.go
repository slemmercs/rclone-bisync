package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

func runProfileRollbackCheck(call toolCaller, profileID string) error {
	// Confirmation gate: rollback without token must require confirmation.
	gateText, isErr, err := call("bisync_rollback_profile", map[string]any{
		"profile_id": profileID,
		"version":    1,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_rollback_profile gate error: %s", gateText)
	}
	var gateResp struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal([]byte(gateText), &gateResp); err != nil || gateResp.Status != "confirmation_required" || gateResp.Token == "" {
		return fmt.Errorf("expected rollback confirmation_required + token, got: %s", gateText)
	}

	// Confirm rollback back to v1.
	rbText, isErr, err := call("bisync_rollback_profile", map[string]any{
		"profile_id":         profileID,
		"version":            1,
		"confirmation_token": gateResp.Token,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_rollback_profile confirm error: %s", rbText)
	}
	return nil
}

func runExplorerOpsSuite(call toolCaller, profileID string) error {
	const tmpDir = "mcpsmoke-tmp"

	// 1. Create temp directory under local jail.
	mkText, isErr, err := call("bisync_mkdir", map[string]any{
		"remote":     "local",
		"path":       tmpDir,
		"profile_id": profileID,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_mkdir error: %s", mkText)
	}

	purged := false
	defer func() {
		if purged {
			return
		}
		gt, ge, ce := call("bisync_purge_dir", map[string]any{
			"remote":     "local",
			"path":       tmpDir,
			"profile_id": profileID,
		})
		if ce != nil || ge {
			return
		}
		var gr struct {
			Token string `json:"token"`
		}
		if json.Unmarshal([]byte(gt), &gr) == nil && gr.Token != "" {
			_, _, _ = call("bisync_purge_dir", map[string]any{
				"remote":             "local",
				"path":               tmpDir,
				"profile_id":         profileID,
				"confirmation_token": gr.Token,
			})
		}
	}()

	// 2. Copy a seeded non-canary file if available (fall back to skipping copy/move if absent).
	listText, isErr, err := call("bisync_explore_path", map[string]any{
		"remote":     "local",
		"path":       "",
		"profile_id": profileID,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_explore_path error: %s", listText)
	}
	var exploreResp struct {
		Items []struct {
			Name  string `json:"name"`
			IsDir bool   `json:"is_dir"`
		} `json:"items"`
	}
	_ = json.Unmarshal([]byte(listText), &exploreResp)
	var srcFile string
	for _, it := range exploreResp.Items {
		if !it.IsDir && it.Name != "" && !strings.Contains(it.Name, "RCLONE_TEST") {
			srcFile = it.Name
			break
		}
	}
	if srcFile != "" {
		copiedPath := tmpDir + "/copied.txt"
		movedPath := tmpDir + "/moved.txt"

		cpText, isErr, err := call("bisync_copy_item", map[string]any{
			"src_remote": "local",
			"src_path":   srcFile,
			"dst_remote": "local",
			"dst_path":   copiedPath,
			"profile_id": profileID,
		})
		if err != nil {
			return err
		}
		if isErr {
			return fmt.Errorf("bisync_copy_item error: %s", cpText)
		}

		mvText, isErr, err := call("bisync_move_item", map[string]any{
			"src_remote": "local",
			"src_path":   copiedPath,
			"dst_remote": "local",
			"dst_path":   movedPath,
			"profile_id": profileID,
		})
		if err != nil {
			return err
		}
		if isErr {
			return fmt.Errorf("bisync_move_item error: %s", mvText)
		}

		// Delete the moved file via confirmation ticket.
		delGateText, isErr, err := call("bisync_delete_item", map[string]any{
			"remote":     "local",
			"path":       movedPath,
			"profile_id": profileID,
		})
		if err != nil {
			return err
		}
		if isErr {
			return fmt.Errorf("bisync_delete_item gate error: %s", delGateText)
		}
		var delGate struct {
			Status string `json:"status"`
			Token  string `json:"token"`
		}
		if err := json.Unmarshal([]byte(delGateText), &delGate); err != nil || delGate.Status != "confirmation_required" || delGate.Token == "" {
			return fmt.Errorf("expected bisync_delete_item confirmation_required + token, got: %s", delGateText)
		}
		delText, isErr, err := call("bisync_delete_item", map[string]any{
			"remote":             "local",
			"path":               movedPath,
			"profile_id":         profileID,
			"confirmation_token": delGate.Token,
		})
		if err != nil {
			return err
		}
		if isErr {
			return fmt.Errorf("bisync_delete_item confirm error: %s", delText)
		}
	}

	// 3. Purge the temporary directory via confirmation ticket.
	purgeGateText, isErr, err := call("bisync_purge_dir", map[string]any{
		"remote":     "local",
		"path":       tmpDir,
		"profile_id": profileID,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_purge_dir gate error: %s", purgeGateText)
	}
	var purgeGate struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal([]byte(purgeGateText), &purgeGate); err != nil || purgeGate.Status != "confirmation_required" || purgeGate.Token == "" {
		return fmt.Errorf("expected bisync_purge_dir confirmation_required + token, got: %s", purgeGateText)
	}
	purgeText, isErr, err := call("bisync_purge_dir", map[string]any{
		"remote":             "local",
		"path":               tmpDir,
		"profile_id":         profileID,
		"confirmation_token": purgeGate.Token,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_purge_dir confirm error: %s", purgeText)
	}
	purged = true
	return nil
}
