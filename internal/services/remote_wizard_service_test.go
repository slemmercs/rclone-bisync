package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

func TestRemoteWizard_CategorizeProvider(t *testing.T) {
	tests := []struct {
		pType    string
		expected models.ProviderCategory
	}{
		{"drive", models.CategoryCloud},
		{"onedrive", models.CategoryCloud},
		{"dropbox", models.CategoryCloud},
		{"s3", models.CategoryObject},
		{"b2", models.CategoryObject},
		{"azureblob", models.CategoryObject},
		{"sftp", models.CategoryProtocol},
		{"webdav", models.CategoryProtocol},
		{"alias", models.CategoryVirtual},
		{"crypt", models.CategoryVirtual},
		{"hasher", models.CategoryVirtual},
		{"unknown_backend", models.CategoryOther},
	}

	for _, tc := range tests {
		got := CategorizeProvider(tc.pType)
		if got != tc.expected {
			t.Errorf("CategorizeProvider(%q) = %q; want %q", tc.pType, got, tc.expected)
		}
	}
}

func TestRemoteWizard_GetProvidersCatalog(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/config/providers" {
			callCount++
			resp := models.ProvidersResponse{
				Providers: []models.Provider{
					{Name: "drive", Description: "Google Drive"},
					{Name: "s3", Description: "Amazon S3"},
					{Name: "sftp", Description: "SSH/SFTP"},
					{Name: "hidden_type", Description: "Secret", Hide: true},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	c := client.NewRcloneClient(server.URL, "", "")
	svc := NewRemoteWizardService(&config.Config{}, c, nil, nil, nil)

	cat, err := svc.GetProvidersCatalog(context.Background(), false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cat.Providers) != 3 {
		t.Fatalf("expected 3 non-hidden providers, got %d", len(cat.Providers))
	}
	for _, p := range cat.Providers {
		if p.Name == "drive" && !p.SupportsOAuth {
			t.Errorf("expected drive to have SupportsOAuth=true, got false")
		}
		if p.Name == "s3" && p.SupportsOAuth {
			t.Errorf("expected s3 to have SupportsOAuth=false, got true")
		}
		if p.Name == "sftp" && p.SupportsOAuth {
			t.Errorf("expected sftp to have SupportsOAuth=false, got true")
		}
	}
	if callCount != 1 {
		t.Fatalf("expected 1 call, got %d", callCount)
	}

	catCached, err := svc.GetProvidersCatalog(context.Background(), false)
	if err != nil {
		t.Fatalf("unexpected cached error: %v", err)
	}
	if len(catCached.Providers) != 3 {
		t.Fatalf("expected 3 cached providers, got %d", len(catCached.Providers))
	}
	if callCount != 1 {
		t.Fatalf("expected call count to remain 1, got %d", callCount)
	}

	_, err = svc.GetProvidersCatalog(context.Background(), true)
	if err != nil {
		t.Fatalf("unexpected error on force refresh: %v", err)
	}
	if callCount != 2 {
		t.Fatalf("expected call count 2 after force refresh, got %d", callCount)
	}
}

func TestRemoteWizard_CreateRemote(t *testing.T) {
	tmpDir := t.TempDir()

	profStore, err := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), filepath.Join(tmpDir, "history.json"))
	if err != nil {
		t.Fatalf("failed to create profStore: %v", err)
	}
	profSvc := profiles.NewService(profStore, nil, nil)

	oauthRunning := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/listremotes":
			_ = json.NewEncoder(w).Encode(map[string][]string{"remotes": {"existing_rem:"}})
		case "/config/create":
			w.WriteHeader(http.StatusOK)
		case "/config/oauthstatus":
			if oauthRunning {
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "running", "authUrl": "http://127.0.0.1:53682/auth?state=xyz"})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "idle"})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	c := client.NewRcloneClient(server.URL, "", "")
	telSvc := NewTelemetryService(&config.Config{}, c)
	svc := NewRemoteWizardService(&config.Config{}, c, nil, profSvc, telSvc)

	// Empty name validation
	_, err = svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{Name: ""}, "test")
	if err == nil {
		t.Fatalf("expected error for empty name")
	}

	// Invalid characters
	_, err = svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{Name: "invalid name/slash"}, "test")
	if err == nil {
		t.Fatalf("expected error for invalid characters")
	}

	// Existing remote collision
	_, err = svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{Name: "existing_rem", Type: "s3"}, "test")
	if err == nil {
		t.Fatalf("expected error for existing remote collision")
	}

	// Successful creation with Profile Bridge
	res, err := svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
		Name:          "new_backup",
		Type:          "s3",
		Parameters:    map[string]interface{}{"provider": "AWS"},
		CreateProfile: true,
		LocalPath:     filepath.Join(tmpDir, "sync_folder"),
		RemoteSubpath: "backups/prod",
		ProfileName:   "Backup Profile",
		Schedule:      "1h",
	}, "test-actor")

	if err != nil {
		t.Fatalf("unexpected error creating remote: %v", err)
	}
	if !res.Success || res.RemoteName != "new_backup" {
		t.Fatalf("unexpected response: %+v", res)
	}
	if res.NeedsAuth || res.Status != "created" {
		t.Fatalf("expected created status and needsAuth=false, got: %+v", res)
	}
	if res.ProfileID == "" || res.ProfileName != "Backup Profile" {
		t.Fatalf("expected profile ID and name, got: %+v", res)
	}

	prof, err := profStore.Get(res.ProfileID)
	if err != nil || prof.FullRemoteTarget() != "new_backup:backups/prod" || prof.Schedule != "1h" {
		t.Fatalf("expected created profile with target new_backup:backups/prod and schedule 1h, got %+v (err: %v)", prof, err)
	}

	// Test OAuth Pending Flow
	oauthRunning = true
	resOAuth, err := svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
		Name: "gdrive_interactive",
		Type: "drive",
	}, "test-actor")
	if err != nil {
		t.Fatalf("unexpected error creating oauth remote: %v", err)
	}
	if !resOAuth.NeedsAuth || resOAuth.Status != "oauth_pending" || resOAuth.AuthURL != "http://127.0.0.1:53682/auth?state=xyz" {
		t.Fatalf("expected oauth_pending status with authURL, got: %+v", resOAuth)
	}
}

