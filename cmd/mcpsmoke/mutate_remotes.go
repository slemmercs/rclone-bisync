package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

func deleteRemoteConfirmed(call toolCaller, name string) error {
	gt, isErr, err := call("bisync_delete_remote", map[string]any{"name": name})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_delete_remote(%q) gate error: %s", name, gt)
	}
	var gr struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal([]byte(gt), &gr); err != nil || gr.Status != "confirmation_required" || gr.Token == "" {
		return fmt.Errorf("expected bisync_delete_remote(%q) confirmation_required + token, got: %s", name, gt)
	}
	dt, isErr, err := call("bisync_delete_remote", map[string]any{
		"name":               name,
		"confirmation_token": gr.Token,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_delete_remote(%q) confirm error: %s", name, dt)
	}
	return nil
}

func runRemoteOpsSuite(call toolCaller, baseRemote string) error {
	const tempRemote = "mcpsmoke_rem"
	const tempCrypt = "mcpsmoke_crypt"

	// 1. Create a temporary local remote.
	crText, isErr, err := call("bisync_create_remote", map[string]any{
		"name": tempRemote,
		"type": "local",
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_create_remote error: %s", crText)
	}
	defer func() {
		_ = deleteRemoteConfirmed(call, tempRemote)
	}()

	// 2. Wrap it with a temporary crypt overlay remote.
	var pwBytes [12]byte
	if _, err := rand.Read(pwBytes[:]); err != nil {
		return fmt.Errorf("generate ephemeral crypt passphrase: %w", err)
	}
	ccText, isErr, err := call("bisync_create_crypt_remote", map[string]any{
		"name":     tempCrypt,
		"remote":   tempRemote + ":",
		"password": hex.EncodeToString(pwBytes[:]),
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_create_crypt_remote error: %s", ccText)
	}

	// 3. Delete crypt overlay first via confirmation ticket.
	if err := deleteRemoteConfirmed(call, tempCrypt); err != nil {
		return err
	}

	// 4. Verify hasher_command reaches the service cleanly (rejects non-hasher remote).
	_, isErr, err = call("bisync_hasher_command", map[string]any{
		"remote":  baseRemote,
		"command": "dump",
	})
	if err != nil {
		return err
	}
	if !isErr {
		return fmt.Errorf("expected bisync_hasher_command on non-hasher remote %q to be rejected", baseRemote)
	}

	return nil
}

func runExecutionOpsSuite(call toolCaller, remoteName, profileID string) error {
	// 1. Dedupe list (non-destructive).
	listText, isErr, err := call("bisync_dedupe_by_hash", map[string]any{
		"remote":  remoteName,
		"mode":    "list",
		"by_hash": true,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_dedupe_by_hash(list) error: %s", listText)
	}

	// 2. Dedupe mutating mode without token must require confirmation.
	gateText, isErr, err := call("bisync_dedupe_by_hash", map[string]any{
		"remote":  remoteName,
		"mode":    "oldest",
		"by_hash": true,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_dedupe_by_hash(oldest) gate error: %s", gateText)
	}
	var gateResp struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal([]byte(gateText), &gateResp); err != nil || gateResp.Status != "confirmation_required" || gateResp.Token == "" {
		return fmt.Errorf("expected bisync_dedupe_by_hash confirmation_required + token, got: %s", gateText)
	}

	// 3. Simulate filters on an unblocked profile.
	simText, isErr, err := call("bisync_simulate_filters", map[string]any{
		"profile_id": profileID,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_simulate_filters error: %s", simText)
	}

	// 4. Verify integrity (check/initiate) on an unblocked profile.
	verText, isErr, err := call("bisync_verify_integrity", map[string]any{
		"profile_id": profileID,
	})
	if err != nil {
		return err
	}
	if isErr {
		return fmt.Errorf("bisync_verify_integrity error: %s", verText)
	}

	return nil
}
