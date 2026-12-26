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

	// 3b. Roll back the temporary profile from v2 to v1 via confirmation ticket.
	if err := runProfileRollbackCheck(call, created.ID); err != nil {
		return err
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

	if err := runReviewAndPresyncSuite(call); err != nil {
		return err
	}
	if err := runExplorerOpsSuite(call, listPayload.Profiles[0].ID); err != nil {
		return err
	}
	if err := runRemoteOpsSuite(call, seedRemote); err != nil {
		return err
	}
	execProfileID := listPayload.Profiles[0].ID
	for _, p := range listPayload.Profiles {
		if p.ID == "prof_backup" {
			execProfileID = p.ID
			break
		}
	}
	return runExecutionOpsSuite(call, seedRemote, execProfileID)
}

func runReviewAndPresyncSuite(call toolCaller) error {
	// 8. Sync review: inspect the active seeded review session.
	sessText, isErr, err := call("bisync_inspect_conflict_session", nil)
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_inspect_conflict_session error: %s", sessText)
	}
	var sessEnvelope struct {
		Active  bool `json:"active"`
		Session struct {
			ID        string `json:"id"`
			ProfileID string `json:"profile_id"`
			Deletions []struct {
				ID string `json:"id"`
			} `json:"deletions"`
			Conflicts []struct {
				ID string `json:"id"`
			} `json:"conflicts"`
		} `json:"session"`
	}
	if err := json.Unmarshal([]byte(sessText), &sessEnvelope); err != nil || !sessEnvelope.Active || sessEnvelope.Session.ID == "" {
		return fmt.Errorf("bisync_inspect_conflict_session invalid response: %s", sessText)
	}
	sessResp := sessEnvelope.Session
	var candidateID string
	if len(sessResp.Deletions) > 0 {
		candidateID = sessResp.Deletions[0].ID
	} else if len(sessResp.Conflicts) > 0 {
		candidateID = sessResp.Conflicts[0].ID
	}
	if candidateID == "" {
		return fmt.Errorf("seeded review session %q has no candidates", sessResp.ID)
	}

	// 9. Sync review gate: triggering sync on the blocked profile must be rejected.
	if sessResp.ProfileID != "" {
		_, isErr, err = call("bisync_trigger_sync", map[string]any{
			"profile_id": sessResp.ProfileID,
			"dry_run":    true,
		})
		if err != nil {
			return err
		}
		if !isErr {
			return fmt.Errorf("expected bisync_trigger_sync on review-blocked profile %q to be rejected", sessResp.ProfileID)
		}
	}

	// 10. Sync review: execute before staging must be rejected.
	_, isErr, err = call("bisync_resolve_review", map[string]any{
		"session_id": sessResp.ID,
		"decision":   "skip",
		"execute":    true,
	})
	if err != nil {
		return err
	}
	if !isErr {
		return fmt.Errorf("expected bisync_resolve_review execute=true before staging to be rejected")
	}

	// 11. Sync review: stage a non-destructive 'skip' decision on one candidate.
	stageText, isErr, err := call("bisync_resolve_review", map[string]any{
		"session_id":   sessResp.ID,
		"candidate_id": candidateID,
		"decision":     "skip",
		"execute":      false,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_resolve_review stage error: %s", stageText)
	}
	var stageResp struct {
		Status string `json:"status"`
		Staged int    `json:"staged"`
	}
	if err := json.Unmarshal([]byte(stageText), &stageResp); err != nil || stageResp.Status != "success" || stageResp.Staged < 1 {
		return fmt.Errorf("expected stage success with staged>=1, got: %s", stageText)
	}

	// 12. Sync review: execute without confirmation token must return confirmation_required.
	execGateText, isErr, err := call("bisync_resolve_review", map[string]any{
		"session_id": sessResp.ID,
		"decision":   "skip",
		"execute":    true,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_resolve_review confirmation gate error: %s", execGateText)
	}
	var execGateResp struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal([]byte(execGateText), &execGateResp); err != nil || execGateResp.Status != "confirmation_required" || execGateResp.Token == "" {
		return fmt.Errorf("expected execute confirmation_required + token, got: %s", execGateText)
	}

	// 13. Pre-sync review (dry-run): run dry_run=true on a non-blocked profile if available.
	listText, isErr, err := call("bisync_list_profiles", nil)
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_list_profiles error: %s", listText)
	}
	var listPayload struct {
		Profiles []struct {
			ID string `json:"id"`
		} `json:"profiles"`
	}
	if err := json.Unmarshal([]byte(listText), &listPayload); err != nil {
		return fmt.Errorf("decode bisync_list_profiles: %w", err)
	}
	var presyncProfileID string
	for _, p := range listPayload.Profiles {
		if p.ID != sessResp.ProfileID && p.ID != "" {
			presyncProfileID = p.ID
			break
		}
	}
	if presyncProfileID == "" {
		return fmt.Errorf("no unblocked profile available for pre-sync dry-run check")
	}

	dryText, isErr, err := call("bisync_trigger_sync", map[string]any{
		"profile_id": presyncProfileID,
		"dry_run":    true,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("pre-sync dry-run bisync_trigger_sync(%q) error: %s", presyncProfileID, dryText)
	}

	// 14. Pre-sync gate: resync=true, dry_run=false without token must require confirmation.
	resyncGateText, isErr, err := call("bisync_trigger_sync", map[string]any{
		"profile_id": presyncProfileID,
		"dry_run":    false,
		"resync":     true,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("resync confirmation gate error: %s", resyncGateText)
	}
	var resyncGateResp struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal([]byte(resyncGateText), &resyncGateResp); err != nil || resyncGateResp.Status != "confirmation_required" || resyncGateResp.Token == "" {
		return fmt.Errorf("expected resync confirmation_required + token, got: %s", resyncGateText)
	}

	return nil
}