func TestRemoteWizard_CreateRemote_WithEncryption(t *testing.T) {
	tmpDir := t.TempDir()

	profStore, err := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), filepath.Join(tmpDir, "history.json"))
	if err != nil {
		t.Fatalf("failed to create profStore: %v", err)
	}
	profSvc := profiles.NewService(profStore, nil, nil)

	createdRemotes := make([]string, 0)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/listremotes":
			_ = json.NewEncoder(w).Encode(map[string][]string{"remotes": createdRemotes})
		case "/core/obscure":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]string{"obscured": "obs_" + req["clear"]})
		case "/config/create":
			var req map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&req)
			name := req["name"].(string)
			createdRemotes = append(createdRemotes, name+":")
			w.WriteHeader(http.StatusOK)
		case "/config/oauthstatus":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "idle"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	c := client.NewRcloneClient(server.URL, "", "")
	telSvc := NewTelemetryService(&config.Config{}, c)
	cryptSvc := NewCryptService(&config.Config{}, c, nil, profSvc, telSvc)
	svc := NewRemoteWizardService(&config.Config{}, c, nil, profSvc, telSvc)
	svc.SetCryptService(cryptSvc)

	res, err := svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
		Name:                    "s3_vault",
		Type:                    "s3",
		Parameters:              map[string]interface{}{"provider": "AWS"},
		EncryptRemote:           true,
		CryptPassword:           "secretpassword",
		CryptFilenameEncryption: "standard",
		CreateProfile:           true,
		LocalPath:               filepath.Join(tmpDir, "local_sync"),
		RemoteSubpath:           "vault/folder",
		Schedule:                "daily",
	}, "test-actor")

	if err != nil {
		t.Fatalf("unexpected error creating encrypted remote: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected success, got %+v", res)
	}
	if res.ProfileID == "" {
		t.Fatal("expected profile to be created")
	}

	prof, err := profStore.Get(res.ProfileID)
	if err != nil {
		t.Fatalf("failed to retrieve profile: %v", err)
	}
	if prof.Remote != "s3_vault_crypt" {
		t.Errorf("expected profile remote to be s3_vault_crypt, got %q", prof.Remote)
	}
	if prof.RemotePath != "" {
		t.Errorf("expected empty RemotePath on crypt profile, got %q", prof.RemotePath)
	}
}

