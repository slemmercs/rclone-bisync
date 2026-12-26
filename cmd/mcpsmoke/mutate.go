package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

type toolCaller func(name string, args map[string]any) (text string, isError bool, err error)

func runMutateSuite(call toolCaller) error {
	// 1. Read existing profiles to borrow a valid sandbox local_path and remote.
	listText, isErr, err := call("bisync_list_profiles", nil)
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_list_profiles error: %s", listText)
	}
	var listPayload struct {
		Profiles []struct {
			ID        string `json:"id"`
			Remote    string `json:"remote"`
			LocalPath string `json:"local_path"`
		} `json:"profiles"`
	}
	if err := json.Unmarshal([]byte(listText), &listPayload); err != nil {
		return fmt.Errorf("decode bisync_list_profiles: %w", err)
	}
	if len(listPayload.Profiles) == 0 {
		return fmt.Errorf("bisync_list_profiles returned 0 profiles; run against a seeded sandbox")
	}
	seedRemote := strings.TrimRight(listPayload.Profiles[0].Remote, ":")
	seedLocalPath := listPayload.Profiles[0].LocalPath
	if seedRemote == "" || seedLocalPath == "" {
		return fmt.Errorf("seed profile missing remote (%q) or local_path (%q)", seedRemote, seedLocalPath)
	}

	// 2. Create a temporary profile.
	createText, isErr, err := call("bisync_create_profile", map[string]any{
		"name":       "mcpsmoke-temp",
		"remote":     seedRemote,
		"local_path": seedLocalPath,
		"schedule":   "manual",
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_create_profile error: %s", createText)
	}
	var created struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(createText), &created); err != nil || created.ID == "" {
		return fmt.Errorf("bisync_create_profile invalid response: %s", createText)
	}

	// Ensure cleanup even if a later assertion fails.
	cleanedUp := false
	defer func() {
		if cleanedUp {
			return
		}
		tokText, tokErr, callErr := call("bisync_delete_profile", map[string]any{"profile_id": created.ID})
		if callErr != nil || tokErr {
			return
		}
		var tokResp struct {
			Token string `json:"token"`
		}
		if json.Unmarshal([]byte(tokText), &tokResp) == nil && tokResp.Token != "" {
			_, _, _ = call("bisync_delete_profile", map[string]any{
				"profile_id":         created.ID,
				"confirmation_token": tokResp.Token,
			})
		}
	}()

	// 3. Update the temporary profile and verify read-back.
	updateText, isErr, err := call("bisync_update_profile", map[string]any{
		"profile_id": created.ID,
		"name":       "mcpsmoke-temp-updated",
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_update_profile error: %s", updateText)
	}
	var updated struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(updateText), &updated); err != nil || updated.Name != "mcpsmoke-temp-updated" {
		return fmt.Errorf("bisync_update_profile expected updated name, got: %s", updateText)
	}

	// 4. Verify delete requires a confirmation ticket.
	gateText, isErr, err := call("bisync_delete_profile", map[string]any{
		"profile_id": created.ID,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_delete_profile gate request failed: %s", gateText)
	}
	var gateResp struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal([]byte(gateText), &gateResp); err != nil || gateResp.Status != "confirmation_required" || gateResp.Token == "" {
		return fmt.Errorf("expected confirmation_required + token, got: %s", gateText)
	}

	// 5. Confirm delete using the issued ticket.
	delText, isErr, err := call("bisync_delete_profile", map[string]any{
		"profile_id":         created.ID,
		"confirmation_token": gateResp.Token,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_delete_profile confirm error: %s", delText)
	}
	cleanedUp = true

	// 6. Verify profile is no longer listed.
	afterText, isErr, err := call("bisync_list_profiles", nil)
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("post-delete bisync_list_profiles error: %s", afterText)
	}
	if strings.Contains(afterText, `"`+created.ID+`"`) {
		return fmt.Errorf("profile %q still present after confirmed delete", created.ID)
	}

	// 7. Verify destructive canary refusal boundary.
	_, isErr, err = call("bisync_delete_item", map[string]any{
		"remote": "local",
		"path":   "RCLONE_TEST",
	})
	if err != nil {
		return err
	}
	if !isErr {
		return fmt.Errorf("expected bisync_delete_item on RCLONE_TEST to be rejected")
	}

	return nil
}
