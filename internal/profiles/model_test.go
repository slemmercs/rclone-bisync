package profiles

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestProfileFlags_JSONSerialization(t *testing.T) {
	maxDel := MaxDeleteValue("15")
	cmpMode := "checksum"
	canary := false

	p := Profile{
		ID:         "prof_test1",
		Name:       "Test Profile",
		Remote:     "drive:",
		LocalPath:  "/tmp/local",
		Schedule:   "manual",
		ReviewMode: ReviewDisabled,
		Flags: ProfileFlags{
			MaxDelete:        &maxDel,
			CompareMode:      &cmpMode,
			CanaryValidation: &canary,
			CustomFlags:      "--bwlimit 10M",
		},
	}

	data, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("failed to marshal profile: %v", err)
	}

	var decoded Profile
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("failed to unmarshal profile: %v", err)
	}

	if decoded.Flags.MaxDelete == nil || *decoded.Flags.MaxDelete != "15" {
		t.Errorf("expected MaxDelete 15, got %v", decoded.Flags.MaxDelete)
	}
	if decoded.Flags.CompareMode == nil || *decoded.Flags.CompareMode != "checksum" {
		t.Errorf("expected CompareMode 'checksum', got %v", decoded.Flags.CompareMode)
	}
	if decoded.Flags.CanaryValidation == nil || *decoded.Flags.CanaryValidation != false {
		t.Errorf("expected CanaryValidation false, got %v", decoded.Flags.CanaryValidation)
	}
	if decoded.Flags.ConflictResolve != nil {
		t.Errorf("expected ConflictResolve nil (inherited), got %v", decoded.Flags.ConflictResolve)
	}
	if decoded.Flags.CustomFlags != "--bwlimit 10M" {
		t.Errorf("expected CustomFlags '--bwlimit 10M', got %s", decoded.Flags.CustomFlags)
	}
}

func TestMaxDeleteValue_FlexibleTypes(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected MaxDeleteValue
	}{
		{"numeric integer", `{"max_delete": 20}`, "20"},
		{"string percentage", `{"max_delete": "25%"}`, "25%"},
		{"string integer", `{"max_delete": "10"}`, "10"},
		{"null", `{"max_delete": null}`, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var pf ProfileFlags
			if err := json.Unmarshal([]byte(tc.input), &pf); err != nil {
				t.Fatalf("unexpected unmarshal error: %v", err)
			}
			if tc.expected == "" {
				if pf.MaxDelete != nil && *pf.MaxDelete != "" {
					t.Errorf("expected nil or empty, got %v", pf.MaxDelete)
				}
			} else {
				if pf.MaxDelete == nil || *pf.MaxDelete != tc.expected {
					t.Errorf("expected %s, got %v", tc.expected, pf.MaxDelete)
				}
			}
		})
	}
}

func TestMaxDeleteValue_StringAndMarshal(t *testing.T) {
	mv := MaxDeleteValue("50")
	if mv.String() != "50" {
		t.Errorf("expected '50', got %q", mv.String())
	}
	data, err := json.Marshal(mv)
	if err != nil {
		t.Fatalf("marshal error: %v", err)
	}
	if string(data) != "50" {
		t.Errorf("expected 50 (number), got %s", string(data))
	}

	mvPct := MaxDeleteValue("50%")
	if mvPct.String() != "50%" {
		t.Errorf("expected '50%%', got %q", mvPct.String())
	}
	dataPct, err := json.Marshal(mvPct)
	if err != nil {
		t.Fatalf("marshal error: %v", err)
	}
	if string(dataPct) != `"50%"` {
		t.Errorf("expected \"50%%\", got %s", string(dataPct))
	}
}