func TestRemoteWizard_DeleteRemote(t *testing.T) {
	tmpDir := t.TempDir()
	profStore, err := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), filepath.Join(tmpDir, "history.json"))
	if err != nil {
		t.Fatalf("failed to create profStore: %v", err)
	}
	profSvc := profiles.NewService(profStore, nil, nil)

	_, err = profSvc.Create(context.Background(), &profiles.Profile{
		ID:         "prof-1",
		Name:       "Production Sync",
		Remote:     "target_remote",
		RemotePath: "bucket/data",
		LocalPath:  tmpDir,
	})
	if err != nil {
		t.Fatalf("failed to create profile: %v", err)
	}

	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/config/delete" {
			deleted = true
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	c := client.NewRcloneClient(server.URL, "", "")
	svc := NewRemoteWizardService(&config.Config{}, c, nil, profSvc, nil)

	// Blocked without force
	err = svc.DeleteRemote(context.Background(), "target_remote", false, "test")
	if err == nil {
		t.Fatalf("expected error deleting remote referenced by profile")
	}

	// Succeeds with force=true
	err = svc.DeleteRemote(context.Background(), "target_remote", true, "test")
	if err != nil {
		t.Fatalf("expected deletion to succeed with force: %v", err)
	}
	if !deleted {
		t.Fatalf("expected delete request to be sent to mock server")
	}
}

func TestRemoteWizard_VirtualGuardrails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := client.NewRcloneClient(server.URL, "", "")
	svc := NewRemoteWizardService(&config.Config{}, c, nil, nil, nil)

	// Virtual provider cannot be wrapped in crypt
	_, err := svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
		Name:          "my_hasher",
		Type:          "hasher",
		EncryptRemote: true,
	}, "test")
	if err == nil || !strings.Contains(err.Error(), "cannot wrap virtual remote") {
		t.Fatalf("expected virtual crypt wrap error, got: %v", err)
	}

	// Virtual provider cannot be wrapped in hasher
	_, err = svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
		Name:             "my_alias",
		Type:             "alias",
		AccelerateHasher: true,
	}, "test")
	if err == nil || !strings.Contains(err.Error(), "cannot wrap virtual remote") {
		t.Fatalf("expected virtual hasher wrap error, got: %v", err)
	}

	// Union/combine cannot create sync profiles
	_, err = svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
		Name:          "my_union",
		Type:          "union",
		CreateProfile: true,
	}, "test")
	if err == nil || !strings.Contains(err.Error(), "unsupported as targets for bidirectional sync") {
		t.Fatalf("expected union profile reject error, got: %v", err)
	}
}

func TestRemoteWizard_BucketSubpathValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := client.NewRcloneClient(server.URL, "", "")
	svc := NewRemoteWizardService(&config.Config{}, c, nil, nil, nil)

	// S3 with EncryptRemote requires bucket
	_, err := svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
		Name:          "s3_raw",
		Type:          "s3",
		EncryptRemote: true,
	}, "test")
	if err == nil || !strings.Contains(err.Error(), "requires specifying a bucket") {
		t.Fatalf("expected bucket requirement error, got: %v", err)
	}

	// B2 with AccelerateHasher requires bucket
	_, err = svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
		Name:             "b2_raw",
		Type:             "b2",
		AccelerateHasher: true,
	}, "test")
	if err == nil || !strings.Contains(err.Error(), "requires specifying a bucket") {
		t.Fatalf("expected bucket requirement error, got: %v", err)
	}
}

