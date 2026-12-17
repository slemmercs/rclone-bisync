package services

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func TestConfigEncryptionService_GetStatus(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Missing file
	missingPath := filepath.Join(tmpDir, "missing.conf")
	svc := NewConfigEncryptionService(&config.Config{RcloneConfigFile: missingPath}, nil, nil)
	status, err := svc.GetStatus(context.Background())
	if err != nil {
		t.Fatalf("unexpected error for missing config: %v", err)
	}
	if status.IsEncrypted {
		t.Errorf("expected missing file to not be encrypted")
	}

	// 2. Unencrypted file
	plainPath := filepath.Join(tmpDir, "plain.conf")
	if err := os.WriteFile(plainPath, []byte("[myremote]\ntype = drive\n"), 0600); err != nil {
		t.Fatal(err)
	}
	svc = NewConfigEncryptionService(&config.Config{RcloneConfigFile: plainPath}, nil, nil)
	status, err = svc.GetStatus(context.Background())
	if err != nil {
		t.Fatalf("unexpected error for plain config: %v", err)
	}
	if status.IsEncrypted {
		t.Errorf("expected plain file to not be encrypted")
	}

	// 3. Encrypted file
	encPath := filepath.Join(tmpDir, "encrypted.conf")
	encContent := "# Encrypted rclone configuration File\n\nRCLONE_ENCRYPT_V0:\nSGVsbG8gV29ybGQ="
	if err := os.WriteFile(encPath, []byte(encContent), 0600); err != nil {
		t.Fatal(err)
	}
	svc = NewConfigEncryptionService(&config.Config{RcloneConfigFile: encPath}, nil, nil)
	status, err = svc.GetStatus(context.Background())
	if err != nil {
		t.Fatalf("unexpected error for encrypted config: %v", err)
	}
	if !status.IsEncrypted {
		t.Errorf("expected encrypted file to be detected as encrypted")
	}
}

func TestConfigEncryptionService_SetPassword(t *testing.T) {
	tmpDir := t.TempDir()
	confPath := filepath.Join(tmpDir, "rclone.conf")

	type cmdCall struct {
		Name string
		Args []string
		Env  []string
	}
	var calls []cmdCall

	mockRunner := func(ctx context.Context, name string, env []string, args ...string) (string, error) {
		calls = append(calls, cmdCall{Name: name, Args: args, Env: env})
		return "success", nil
	}

	svc := NewConfigEncryptionService(&config.Config{RcloneConfigFile: confPath}, nil, mockRunner)

	// Act 1: Empty password
	_, err := svc.SetPassword(context.Background(), models.SetEncryptionRequest{Password: ""})
	if err == nil {
		t.Fatal("expected error for empty password, got nil")
	}

	// Act 2: Valid password
	resp, err := svc.SetPassword(context.Background(), models.SetEncryptionRequest{
		Password:    "newSecret123",
		OldPassword: "oldSecret123",
	})

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "success" {
		t.Errorf("expected status success, got %s", resp.Status)
	}
	if len(calls) == 0 {
		t.Fatalf("expected command runner to be called")
	}
	firstCall := calls[0]
	if firstCall.Name != "rclone" {
		t.Errorf("expected first cmd rclone, got %s", firstCall.Name)
	}

	argString := strings.Join(firstCall.Args, " ")
	if !strings.Contains(argString, "config encryption set") || !strings.Contains(argString, "--config") {
		t.Errorf("unexpected args: %v", firstCall.Args)
	}

	envString := strings.Join(firstCall.Env, " ")
	if !strings.Contains(envString, "NEW_PASS=newSecret123") || !strings.Contains(envString, "OLD_PASS=oldSecret123") {
		t.Errorf("expected env variables to contain passwords, got: %s", envString)
	}
}