func TestProfile_Validate_EnumsAndNormalization(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	t.Run("valid schedule presets and case insensitivity", func(t *testing.T) {
		validSchedules := []string{"manual", "15m", "30m", "1h", "4h", "daily", "1H", "Daily", "15M"}
		for _, s := range validSchedules {
			p := Profile{
				ID:        "prof_valid_sched",
				Name:      "Valid Schedule Profile",
				Remote:    "myremote",
				LocalPath: "/tmp/data",
				Schedule:  s,
			}
			if err := p.Validate(); err != nil {
				t.Errorf("expected schedule %q to be valid, got: %v", s, err)
			}
		}
	})

	t.Run("invalid schedules rejected", func(t *testing.T) {
		invalidSchedules := []string{"0 * * * *", "45m", "weekly", "hourly", "2h", "invalid"}
		for _, s := range invalidSchedules {
			p := Profile{
				ID:        "prof_invalid_sched",
				Name:      "Invalid Schedule Profile",
				Remote:    "myremote",
				LocalPath: "/tmp/data",
				Schedule:  s,
			}
			err := p.Validate()
			if err == nil {
				t.Fatalf("expected error for schedule %q, got nil", s)
			}
			if !errors.Is(err, ErrInvalidSchedule) {
				t.Errorf("expected ErrInvalidSchedule for %q, got: %v", s, err)
			}
		}
	})

	t.Run("remote trailing colon normalization", func(t *testing.T) {
		p := Profile{
			ID:        "prof_colon",
			Name:      "Colon Profile",
			Remote:    "remote_storage::",
			LocalPath: "/tmp/data",
		}
		if err := p.Validate(); err != nil {
			t.Fatalf("unexpected validation error: %v", err)
		}
		if p.Remote != "remote_storage" {
			t.Errorf("expected remote 'remote_storage', got %q", p.Remote)
		}

		pEmpty := Profile{
			ID:        "prof_colon_empty",
			Name:      "Colon Empty Remote",
			Remote:    ":::",
			LocalPath: "/tmp/data",
		}
		if err := pEmpty.Validate(); !errors.Is(err, ErrInvalidRemote) {
			t.Errorf("expected ErrInvalidRemote for ':::', got %v", err)
		}

		// Invalid remote names (leading hyphen, space, inner colon, punctuation)
		invalidRemotes := []string{
			"-leadingdash",
			"remote with spaces",
			"bad:remote",
			".leadingdot",
			"_leadingunderscore",
			"remote$invalid",
		}
		for _, inv := range invalidRemotes {
			pInv := Profile{
				ID:        "prof_inv_rem",
				Name:      "Invalid Remote Profile",
				Remote:    inv,
				LocalPath: "/tmp/data",
			}
			if err := pInv.Validate(); !errors.Is(err, ErrInvalidRemote) {
				t.Errorf("expected ErrInvalidRemote for %q, got: %v", inv, err)
			}
		}

		// Valid remote names
		validRemotes := []string{
			"valid-remote.1_2",
			"remote1",
			"GDRIVE_BACKUP",
			"local",
			"LOCAL:",
		}
		for _, val := range validRemotes {
			pVal := Profile{
				ID:        "prof_val_rem",
				Name:      "Valid Remote Profile",
				Remote:    val,
				LocalPath: "/tmp/data",
			}
			if err := pVal.Validate(); err != nil {
				t.Errorf("expected valid remote for %q, got err: %v", val, err)
			}
		}
	})

	t.Run("review mode validation", func(t *testing.T) {
		for _, rm := range ValidReviewModes {
			p := Profile{
				ID:         "prof_rm",
				Name:       "Review Mode Profile",
				Remote:     "r",
				LocalPath:  "/tmp",
				ReviewMode: rm,
			}
			if err := p.Validate(); err != nil {
				t.Errorf("expected review mode %q to be valid, got %v", rm, err)
			}
		}

		pBad := Profile{
			ID:         "prof_rm_bad",
			Name:       "Bad Review Mode",
			Remote:     "r",
			LocalPath:  "/tmp",
			ReviewMode: "automatic",
		}
		if err := pBad.Validate(); !errors.Is(err, ErrInvalidReviewMode) {
			t.Errorf("expected ErrInvalidReviewMode, got: %v", err)
		}
	})

	t.Run("notification preference validation", func(t *testing.T) {
		for _, np := range ValidNotificationPrefs {
			p := Profile{
				ID:               "prof_np",
				Name:             "Notify Profile",
				Remote:           "r",
				LocalPath:        "/tmp",
				NotificationPref: np,
			}
			if err := p.Validate(); err != nil {
				t.Errorf("expected notification preference %q to be valid, got %v", np, err)
			}
		}

		pBad := Profile{
			ID:               "prof_np_bad",
			Name:             "Bad Notify Profile",
			Remote:           "r",
			LocalPath:        "/tmp",
			NotificationPref: "always",
		}
		if err := pBad.Validate(); !errors.Is(err, ErrInvalidNotificationPref) {
			t.Errorf("expected ErrInvalidNotificationPref, got: %v", err)
		}
	})

	t.Run("conflict resolve mode validation", func(t *testing.T) {
		for _, cm := range ValidConflictModes {
			p := Profile{
				ID:        "prof_cm",
				Name:      "Conflict Mode Profile",
				Remote:    "r",
				LocalPath: "/tmp",
				Flags: ProfileFlags{
					ConflictResolve: strPtr(cm),
				},
			}
			if err := p.Validate(); err != nil {
				t.Errorf("expected conflict mode %q to be valid, got %v", cm, err)
			}
		}

		pBad := Profile{
			ID:        "prof_cm_bad",
			Name:      "Bad Conflict Mode Profile",
			Remote:    "r",
			LocalPath: "/tmp",
			Flags: ProfileFlags{
				ConflictResolve: strPtr("ask-user"),
			},
		}
		if err := pBad.Validate(); !errors.Is(err, ErrInvalidConflictMode) {
			t.Errorf("expected ErrInvalidConflictMode, got: %v", err)
		}
	})

	t.Run("compare mode validation", func(t *testing.T) {
		for _, cmp := range ValidCompareModes {
			p := Profile{
				ID:        "prof_cmp",
				Name:      "Compare Mode Profile",
				Remote:    "r",
				LocalPath: "/tmp",
				Flags: ProfileFlags{
					CompareMode: strPtr(cmp),
				},
			}
			if err := p.Validate(); err != nil {
				t.Errorf("expected compare mode %q to be valid, got %v", cmp, err)
			}
		}

		pBad := Profile{
			ID:        "prof_cmp_bad",
			Name:      "Bad Compare Mode Profile",
			Remote:    "r",
			LocalPath: "/tmp",
			Flags: ProfileFlags{
				CompareMode: strPtr("hash-only"),
			},
		}
		if err := pBad.Validate(); !errors.Is(err, ErrInvalidCompareMode) {
			t.Errorf("expected ErrInvalidCompareMode, got: %v", err)
		}
	})
}