func TestRemoteWizard_DualWrapChaining_BaseCryptHasher(t *testing.T) {
	tmpDir := t.TempDir()
	profStore, err := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), filepath.Join(tmpDir, "history.json"))
	if err != nil {
		t.Fatalf("failed to create profStore: %v", err)
	}
	profSvc := profiles.NewService(profStore, nil, nil)

	createdRemotes := make([]string, 0)
	createdParams := make(map[string]map[string]interface{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/listremotes":
			_ = json.NewEncoder(w).Encode(map[string][]string{"remotes": createdRemotes})
		case "/core/obscure":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]string{"obscured": "obs_" + req["clear"]})
		case "/config/create":
			var req map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&req)
			name := req["name"].(string)
			createdRemotes = append(createdRemotes, name+":")
			if params, ok := req["parameters"].(map[string]interface{}); ok {
				createdParams[name] = params
			}
			w.WriteHeader(http.StatusOK)
		case "/config/oauthstatus":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "idle"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	c := client.NewRcloneClient(server.URL, "", "")
	telSvc := NewTelemetryService(&config.Config{}, c)
	cryptSvc := NewCryptService(&config.Config{}, c, nil, profSvc, telSvc)
	hasherSvc := NewHasherService(&config.Config{}, c, nil, profSvc, telSvc)
	svc := NewRemoteWizardService(&config.Config{}, c, nil, profSvc, telSvc)
	svc.SetCryptService(cryptSvc)
	svc.SetHasherService(hasherSvc)

	res, err := svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
		Name:                    "my_cloud",
		Type:                    "s3",
		Parameters:              map[string]interface{}{"provider": "AWS"},
		RemoteSubpath:           "mybucket/vault",
		EncryptRemote:           true,
		CryptPassword:           "secretpass",
		CryptFilenameEncryption: "standard",
		AccelerateHasher:        true,
		HasherHashes:            []string{"md5", "sha1"},
		CreateProfile:           true,
		LocalPath:               filepath.Join(tmpDir, "local_sync"),
		Schedule:                "manual",
	}, "test-actor")

	if err != nil {
		t.Fatalf("unexpected error creating dual-wrapped remote: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected success, got %+v", res)
	}

	if len(createdRemotes) != 3 {
		t.Fatalf("expected 3 remotes created (base, crypt, hasher), got: %v", createdRemotes)
	}

	cryptParams := createdParams["my_cloud_crypt"]
	if cryptParams["remote"] != "my_cloud:mybucket/vault" {
		t.Errorf("expected crypt remote to point to 'my_cloud:mybucket/vault', got %v", cryptParams["remote"])
	}

	hasherParams := createdParams["my_cloud_crypt_hasher"]
	if hasherParams["remote"] != "my_cloud_crypt:" {
		t.Errorf("expected hasher remote to point to 'my_cloud_crypt:', got %v", hasherParams["remote"])
	}
	if hasherParams["hashes"] != "md5,sha1" {
		t.Errorf("expected hashes 'md5,sha1', got %v", hasherParams["hashes"])
	}

	prof, err := profStore.Get(res.ProfileID)
	if err != nil {
		t.Fatalf("failed to retrieve profile: %v", err)
	}
	if prof.Remote != "my_cloud_crypt_hasher" {
		t.Errorf("expected profile target remote 'my_cloud_crypt_hasher', got %q", prof.Remote)
	}
	if prof.RemotePath != "" {
		t.Errorf("expected empty RemotePath on chained profile, got %q", prof.RemotePath)
	}
}