func TestConfigEncryptionService_RemovePassword(t *testing.T) {
	tmpDir := t.TempDir()
	encPath := filepath.Join(tmpDir, "encrypted.conf")
	encContent := "# Encrypted rclone configuration File\n\nRCLONE_ENCRYPT_V0:\nSGVsbG8="
	if err := os.WriteFile(encPath, []byte(encContent), 0600); err != nil {
		t.Fatal(err)
	}

	var capturedArgs [][]string
	mockRunner := func(ctx context.Context, name string, env []string, args ...string) (string, error) {
		capturedArgs = append(capturedArgs, args)
		return "success", nil
	}

	svc := NewConfigEncryptionService(&config.Config{
		RcloneConfigFile: encPath,
		SecretsFile:      filepath.Join(tmpDir, "rc-secrets.env"),
	}, nil, mockRunner)

	resp, err := svc.RemovePassword(context.Background(), models.RemoveEncryptionRequest{
		Password: "oldSecret123",
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "success" {
		t.Errorf("expected status success, got %s", resp.Status)
	}
	if len(capturedArgs) == 0 {
		t.Fatalf("expected command runner to be called")
	}
	firstArgs := strings.Join(capturedArgs[0], " ")
	if !strings.Contains(firstArgs, "config encryption remove") {
		t.Errorf("expected config encryption remove args, got: %v", capturedArgs[0])
	}
}

func TestConfigEncryptionService_RemovePassword_AlreadyUnencrypted(t *testing.T) {
	tmpDir := t.TempDir()
	plainPath := filepath.Join(tmpDir, "plain.conf")
	if err := os.WriteFile(plainPath, []byte("[remote]\ntype=drive\n"), 0600); err != nil {
		t.Fatal(err)
	}

	runnerCalled := false
	mockRunner := func(ctx context.Context, name string, env []string, args ...string) (string, error) {
		runnerCalled = true
		return "", fmt.Errorf("should not be called")
	}

	svc := NewConfigEncryptionService(&config.Config{
		RcloneConfigFile: plainPath,
		SecretsFile:      filepath.Join(tmpDir, "rc-secrets.env"),
	}, nil, mockRunner)

	resp, err := svc.RemovePassword(context.Background(), models.RemoveEncryptionRequest{Password: "any"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if runnerCalled {
		t.Errorf("expected runner not to be called for unencrypted file")
	}
	if !strings.Contains(resp.Message, "not encrypted") {
		t.Errorf("unexpected message: %s", resp.Message)
	}
}

func TestConfigEncryptionService_CreatePasswordHelperScript(t *testing.T) {
	scriptPath, err := createPasswordHelperScript()
	if err != nil {
		t.Fatalf("failed to create password helper script: %v", err)
	}
	defer func() {
		_ = os.Remove(scriptPath)
	}()

	info, err := os.Stat(scriptPath)
	if err != nil {
		t.Fatalf("failed to stat script: %v", err)
	}

	// Verify permissions are executable by owner (0700)
	if info.Mode().Perm()&0100 == 0 {
		t.Errorf("expected script to be executable by owner, perm: %o", info.Mode().Perm())
	}

	content, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("failed to read script: %v", err)
	}
	if !strings.Contains(string(content), "RCLONE_PASSWORD_CHANGE") {
		t.Errorf("script content missing RCLONE_PASSWORD_CHANGE logic: %s", string(content))
	}
}

func TestConfigEncryptionService_PassphrasePersistenceAndWarning(t *testing.T) {
	tmpDir := t.TempDir()
	confPath := filepath.Join(tmpDir, "encrypted.conf")
	secretsPath := filepath.Join(tmpDir, "rc-secrets.env")

	// 1. Write encrypted config
	encContent := "# Encrypted rclone configuration File\n\nRCLONE_ENCRYPT_V0:\nSGVsbG8="
	if err := os.WriteFile(confPath, []byte(encContent), 0600); err != nil {
		t.Fatal(err)
	}

	// Ensure RCLONE_CONFIG_PASS env var is cleared for test isolation
	oldEnv := os.Getenv("RCLONE_CONFIG_PASS")
	_ = os.Unsetenv("RCLONE_CONFIG_PASS")
	defer func() {
		if oldEnv != "" {
			_ = os.Setenv("RCLONE_CONFIG_PASS", oldEnv)
		}
	}()

	mockRunner := func(ctx context.Context, name string, env []string, args ...string) (string, error) {
		return "drive:\n", nil
	}

	cfg := &config.Config{
		RcloneConfigFile: confPath,
		SecretsFile:      secretsPath,
	}
	svc := NewConfigEncryptionService(cfg, nil, mockRunner)

	// Status before secrets file: Encrypted=true, HasDaemonPassphrase=false, Warning non-empty
	status, err := svc.GetStatus(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !status.IsEncrypted {
		t.Errorf("expected IsEncrypted=true")
	}
	if status.HasDaemonPassphrase {
		t.Errorf("expected HasDaemonPassphrase=false")
	}
	if status.Warning == "" {
		t.Errorf("expected warning when daemon passphrase is missing")
	}

	// Act 1: SaveDaemonPassphrase with valid password
	saveResp, err := svc.SaveDaemonPassphrase(context.Background(), models.SaveDaemonPassphraseRequest{Password: "mypassword123"})
	if err != nil {
		t.Fatalf("unexpected error saving passphrase: %v", err)
	}
	if saveResp.Status != "success" {
		t.Errorf("expected status success, got %s", saveResp.Status)
	}

	// Verify secrets file contains RCLONE_CONFIG_PASS
	parsed, err := config.ParseEnvFile(secretsPath)
	if err != nil {
		t.Fatalf("failed to parse secrets file: %v", err)
	}
	if parsed["RCLONE_CONFIG_PASS"] != "mypassword123" {
		t.Errorf("expected 'mypassword123', got '%s'", parsed["RCLONE_CONFIG_PASS"])
	}

	// Status after saving: HasDaemonPassphrase=true, Warning=""
	status, err = svc.GetStatus(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !status.HasDaemonPassphrase {
		t.Errorf("expected HasDaemonPassphrase=true after saving")
	}
	if status.Warning != "" {
		t.Errorf("expected empty warning after saving daemon passphrase, got %s", status.Warning)
	}

	// Act 2: SetPassword updates secrets file
	setResp, err := svc.SetPassword(context.Background(), models.SetEncryptionRequest{
		Password:    "newpass456",
		OldPassword: "mypassword123",
	})
	if err != nil {
		t.Fatalf("unexpected error setting password: %v", err)
	}
	if setResp.Status != "success" {
		t.Errorf("expected status success, got %s", setResp.Status)
	}
	parsed, _ = config.ParseEnvFile(secretsPath)
	if parsed["RCLONE_CONFIG_PASS"] != "newpass456" {
		t.Errorf("expected 'newpass456' in secrets file, got '%s'", parsed["RCLONE_CONFIG_PASS"])
	}

	// Act 3: RemovePassword purges secrets file
	remResp, err := svc.RemovePassword(context.Background(), models.RemoveEncryptionRequest{
		Password: "newpass456",
	})
	if err != nil {
		t.Fatalf("unexpected error removing password: %v", err)
	}
	if remResp.Status != "success" {
		t.Errorf("expected status success, got %s", remResp.Status)
	}
	parsed, _ = config.ParseEnvFile(secretsPath)
	if _, exists := parsed["RCLONE_CONFIG_PASS"]; exists {
		t.Errorf("expected RCLONE_CONFIG_PASS to be removed from secrets file")
	}

	// Act 4: SaveDaemonPassphrase with failing runner (invalid password)
	failRunner := func(ctx context.Context, name string, env []string, args ...string) (string, error) {
		return "", fmt.Errorf("bad password")
	}
	failSvc := NewConfigEncryptionService(cfg, nil, failRunner)
	_, err = failSvc.SaveDaemonPassphrase(context.Background(), models.SaveDaemonPassphraseRequest{Password: "wrongpass"})
	if err == nil {
		t.Errorf("expected error when runner fails password validation, got nil")
	}
}

func TestConfigEncryptionService_RestartDaemon(t *testing.T) {
	// 1. Systemctl runner success
	runnerCalled := false
	mockRunner := func(ctx context.Context, name string, env []string, args ...string) (string, error) {
		runnerCalled = true
		if name == "systemctl" && len(args) >= 3 && args[2] == "rclone-daemon.service" {
			return "", nil
		}
		return "", fmt.Errorf("unexpected command")
	}

	svc := NewConfigEncryptionService(&config.Config{}, nil, mockRunner)
	if err := svc.RestartDaemon(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !runnerCalled {
		t.Errorf("expected systemctl runner to be invoked")
	}

	// 2. Runner fails, falls back to Client.Quit
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/core/quit" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer ts.Close()

	rcClient := client.NewRcloneClient(ts.URL, "", "")
	failingRunner := func(ctx context.Context, name string, env []string, args ...string) (string, error) {
		return "", fmt.Errorf("systemctl not available")
	}

	fallbackSvc := NewConfigEncryptionService(&config.Config{}, rcClient, failingRunner)
	if err := fallbackSvc.RestartDaemon(context.Background()); err != nil {
		t.Fatalf("unexpected error during fallback restart: %v", err)
	}

	// 3. Client nil and runner fails
	nilClientSvc := NewConfigEncryptionService(&config.Config{}, nil, failingRunner)
	if err := nilClientSvc.RestartDaemon(context.Background()); err != nil {
		t.Fatalf("unexpected error when client is nil: %v", err)
	}

	// 4. Client PID matches systemd MainPID -> calls systemctl restart
	systemctlRestartCalled := false
	systemdMatchedRunner := func(ctx context.Context, name string, env []string, args ...string) (string, error) {
		if name == "systemctl" && len(args) >= 3 && args[1] == "show" {
			return "MainPID=9999\n", nil
		}
		if name == "systemctl" && len(args) >= 3 && args[1] == "restart" {
			systemctlRestartCalled = true
			return "", nil
		}
		return "", fmt.Errorf("unexpected")
	}

	pidServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/core/pid" {
			_, _ = w.Write([]byte(`{"pid": 9999}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer pidServer.Close()

	matchedSvc := NewConfigEncryptionService(&config.Config{}, client.NewRcloneClient(pidServer.URL, "", ""), systemdMatchedRunner)
	if err := matchedSvc.RestartDaemon(context.Background()); err != nil {
		t.Fatalf("unexpected error during matched systemd restart: %v", err)
	}
	if !systemctlRestartCalled {
		t.Errorf("expected systemctl restart to be invoked when PIDs match")
	}

	// 5. Client PID does NOT match systemd MainPID (e.g. sandbox daemon) -> calls Client.Quit
	clientQuitCalled := false
	mismatchRunner := func(ctx context.Context, name string, env []string, args ...string) (string, error) {
		if name == "systemctl" && len(args) >= 3 && args[1] == "show" {
			return "MainPID=1111\n", nil // systemd PID differs from daemon's 2222
		}
		return "", fmt.Errorf("should not call systemctl restart on mismatch")
	}

	mismatchServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/core/pid" {
			_, _ = w.Write([]byte(`{"pid": 2222}`))
			return
		}
		if r.URL.Path == "/core/quit" {
			clientQuitCalled = true
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mismatchServer.Close()

	mismatchSvc := NewConfigEncryptionService(&config.Config{}, client.NewRcloneClient(mismatchServer.URL, "", ""), mismatchRunner)
	if err := mismatchSvc.RestartDaemon(context.Background()); err != nil {
		t.Fatalf("unexpected error during mismatch restart: %v", err)
	}
	if !clientQuitCalled {
		t.Errorf("expected client.Quit to be invoked when PIDs mismatch (sandbox/container scenario)")
	}
}

func TestConfigEncryptionService_DefaultCommandRunner(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Successful execution
	out, err := DefaultCommandRunner(ctx, "echo", nil, "hello-encryption")
	if err != nil {
		t.Fatalf("expected echo to succeed, got: %v", err)
	}
	if out != "hello-encryption" {
		t.Fatalf("expected 'hello-encryption', got '%s'", out)
	}

	// Failed execution (nonexistent binary)
	_, err = DefaultCommandRunner(ctx, "nonexistent-rclone-bin-xyz-1234", nil)
	if err == nil {
		t.Fatal("expected error for nonexistent binary")
	}

	// Failed command with stderr output
	_, err = DefaultCommandRunner(ctx, "sh", nil, "-c", "echo 'failed message' >&2; exit 1")
	if err == nil || !strings.Contains(err.Error(), "failed message") {
		t.Fatalf("expected stderr output in error message, got: %v", err)
	}
}

func TestConfigEncryptionService_HelperScriptAndSecretFailure(t *testing.T) {
	// 1. Test createPasswordHelperScript with special characters
	scriptPath, err := createPasswordHelperScript()
	if err != nil {
		t.Fatalf("failed to create helper script: %v", err)
	}
	defer os.Remove(scriptPath)

	scriptBytes, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("failed to read helper script: %v", err)
	}
	if !strings.Contains(string(scriptBytes), "printf '%s\\n'") {
		t.Fatalf("expected helper script to use printf '%%s\\n', got: %s", string(scriptBytes))
	}

	// 2. Test SetPassword when secrets file cannot be updated
	tmpDir := t.TempDir()
	confPath := filepath.Join(tmpDir, "rclone.conf")
	_ = os.WriteFile(confPath, []byte("RCLONE_ENCRYPT_V0:\nSGVsbG8="), 0600)

	unwritableDir := filepath.Join(tmpDir, "unwritable")
	_ = os.MkdirAll(unwritableDir, 0500)
	defer os.Chmod(unwritableDir, 0755)
	badSecretsPath := filepath.Join(unwritableDir, "secrets.env")

	mockRunner := func(ctx context.Context, name string, env []string, args ...string) (string, error) {
		return "", nil
	}
	cfg := &config.Config{
		RcloneConfigFile: confPath,
		SecretsFile:      badSecretsPath,
	}
	svc := NewConfigEncryptionService(cfg, nil, mockRunner)

	_, err = svc.SetPassword(context.Background(), models.SetEncryptionRequest{
		Password: "testpassword",
	})
	if err == nil {
		t.Fatal("expected error from SetPassword when secrets file fails to persist")
	}

	// 3. Test RemovePassword when secrets file cannot be updated
	_, err = svc.RemovePassword(context.Background(), models.RemoveEncryptionRequest{
		Password: "testpassword",
	})
	if err == nil {
		t.Fatal("expected error from RemovePassword when secrets file fails to update")
	}
}

func TestConfigEncryptionService_ResolveSecretsFile(t *testing.T) {
	// 1. Explicit Config.SecretsFile
	svc := NewConfigEncryptionService(&config.Config{SecretsFile: "/custom/secrets.env"}, nil, nil)
	if path := svc.ResolveSecretsFile(); path != "/custom/secrets.env" {
		t.Fatalf("expected /custom/secrets.env, got %s", path)
	}

	// 2. Candidate file exists in custom HOME
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	bisyncDir := filepath.Join(tmpHome, "rclone-bisync")
	_ = os.MkdirAll(bisyncDir, 0755)
	expectedCandidate := filepath.Join(bisyncDir, "rc-secrets.env")
	if err := os.WriteFile(expectedCandidate, []byte(""), 0600); err != nil {
		t.Fatalf("failed to write candidate file: %v", err)
	}

	svc2 := NewConfigEncryptionService(&config.Config{}, nil, nil)
	if path := svc2.ResolveSecretsFile(); path != expectedCandidate {
		t.Fatalf("expected %s, got %s", expectedCandidate, path)
	}
}
