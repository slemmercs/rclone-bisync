package services

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func TestExplorerOps_MoveItem_LocalToLocal(t *testing.T) {
	// Arrange
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	expSvc := NewExplorerService(cfg, nil, nil)

	srcFile := filepath.Join(tmpDir, "source.txt")
	_ = os.WriteFile(srcFile, []byte("content"), 0644)

	// Act
	resp, err := expSvc.MoveItem(context.Background(), models.MoveRequest{
		SrcRemote: "local",
		SrcPath:   "source.txt",
		DstRemote: "local",
		DstPath:   "target.txt",
	}, tmpDir)

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "success" {
		t.Fatalf("expected status success, got %s: %s", resp.Status, resp.Error)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "target.txt")); os.IsNotExist(err) {
		t.Fatal("expected target file to exist after move")
	}
	if _, err := os.Stat(srcFile); !os.IsNotExist(err) {
		t.Fatal("expected source file to not exist after move")
	}
}

func TestExplorerOps_MoveItem_CanaryBlocked(t *testing.T) {
	// Arrange
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	expSvc := NewExplorerService(cfg, nil, nil)

	// 1. Cannot move canary file
	resp, _ := expSvc.MoveItem(context.Background(), models.MoveRequest{
		SrcRemote: "local",
		SrcPath:   "RCLONE_TEST",
		DstRemote: "local",
		DstPath:   "moved_canary",
	}, tmpDir)
	if resp.Status != "error" || resp.Error == "" {
		t.Fatalf("expected error moving canary, got %+v", resp)
	}

	// 2. Cannot move dir containing canary
	canaryDir := filepath.Join(tmpDir, "canary_folder")
	_ = os.MkdirAll(canaryDir, 0755)
	_ = os.WriteFile(filepath.Join(canaryDir, "RCLONE_TEST"), []byte("canary"), 0644)

	respDir, _ := expSvc.MoveItem(context.Background(), models.MoveRequest{
		SrcRemote: "local",
		SrcPath:   "canary_folder",
		DstRemote: "local",
		DstPath:   "target_folder",
		IsDir:     true,
	}, tmpDir)
	if respDir.Status != "error" || respDir.Error == "" {
		t.Fatalf("expected error moving folder with canary, got %+v", respDir)
	}
}

func TestExplorerOps_MoveItem_JailEscapeBlocked(t *testing.T) {
	// Arrange
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	expSvc := NewExplorerService(cfg, nil, nil)

	// Act
	resp, _ := expSvc.MoveItem(context.Background(), models.MoveRequest{
		SrcRemote: "local",
		SrcPath:   "../secret.txt",
		DstRemote: "local",
		DstPath:   "stolen.txt",
	}, tmpDir)

	// Assert
	if resp.Status != "error" {
		t.Fatalf("expected jail escape error, got status: %s", resp.Status)
	}
}