func TestRemoteWizard_HasherOnlyWrap(t *testing.T) {
	tmpDir := t.TempDir()
	profStore, err := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), filepath.Join(tmpDir, "history.json"))
	if err != nil {
		t.Fatalf("failed to create profStore: %v", err)
	}
	profSvc := profiles.NewService(profStore, nil, nil)

	createdRemotes := make([]string, 0)
	createdParams := make(map[string]map[string]interface{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/listremotes":
			_ = json.NewEncoder(w).Encode(map[string][]string{"remotes": createdRemotes})
		case "/config/create":
			var req map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&req)
			name := req["name"].(string)
			createdRemotes = append(createdRemotes, name+":")
			if params, ok := req["parameters"].(map[string]interface{}); ok {
				createdParams[name] = params
			}
			w.WriteHeader(http.StatusOK)
		case "/config/oauthstatus":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "idle"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	c := client.NewRcloneClient(server.URL, "", "")
	telSvc := NewTelemetryService(&config.Config{}, c)
	hasherSvc := NewHasherService(&config.Config{}, c, nil, profSvc, telSvc)
	svc := NewRemoteWizardService(&config.Config{}, c, nil, profSvc, telSvc)
	svc.SetHasherService(hasherSvc)

	res, err := svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
		Name:             "my_sftp",
		Type:             "sftp",
		Parameters:       map[string]interface{}{"host": "example.com"},
		RemoteSubpath:    "uploads",
		AccelerateHasher: true,
		CreateProfile:    true,
		LocalPath:        filepath.Join(tmpDir, "local_sftp"),
		Schedule:         "daily",
	}, "test-actor")

	if err != nil {
		t.Fatalf("unexpected error creating hasher-only remote: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected success, got %+v", res)
	}

	if len(createdRemotes) != 2 {
		t.Fatalf("expected 2 remotes created (base, hasher), got: %v", createdRemotes)
	}

	hasherParams := createdParams["my_sftp_hasher"]
	if hasherParams["remote"] != "my_sftp:uploads" {
		t.Errorf("expected hasher remote 'my_sftp:uploads', got %v", hasherParams["remote"])
	}

	prof, err := profStore.Get(res.ProfileID)
	if err != nil {
		t.Fatalf("failed to retrieve profile: %v", err)
	}
	if prof.Remote != "my_sftp_hasher" {
		t.Errorf("expected profile target 'my_sftp_hasher', got %q", prof.Remote)
	}
	if prof.RemotePath != "" {
		t.Errorf("expected empty RemotePath on hasher profile, got %q", prof.RemotePath)
	}
}

func TestRemoteWizard_PathTraversalValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := client.NewRcloneClient(server.URL, "", "")
	svc := NewRemoteWizardService(&config.Config{}, c, nil, nil, nil)

	traversalPaths := []string{
		"../relative_escape",
		"../../etc/passwd",
		"/tmp/../../etc",
		"sub/../../forbidden",
	}

	for _, badPath := range traversalPaths {
		_, err := svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
			Name:          "valid_rem",
			Type:          "s3",
			CreateProfile: true,
			LocalPath:     badPath,
		}, "test")
		if err == nil || !strings.Contains(err.Error(), "path traversal forbidden") {
			t.Errorf("expected path traversal rejection for %q, got: %v", badPath, err)
		}
	}
}

func TestRemoteWizard_FailClosedOverlayRollback(t *testing.T) {
	deletedRemotes := make([]string, 0)
	createdRemotes := make([]string, 0)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/listremotes":
			_ = json.NewEncoder(w).Encode(map[string][]string{"remotes": createdRemotes})
		case "/config/create":
			var req map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&req)
			name := req["name"].(string)
			rType := req["type"].(string)
			if rType == "crypt" {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "simulated crypt failure"})
				return
			}
			createdRemotes = append(createdRemotes, name+":")
			w.WriteHeader(http.StatusOK)
		case "/config/delete":
			var req map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&req)
			name := req["name"].(string)
			deletedRemotes = append(deletedRemotes, name)
			w.WriteHeader(http.StatusOK)
		case "/config/oauthstatus":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "idle"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	c := client.NewRcloneClient(server.URL, "", "")
	cryptSvc := NewCryptService(&config.Config{}, c, nil, nil, nil)
	svc := NewRemoteWizardService(&config.Config{}, c, nil, nil, nil)
	svc.SetCryptService(cryptSvc)

	res, err := svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
		Name:          "rollback_rem",
		Type:          "s3",
		RemoteSubpath: "mybucket",
		EncryptRemote: true,
		CryptPassword: "password123",
	}, "test-actor")

	if err != nil {
		t.Fatalf("unexpected top-level error: %v", err)
	}
	if res.Success {
		t.Fatalf("expected fail-closed res.Success=false, got true")
	}
	if !strings.Contains(res.Message, "rolling back") {
		t.Errorf("expected rollback message, got: %s", res.Message)
	}
	if len(deletedRemotes) != 1 || deletedRemotes[0] != "rollback_rem" {
		t.Errorf("expected rollback deletion of base remote 'rollback_rem', got: %v", deletedRemotes)
	}
}