func TestProfileFlags_ProviderOptionsFlexibleUnmarshal(t *testing.T) {
	input := `{
		"flags": {
			"custom_flags": "--fast-list",
			"provider_options": {
				"drive_use_trash": true,
				"drive_shared_with_me": false,
				"chunk_size": 16,
				"rate": 2.5,
				"team_drive": "abc-123",
				"null_opt": null
			}
		}
	}`

	var p Profile
	if err := json.Unmarshal([]byte(input), &p); err != nil {
		t.Fatalf("failed to unmarshal profile with mixed-type provider options: %v", err)
	}

	opts := p.Flags.ProviderOptions
	if opts == nil {
		t.Fatal("expected ProviderOptions to be non-nil")
	}

	if opts["drive_use_trash"] != "true" {
		t.Errorf("expected drive_use_trash 'true', got %q", opts["drive_use_trash"])
	}
	if opts["drive_shared_with_me"] != "false" {
		t.Errorf("expected drive_shared_with_me 'false', got %q", opts["drive_shared_with_me"])
	}
	if opts["chunk_size"] != "16" {
		t.Errorf("expected chunk_size '16', got %q", opts["chunk_size"])
	}
	if opts["rate"] != "2.5" {
		t.Errorf("expected rate '2.5', got %q", opts["rate"])
	}
	if opts["team_drive"] != "abc-123" {
		t.Errorf("expected team_drive 'abc-123', got %q", opts["team_drive"])
	}
	if _, exists := opts["null_opt"]; exists {
		t.Errorf("expected null_opt to be omitted from map, got %q", opts["null_opt"])
	}
}