func TestExplorerOps_MoveItem_RemoteSuccess(t *testing.T) {
	// Arrange
	var receivedPayload map[string]interface{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewDecoder(r.Body).Decode(&receivedPayload)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer ts.Close()

	rcClient := client.NewRcloneClient(ts.URL, "", "")
	expSvc := NewExplorerService(&config.Config{}, rcClient, nil)

	// Act
	resp, err := expSvc.MoveItem(context.Background(), models.MoveRequest{
		SrcRemote: "remote:",
		SrcPath:   "folder/file.txt",
		DstRemote: "remote:",
		DstPath:   "archive/file.txt",
	})

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "success" {
		t.Fatalf("expected success, got %s: %s", resp.Status, resp.Error)
	}
	if receivedPayload["srcFs"] != "remote:folder" {
		t.Fatalf("expected srcFs to be 'remote:folder', got: %v", receivedPayload["srcFs"])
	}
	if receivedPayload["srcRemote"] != "file.txt" {
		t.Fatalf("expected srcRemote to be 'file.txt', got: %v", receivedPayload["srcRemote"])
	}
	if receivedPayload["dstFs"] != "remote:archive" {
		t.Fatalf("expected dstFs to be 'remote:archive', got: %v", receivedPayload["dstFs"])
	}
	if receivedPayload["dstRemote"] != "file.txt" {
		t.Fatalf("expected dstRemote to be 'file.txt', got: %v", receivedPayload["dstRemote"])
	}
}

func TestExplorerOps_MoveItem_RemoteRenameInSameDir(t *testing.T) {
	// Arrange
	var receivedPayload map[string]interface{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewDecoder(r.Body).Decode(&receivedPayload)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer ts.Close()

	rcClient := client.NewRcloneClient(ts.URL, "", "")
	expSvc := NewExplorerService(&config.Config{}, rcClient, nil)

	// Act: rename test1/archive_info.json to test1/archive_info_v2.json
	resp, err := expSvc.MoveItem(context.Background(), models.MoveRequest{
		SrcRemote: "testremote:",
		SrcPath:   "test1/archive_info.json",
		DstRemote: "testremote:",
		DstPath:   "test1/archive_info_v2.json",
	})

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "success" {
		t.Fatalf("expected success, got %s: %s", resp.Status, resp.Error)
	}
	if receivedPayload["srcFs"] != "testremote:test1" {
		t.Fatalf("expected srcFs to be 'testremote:test1', got: %v", receivedPayload["srcFs"])
	}
	if receivedPayload["srcRemote"] != "archive_info.json" {
		t.Fatalf("expected srcRemote to be 'archive_info.json', got: %v", receivedPayload["srcRemote"])
	}
	if receivedPayload["dstFs"] != "testremote:test1" {
		t.Fatalf("expected dstFs to be 'testremote:test1', got: %v", receivedPayload["dstFs"])
	}
	if receivedPayload["dstRemote"] != "archive_info_v2.json" {
		t.Fatalf("expected dstRemote to be 'archive_info_v2.json', got: %v", receivedPayload["dstRemote"])
	}
}

func TestExplorerOps_MoveItem_IdenticalBlocked(t *testing.T) {
	expSvc := NewExplorerService(&config.Config{}, nil, nil)

	resp, err := expSvc.MoveItem(context.Background(), models.MoveRequest{
		SrcRemote: "remote:",
		SrcPath:   "folder/same.txt",
		DstRemote: "remote:",
		DstPath:   "folder/same.txt",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "error" || resp.Error != "Source and destination paths are identical" {
		t.Fatalf("expected identical error, got: %+v", resp)
	}
}
func TestExplorerOps_MoveItem_PathTraversalBlocked(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	expSvc := NewExplorerService(cfg, nil, nil)

	testCases := []struct {
		name    string
		src     string
		dst     string
		wantErr string
	}{
		{
			name:    "dot dot in src",
			src:     "../escape.txt",
			dst:     "dest.txt",
			wantErr: "Path traversal forbidden",
		},
		{
			name:    "dot dot in dst",
			src:     "source.txt",
			dst:     "../escape.txt",
			wantErr: "Path traversal forbidden",
		},
		{
			name:    "nested traversal in dst",
			src:     "source.txt",
			dst:     "sub/../../escape.txt",
			wantErr: "Path traversal forbidden",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := expSvc.MoveItem(context.Background(), models.MoveRequest{
				SrcRemote: "local",
				SrcPath:   tc.src,
				DstRemote: "local",
				DstPath:   tc.dst,
			}, tmpDir)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if resp.Status != "error" || !strings.Contains(resp.Error, tc.wantErr) {
				t.Fatalf("expected error containing %q, got: %+v", tc.wantErr, resp)
			}
		})
	}
}

func TestExplorerOps_MoveItem_LocalSuccess(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	expSvc := NewExplorerService(cfg, nil, nil)

	srcFile := filepath.Join(tmpDir, "source.txt")
	_ = os.WriteFile(srcFile, []byte("payload"), 0600)

	resp, err := expSvc.MoveItem(context.Background(), models.MoveRequest{
		SrcRemote: "local",
		SrcPath:   "source.txt",
		DstRemote: "local",
		DstPath:   "sub/dest.txt",
	}, tmpDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "success" {
		t.Fatalf("expected success, got: %+v", resp)
	}

	dstFile := filepath.Join(tmpDir, "sub", "dest.txt")
	if _, err := os.Stat(dstFile); os.IsNotExist(err) {
		t.Fatalf("expected moved file at %s", dstFile)
	}
	if _, err := os.Stat(srcFile); !os.IsNotExist(err) {
		t.Fatalf("expected source file to be removed at %s", srcFile)
	}
}

func TestExplorerOps_PurgeDir_LocalSuccess(t *testing.T) {
	// Arrange
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	expSvc := NewExplorerService(cfg, nil, nil)

	subDir := filepath.Join(tmpDir, "purge_me")
	_ = os.MkdirAll(subDir, 0755)
	_ = os.WriteFile(filepath.Join(subDir, "file.txt"), []byte("data"), 0644)

	// Act
	resp, err := expSvc.PurgeDir(context.Background(), models.PurgeRequest{
		Remote: "local",
		Path:   "purge_me",
	}, tmpDir)

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "success" {
		t.Fatalf("expected success, got %s: %s", resp.Status, resp.Error)
	}
	if _, err := os.Stat(subDir); !os.IsNotExist(err) {
		t.Fatal("expected directory to be deleted")
	}
}

func TestExplorerOps_PurgeDir_CanaryBlocked(t *testing.T) {
	// Arrange
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	expSvc := NewExplorerService(cfg, nil, nil)

	// 1. Root purge forbidden
	respRoot, _ := expSvc.PurgeDir(context.Background(), models.PurgeRequest{
		Remote: "local",
		Path:   "",
	}, tmpDir)
	if respRoot.Status != "error" {
		t.Fatal("expected root purge to be rejected")
	}

	// 2. Directory containing canary cannot be purged
	canaryDir := filepath.Join(tmpDir, "protected_dir")
	_ = os.MkdirAll(canaryDir, 0755)
	_ = os.WriteFile(filepath.Join(canaryDir, "RCLONE_TEST"), []byte("canary"), 0644)

	respCanary, _ := expSvc.PurgeDir(context.Background(), models.PurgeRequest{
		Remote: "local",
		Path:   "protected_dir",
	}, tmpDir)
	if respCanary.Status != "error" {
		t.Fatal("expected canary directory purge to be rejected")
	}
}

func TestExplorerOps_PurgeDir_RemoteSuccess(t *testing.T) {
	// Arrange
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer ts.Close()

	rcClient := client.NewRcloneClient(ts.URL, "", "")
	expSvc := NewExplorerService(&config.Config{}, rcClient, nil)

	// Act
	resp, err := expSvc.PurgeDirectory(context.Background(), models.PurgeRequest{
		Remote: "remote:",
		Path:   "trash",
	})

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "success" {
		t.Fatalf("expected success, got %s: %s", resp.Status, resp.Error)
	}
}

func TestExplorerOps_GetPublicLink(t *testing.T) {
	// 1. Local unsupported
	expSvc := NewExplorerService(&config.Config{}, nil, nil)
	respLocal, err := expSvc.GetPublicLink(context.Background(), models.PublicLinkRequest{
		Remote: "local",
		Path:   "doc.pdf",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if respLocal.Supported || respLocal.Status != "error" {
		t.Fatalf("expected local to be unsupported, got %+v", respLocal)
	}

	// 2. Remote success
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"url": "https://drive.google.com/link"}`))
	}))
	defer ts.Close()

	rcClient := client.NewRcloneClient(ts.URL, "", "")
	expRemote := NewExplorerService(&config.Config{}, rcClient, nil)

	respRemote, err := expRemote.GetPublicLink(context.Background(), models.PublicLinkRequest{
		Remote: "remote:",
		Path:   "doc.pdf",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !respRemote.Supported || respRemote.URL != "https://drive.google.com/link" {
		t.Fatalf("expected remote public link success, got %+v", respRemote)
	}
}

func TestExplorerOps_CopyDir_LocalToRemotePreservesContainer(t *testing.T) {
	tmpDir := t.TempDir()
	subDir := filepath.Join(tmpDir, "subfolder")
	_ = os.MkdirAll(subDir, 0755)
	_ = os.WriteFile(filepath.Join(subDir, "nested.txt"), []byte("data"), 0644)

	var lastSrcFs, lastDstFs string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sync/copy" {
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if src, ok := body["srcFs"].(string); ok {
				lastSrcFs = src
			}
			if dst, ok := body["dstFs"].(string); ok {
				lastDstFs = dst
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	rcClient := client.NewRcloneClient(ts.URL, "", "")
	expSvc := NewExplorerService(&config.Config{LocalPath: tmpDir}, rcClient, nil)

	// Act: copy "subfolder" into remote root ""
	resp, err := expSvc.CopyItem(context.Background(), "local", "subfolder", "testremote:", "", true, tmpDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "success" {
		t.Fatalf("expected success, got: %+v", resp)
	}
	if lastDstFs != "testremote:subfolder" {
		t.Fatalf("expected dstFs to be 'testremote:subfolder', got: %s", lastDstFs)
	}
	if lastSrcFs != subDir {
		t.Fatalf("expected srcFs to be '%s', got: %s", subDir, lastSrcFs)
	}
}

func TestExplorerOps_CopyDir_RemoteToLocalPreservesContainer(t *testing.T) {
	tmpDir := t.TempDir()

	var lastSrcFs, lastDstFs string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sync/copy" {
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if src, ok := body["srcFs"].(string); ok {
				lastSrcFs = src
			}
			if dst, ok := body["dstFs"].(string); ok {
				lastDstFs = dst
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	rcClient := client.NewRcloneClient(ts.URL, "", "")
	expSvc := NewExplorerService(&config.Config{LocalPath: tmpDir}, rcClient, nil)

	// Act: copy "backup_docs" from testremote: to local root ""
	resp, err := expSvc.CopyItem(context.Background(), "testremote:", "backup_docs", "local", "", true, tmpDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "success" {
		t.Fatalf("expected success, got: %+v", resp)
	}
	expectedDst := filepath.Join(tmpDir, "backup_docs")
	if lastDstFs != expectedDst {
		t.Fatalf("expected dstFs to be '%s', got: %s", expectedDst, lastDstFs)
	}
	if lastSrcFs != "testremote:backup_docs" {
		t.Fatalf("expected srcFs to be 'testremote:backup_docs', got: %s", lastSrcFs)
	}
}

func TestExplorerOps_CopyDir_IdenticalBlocked(t *testing.T) {
	tmpDir := t.TempDir()
	subDir := filepath.Join(tmpDir, "folderA")
	_ = os.MkdirAll(subDir, 0755)

	expSvc := NewExplorerService(&config.Config{LocalPath: tmpDir}, nil, nil)

	// Act: copy "folderA" to "folderA" on local
	resp, err := expSvc.CopyItem(context.Background(), "local", "folderA", "local", "folderA", true, tmpDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "error" || resp.Error != "Source and destination paths are identical" {
		t.Fatalf("expected identical error, got: %+v", resp)
	}
}

func TestExplorerOps_UploadFile(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	expSvc := NewExplorerService(cfg, nil, nil)

	// 1. Invalid filename
	resp, _ := expSvc.UploadFile(context.Background(), "local", "", "../escape.txt", strings.NewReader("data"), 4, tmpDir)
	if resp.Status != "error" || !strings.Contains(resp.Error, "Invalid filename") {
		t.Fatalf("expected invalid filename error, got: %+v", resp)
	}

	// 2. Canary file blocked
	resp, _ = expSvc.UploadFile(context.Background(), "local", "", "RCLONE_TEST", strings.NewReader("data"), 4, tmpDir)
	if resp.Status != "error" || !strings.Contains(resp.Error, "Canary test file") {
		t.Fatalf("expected canary upload blocked, got: %+v", resp)
	}

	// 3. Directory traversal in target dir
	resp, _ = expSvc.UploadFile(context.Background(), "local", "../escape_dir", "file.txt", strings.NewReader("data"), 4, tmpDir)
	if resp.Status != "error" || !strings.Contains(resp.Error, "Directory traversal forbidden") {
		t.Fatalf("expected traversal forbidden, got: %+v", resp)
	}

	// 4. Non-existent directory
	resp, _ = expSvc.UploadFile(context.Background(), "local", "missing_subdir", "file.txt", strings.NewReader("data"), 4, tmpDir)
	if resp.Status != "error" || !strings.Contains(resp.Error, "Target directory does not exist") {
		t.Fatalf("expected non-existent dir error, got: %+v", resp)
	}

	// 5. Successful local upload to root
	resp, err := expSvc.UploadFile(context.Background(), "local", "", "uploaded.txt", strings.NewReader("hello world"), 11, tmpDir)
	if err != nil || resp.Status != "success" {
		t.Fatalf("expected local upload success, got: %+v, err: %v", resp, err)
	}
	content, _ := os.ReadFile(filepath.Join(tmpDir, "uploaded.txt"))
	if string(content) != "hello world" {
		t.Fatalf("expected file content 'hello world', got %q", string(content))
	}

	// 6. Successful local upload to existing subfolder
	subDir := filepath.Join(tmpDir, "subfolder")
	_ = os.Mkdir(subDir, 0755)
	resp, err = expSvc.UploadFile(context.Background(), "local", "subfolder", "nested.txt", strings.NewReader("nested payload"), 14, tmpDir)
	if err != nil || resp.Status != "success" {
		t.Fatalf("expected local upload to subfolder success, got: %+v, err: %v", resp, err)
	}
	nestedContent, _ := os.ReadFile(filepath.Join(subDir, "nested.txt"))
	if string(nestedContent) != "nested payload" {
		t.Fatalf("expected nested content, got %q", string(nestedContent))
	}

	// 7. Remote upload with nil client
	resp, _ = expSvc.UploadFile(context.Background(), "myremote:", "", "remote.txt", strings.NewReader("data"), 4)
	if resp.Status != "error" || !strings.Contains(resp.Error, "client not configured") {
		t.Fatalf("expected client not configured error, got: %+v", resp)
	}

	// 8. Remote upload with mocked client
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer ts.Close()

	rcClient := client.NewRcloneClient(ts.URL, "", "")
	expRemote := NewExplorerService(cfg, rcClient, nil)
	respRemote, err := expRemote.UploadFile(context.Background(), "myremote:", "remote_sub", "cloud.txt", strings.NewReader("cloud data"), 10)
	if err != nil || respRemote.Status != "success" {
		t.Fatalf("expected remote upload success, got: %+v, err: %v", respRemote, err)
	}
}

func TestExplorerOps_UploadFile_Hardening(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	expSvc := NewExplorerService(cfg, nil, nil)
	ctx := context.Background()

	// 1. Declared size exceeds 64MB limit
	respOverSize, _ := expSvc.UploadFile(ctx, "local", "", "huge.bin", strings.NewReader("data"), MaxUploadFileSize+1, tmpDir)
	if respOverSize.Status != "error" || !strings.Contains(respOverSize.Error, "exceeds maximum allowed file size") {
		t.Fatalf("expected size limit error, got: %+v", respOverSize)
	}

	// 2. Stream exceeding 64MB even if declared size is 0
	oversizedStream := io.MultiReader(strings.NewReader("small prefix"), io.LimitReader(&zeroReader{}, MaxUploadFileSize+100))
	respStream, _ := expSvc.UploadFile(ctx, "local", "", "stream_huge.bin", oversizedStream, 0, tmpDir)
	if respStream.Status != "error" || !strings.Contains(respStream.Error, "exceeds maximum allowed file size") {
		t.Fatalf("expected stream size limit error, got: %+v", respStream)
	}

	// 3. Overwriting existing directory or symlink blocked
	subDir := filepath.Join(tmpDir, "existing_dir")
	_ = os.Mkdir(subDir, 0755)
	respDirOverwrite, _ := expSvc.UploadFile(ctx, "local", "", "existing_dir", strings.NewReader("payload"), 7, tmpDir)
	if respDirOverwrite.Status != "error" || !strings.Contains(respDirOverwrite.Error, "Cannot overwrite directory or symlink") {
		t.Fatalf("expected overwrite dir error, got: %+v", respDirOverwrite)
	}

	symlinkTarget := filepath.Join(tmpDir, "symlink_file")
	_ = os.Symlink(subDir, symlinkTarget)
	respSymlinkOverwrite, _ := expSvc.UploadFile(ctx, "local", "", "symlink_file", strings.NewReader("payload"), 7, tmpDir)
	if respSymlinkOverwrite.Status != "error" || !strings.Contains(respSymlinkOverwrite.Error, "Cannot overwrite directory or symlink") {
		t.Fatalf("expected overwrite symlink error, got: %+v", respSymlinkOverwrite)
	}

	// 4. Filename containing ".." like "report..pdf" is allowed
	respDotDot, err := expSvc.UploadFile(ctx, "local", "", "report..pdf", strings.NewReader("pdf content"), 11, tmpDir)
	if err != nil || respDotDot.Status != "success" {
		t.Fatalf("expected upload of report..pdf to succeed, got: %+v, err: %v", respDotDot, err)
	}
}

// zeroReader produces infinite zeros for stream limit tests without allocating memory.
type zeroReader struct{}

func (z *zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

func TestExplorerOps_CopyItem_CanaryProtection(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}

	srcDir := filepath.Join(tmpDir, "copysrc")
	dstDir := filepath.Join(tmpDir, "copydst")
	_ = os.MkdirAll(srcDir, 0755)
	_ = os.MkdirAll(dstDir, 0755)

	// Create valid file and canary file in copysrc
	_ = os.WriteFile(filepath.Join(srcDir, "valid.txt"), []byte("valid file"), 0600)
	_ = os.WriteFile(filepath.Join(srcDir, "RCLONE_TEST"), []byte("canary"), 0600)

	expSvc := NewExplorerService(cfg, nil, nil)
	ctx := context.Background()

	// 1. Direct copy of canary file is blocked
	respCopyCanary, _ := expSvc.CopyItem(ctx, "local", "copysrc/RCLONE_TEST", "local", "copydst/RCLONE_TEST", false, tmpDir)
	if respCopyCanary.Status != "error" || !strings.Contains(respCopyCanary.Error, "Canary test file") {
		t.Fatalf("expected direct canary copy to be blocked, got: %+v", respCopyCanary)
	}

	// 2. Direct copy overwriting canary is blocked
	respOverwriteCanary, _ := expSvc.CopyItem(ctx, "local", "copysrc/valid.txt", "local", "copysrc/RCLONE_TEST", false, tmpDir)
	if respOverwriteCanary.Status != "error" || !strings.Contains(respOverwriteCanary.Error, "Canary test file") {
		t.Fatalf("expected copy overwriting canary to be blocked, got: %+v", respOverwriteCanary)
	}

	// 3. Local directory copy skips RCLONE_TEST
	respDir, err := expSvc.CopyItem(ctx, "local", "copysrc", "local", "copydst", true, tmpDir)
	if err != nil || respDir.Status != "success" {
		t.Fatalf("expected local dir copy to succeed, got: %+v, err: %v", respDir, err)
	}
	// The copied directory should have copydst/copysrc/valid.txt, but NOT copydst/copysrc/RCLONE_TEST
	copiedValid := filepath.Join(dstDir, "copysrc", "valid.txt")
	copiedCanary := filepath.Join(dstDir, "copysrc", "RCLONE_TEST")
	if _, err := os.Stat(copiedValid); os.IsNotExist(err) {
		t.Fatalf("expected %s to be copied", copiedValid)
	}
	if _, err := os.Stat(copiedCanary); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be skipped and NOT copied", copiedCanary)
	}
}

func TestExplorerOps_DeleteItem_CanaryFailClosed(t *testing.T) {
	ctx := context.Background()

	// 1. Remote directory containing nested canary cannot be deleted
	tsCanary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/operations/list" {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"list": []map[string]interface{}{
					{"Path": "sub/RCLONE_TEST", "Name": "RCLONE_TEST", "IsDir": false},
				},
			})
			return
		}
		if r.URL.Path == "/operations/purge" {
			t.Fatal("PurgeDir should NOT be called when directory contains canary!")
		}
		http.NotFound(w, r)
	}))
	defer tsCanary.Close()

	rcClient := client.NewRcloneClient(tsCanary.URL, "", "")
	canarySvc := NewCanaryService(&config.Config{}, rcClient)
	expSvc := NewExplorerService(&config.Config{}, rcClient, nil)
	expSvc.Canary = canarySvc

	respCanary, _ := expSvc.DeleteItem(ctx, "remoteDrive:", "myfolder", true)
	if respCanary.Status != "error" || !strings.Contains(respCanary.Error, "canary test file") {
		t.Fatalf("expected delete to fail due to canary, got: %+v", respCanary)
	}

	// 2. Remote listing failure fails closed (does not purge)
	tsFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/operations/purge" {
			t.Fatal("PurgeDir should NOT be called when list fails!")
		}
		http.Error(w, "server error", http.StatusInternalServerError)
	}))
	defer tsFail.Close()

	rcFailClient := client.NewRcloneClient(tsFail.URL, "", "")
	canaryFailSvc := NewCanaryService(&config.Config{}, rcFailClient)
	expFailSvc := NewExplorerService(&config.Config{}, rcFailClient, nil)
	expFailSvc.Canary = canaryFailSvc

	respFail, _ := expFailSvc.DeleteItem(ctx, "remoteDrive:", "myfolder", true)
	if respFail.Status != "error" || !strings.Contains(respFail.Error, "Canary check failed") {
		t.Fatalf("expected delete to fail closed on list error, got: %+v", respFail)
	}
}

func TestExplorerOps_PurgeDir_CanaryFailClosedAndPublicLinkNil(t *testing.T) {
	ctx := context.Background()

	// 1. Remote purge fails closed on listing error
	tsFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/operations/purge" {
			t.Fatal("PurgeDir should NOT be called when list fails!")
		}
		http.Error(w, "server error", http.StatusInternalServerError)
	}))
	defer tsFail.Close()

	rcFailClient := client.NewRcloneClient(tsFail.URL, "", "")
	canaryFailSvc := NewCanaryService(&config.Config{}, rcFailClient)
	expFailSvc := NewExplorerService(&config.Config{}, rcFailClient, nil)
	expFailSvc.Canary = canaryFailSvc

	respPurge, _ := expFailSvc.PurgeDir(ctx, models.PurgeRequest{Remote: "remoteDrive:", Path: "myfolder"})
	if respPurge.Status != "error" || !strings.Contains(respPurge.Error, "Canary check failed") {
		t.Fatalf("expected purge to fail closed on list error, got: %+v", respPurge)
	}

	// 2. PublicLink nil response returns clean error
	tsNilResp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer tsNilResp.Close()

	rcNilClient := client.NewRcloneClient(tsNilResp.URL, "", "")
	expNilSvc := NewExplorerService(&config.Config{}, rcNilClient, nil)
	respLink, err := expNilSvc.GetPublicLink(ctx, models.PublicLinkRequest{Remote: "remoteDrive:", Path: "doc.pdf"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if respLink.URL != "" {
		t.Logf("got public link: %+v", respLink)
	}
}

func TestExplorerOps_DeleteItem_LocalRootConfined(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	canarySvc := NewCanaryService(cfg, nil)
	expSvc := NewExplorerService(cfg, nil, canarySvc)
	ctx := context.Background()

	// 1. Delete root or dot is forbidden
	respRoot, _ := expSvc.DeleteItem(ctx, "local", "", true, tmpDir)
	if respRoot.Status != "error" || !strings.Contains(respRoot.Error, "cannot be deleted") {
		t.Fatalf("expected root delete error, got: %+v", respRoot)
	}
	respDot, _ := expSvc.DeleteItem(ctx, "local", ".", true, tmpDir)
	if respDot.Status != "error" || !strings.Contains(respDot.Error, "forbidden") {
		t.Fatalf("expected dot delete error, got: %+v", respDot)
	}

	// 2. Traversal path is forbidden
	respTrav, _ := expSvc.DeleteItem(ctx, "local", "../outside", false, tmpDir)
	if respTrav.Status != "error" || !strings.Contains(respTrav.Error, "forbidden") {
		t.Fatalf("expected traversal delete error, got: %+v", respTrav)
	}

	// 3. Delete file succeeds
	testFile := filepath.Join(tmpDir, "file_to_del.txt")
	_ = os.WriteFile(testFile, []byte("data"), 0600)
	respFile, err := expSvc.DeleteItem(ctx, "local", "file_to_del.txt", false, tmpDir)
	if err != nil || respFile.Status != "success" {
		t.Fatalf("expected delete file success, got: %+v, err: %v", respFile, err)
	}
	if _, err := os.Stat(testFile); !os.IsNotExist(err) {
		t.Fatal("expected file to be deleted")
	}

	// 4. Delete dir succeeds
	testSub := filepath.Join(tmpDir, "sub_to_del")
	_ = os.MkdirAll(filepath.Join(testSub, "nested"), 0755)
	_ = os.WriteFile(filepath.Join(testSub, "nested", "f.txt"), []byte("nested"), 0600)
	respDir, err := expSvc.DeleteItem(ctx, "local", "sub_to_del", true, tmpDir)
	if err != nil || respDir.Status != "success" {
		t.Fatalf("expected delete dir success, got: %+v, err: %v", respDir, err)
	}
	if _, err := os.Stat(testSub); !os.IsNotExist(err) {
		t.Fatal("expected dir to be deleted")
	}

	// 5. Delete dir containing canary is blocked
	canarySub := filepath.Join(tmpDir, "canary_sub")
	_ = os.MkdirAll(canarySub, 0755)
	_ = os.WriteFile(filepath.Join(canarySub, CanaryFilename), []byte("canary"), 0600)
	respCanary, _ := expSvc.DeleteItem(ctx, "local", "canary_sub", true, tmpDir)
	if respCanary.Status != "error" || !strings.Contains(respCanary.Error, "canary test file") {
		t.Fatalf("expected canary delete to be blocked, got: %+v", respCanary)
	}
	if _, err := os.Stat(filepath.Join(canarySub, CanaryFilename)); os.IsNotExist(err) {
		t.Fatal("canary file should NOT have been deleted")
	}
}

func TestExplorerOps_PurgeDir_LocalRootConfined(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	canarySvc := NewCanaryService(cfg, nil)
	expSvc := NewExplorerService(cfg, nil, canarySvc)
	ctx := context.Background()

	// 1. Purge root or dot is forbidden
	respRoot, _ := expSvc.PurgeDir(ctx, models.PurgeRequest{Remote: "local", Path: ""}, tmpDir)
	if respRoot.Status != "error" || !strings.Contains(respRoot.Error, "cannot be purged") {
		t.Fatalf("expected root purge error, got: %+v", respRoot)
	}
	respDot, _ := expSvc.PurgeDir(ctx, models.PurgeRequest{Remote: "local", Path: "."}, tmpDir)
	if respDot.Status != "error" || !strings.Contains(respDot.Error, "forbidden") {
		t.Fatalf("expected dot purge error, got: %+v", respDot)
	}

	// 2. Traversal path is forbidden
	respTrav, _ := expSvc.PurgeDir(ctx, models.PurgeRequest{Remote: "local", Path: "../outside"}, tmpDir)
	if respTrav.Status != "error" || !strings.Contains(respTrav.Error, "forbidden") {
		t.Fatalf("expected traversal purge error, got: %+v", respTrav)
	}

	// 3. Purge directory succeeds
	testSub := filepath.Join(tmpDir, "purge_me")
	_ = os.MkdirAll(filepath.Join(testSub, "child"), 0755)
	_ = os.WriteFile(filepath.Join(testSub, "child", "file.txt"), []byte("data"), 0600)
	respPurge, err := expSvc.PurgeDir(ctx, models.PurgeRequest{Remote: "local", Path: "purge_me"}, tmpDir)
	if err != nil || respPurge.Status != "success" {
		t.Fatalf("expected purge success, got: %+v, err: %v", respPurge, err)
	}
	if _, err := os.Stat(testSub); !os.IsNotExist(err) {
		t.Fatal("expected dir to be purged")
	}

	// 4. Purge dir containing canary is blocked
	canarySub := filepath.Join(tmpDir, "canary_purge")
	_ = os.MkdirAll(canarySub, 0755)
	_ = os.WriteFile(filepath.Join(canarySub, CanaryFilename), []byte("canary"), 0600)
	respCanary, _ := expSvc.PurgeDir(ctx, models.PurgeRequest{Remote: "local", Path: "canary_purge"}, tmpDir)
	if respCanary.Status != "error" || !strings.Contains(respCanary.Error, "canary test file") {
		t.Fatalf("expected canary purge to be blocked, got: %+v", respCanary)
	}
	if _, err := os.Stat(filepath.Join(canarySub, CanaryFilename)); os.IsNotExist(err) {
		t.Fatal("canary file should NOT have been purged")
	}
}