func TestRemoteWizard_AuditLoggingWithSecretRedaction(t *testing.T) {
	tmpDir := t.TempDir()
	auditDBPath := filepath.Join(tmpDir, "audit.db")
	db, err := audit.OpenDB(auditDBPath)
	if err != nil {
		t.Fatalf("failed to open audit db: %v", err)
	}
	defer db.Close()
	auditSvc := NewAuditService(db, nil)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/listremotes":
			_ = json.NewEncoder(w).Encode(map[string][]string{"remotes": {}})
		case "/config/create":
			w.WriteHeader(http.StatusOK)
		case "/config/delete":
			w.WriteHeader(http.StatusOK)
		case "/config/dump":
			_ = json.NewEncoder(w).Encode(map[string]map[string]any{})
		case "/config/oauthstatus":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "idle"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	c := client.NewRcloneClient(server.URL, "", "")
	svc := NewRemoteWizardService(&config.Config{}, c, nil, nil, nil)
	svc.SetAuditService(auditSvc)

	// 1. Test CreateRemote records ActionRemoteCreated with secrets redacted
	_, err = svc.CreateRemote(context.Background(), models.CreateRemoteBridgeRequest{
		Name: "secure_remote",
		Type: "s3",
		Parameters: map[string]interface{}{
			"provider":          "AWS",
			"secret_access_key": "SUPER_SECRET_KEY_12345",
			"token":             "BEARER_TOKEN_ABCDE",
			"region":            "us-east-1",
		},
	}, "sec-auditor")
	if err != nil {
		t.Fatalf("unexpected error creating remote: %v", err)
	}

	records, _, err := auditSvc.Query(audit.Filter{Limit: 10})
	if err != nil {
		t.Fatalf("failed to query audit events: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 audit event, got %d", len(records))
	}
	rec := records[0]
	if rec.Action != audit.ActionRemoteCreated {
		t.Errorf("expected action %q, got %q", audit.ActionRemoteCreated, rec.Action)
	}
	if rec.Actor != "sec-auditor" {
		t.Errorf("expected actor 'sec-auditor', got %q", rec.Actor)
	}
	detailsStr := string(rec.Details)
	if strings.Contains(detailsStr, "SUPER_SECRET_KEY_12345") || strings.Contains(detailsStr, "BEARER_TOKEN_ABCDE") {
		t.Errorf("secrets leaked in audit details: %s", detailsStr)
	}
	if !strings.Contains(detailsStr, "********") {
		t.Errorf("expected ******** in audit details: %s", detailsStr)
	}

	// 2. Test DeleteRemote records ActionRemoteDeleted
	err = svc.DeleteRemote(context.Background(), "secure_remote", false, "sec-auditor")
	if err != nil {
		t.Fatalf("unexpected error deleting remote: %v", err)
	}
	records, _, err = auditSvc.Query(audit.Filter{Limit: 10})
	if err != nil {
		t.Fatalf("failed to query audit events: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 audit events, got %d", len(records))
	}
	delRec := records[0] // newest first
	if delRec.Action != audit.ActionRemoteDeleted {
		t.Errorf("expected action %q, got %q", audit.ActionRemoteDeleted, delRec.Action)
	}
}