func TestSafetySettings_FlexibleUnmarshal(t *testing.T) {
	t.Run("canonical delete_threshold_pct", func(t *testing.T) {
		data := `{"delete_threshold_pct": 12.5, "failure_threshold": 5, "canary_validation": true}`
		var s SafetySettings
		if err := json.Unmarshal([]byte(data), &s); err != nil {
			t.Fatalf("failed to unmarshal safety settings: %v", err)
		}
		if s.DeleteThresholdPct != 12.5 || s.FailureThreshold != 5 || !s.CanaryValidation {
			t.Errorf("unexpected decoded values: %+v", s)
		}
	})

	t.Run("vue max_delete_percent float", func(t *testing.T) {
		data := `{"max_delete_percent": 15.0, "failure_threshold": "4", "canary_validation": "1"}`
		var s SafetySettings
		if err := json.Unmarshal([]byte(data), &s); err != nil {
			t.Fatalf("failed to unmarshal safety settings: %v", err)
		}
		if s.DeleteThresholdPct != 15.0 || s.FailureThreshold != 4 || !s.CanaryValidation {
			t.Errorf("unexpected decoded values: %+v", s)
		}
	})

	t.Run("vue max_delete_percent percentage string", func(t *testing.T) {
		data := `{"max_delete_percent": "20%", "failure_threshold": 3, "canary_validation": "true"}`
		var s SafetySettings
		if err := json.Unmarshal([]byte(data), &s); err != nil {
			t.Fatalf("failed to unmarshal safety settings: %v", err)
		}
		if s.DeleteThresholdPct != 20.0 || s.FailureThreshold != 3 || !s.CanaryValidation {
			t.Errorf("unexpected decoded values: %+v", s)
		}
	})
}

func TestProfile_Validate_MaxDeleteAndCustomFlags(t *testing.T) {
	validMaxDeletes := []MaxDeleteValue{"0", "15", "50%", "100%", ""}
	for _, md := range validMaxDeletes {
		p := Profile{
			ID:        "prof_valid_md",
			Name:      "Valid Max Delete",
			Remote:    "myremote",
			LocalPath: "/tmp",
			Flags: ProfileFlags{
				MaxDelete: &md,
			},
		}
		if err := p.Validate(); err != nil {
			t.Errorf("expected max_delete %q to be valid, got: %v", md, err)
		}
	}

	invalidMaxDeletes := []MaxDeleteValue{"-1", "150%", "invalid", "-5%"}
	for _, md := range invalidMaxDeletes {
		p := Profile{
			ID:        "prof_invalid_md",
			Name:      "Invalid Max Delete",
			Remote:    "myremote",
			LocalPath: "/tmp",
			Flags: ProfileFlags{
				MaxDelete: &md,
			},
		}
		if err := p.Validate(); !errors.Is(err, ErrInvalidMaxDelete) {
			t.Errorf("expected ErrInvalidMaxDelete for %q, got: %v", md, err)
		}
	}

	// Invalid CustomFlags
	pBadFlag := Profile{
		ID:        "prof_bad_flags",
		Name:      "Bad Flags",
		Remote:    "myremote",
		LocalPath: "/tmp",
		Flags: ProfileFlags{
			CustomFlags: "--config /etc/evil.conf",
		},
	}
	if err := pBadFlag.Validate(); err == nil {
		t.Fatal("expected error for prohibited custom flag in Validate()")
	}

	pBadSyntax := Profile{
		ID:        "prof_bad_syntax",
		Name:      "Bad Syntax",
		Remote:    "myremote",
		LocalPath: "/tmp",
		Flags: ProfileFlags{
			CustomFlags: `--filter "unclosed quote`,
		},
	}
	if err := pBadSyntax.Validate(); err == nil {
		t.Fatal("expected error for unclosed quote custom flags in Validate()")
	}
}
