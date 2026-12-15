package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func TestExplorerMove_Validation(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	expSvc := NewExplorerService(cfg, nil, nil)
	ctx := context.Background()

	// 1. Root directory cannot be moved
	resp, _ := expSvc.MoveItem(ctx, models.MoveRequest{
		SrcRemote: "local",
		SrcPath:   "",
		DstRemote: "local",
		DstPath:   "target",
	}, tmpDir)
	if resp.Status != "error" || resp.Error != "Root directory cannot be moved" {
		t.Fatalf("expected root error, got %+v", resp)
	}

	// 2. Identical paths on local
	resp, _ = expSvc.MoveItem(ctx, models.MoveRequest{
		SrcRemote: "local",
		SrcPath:   "same.txt",
		DstRemote: "local",
		DstPath:   "same.txt",
	}, tmpDir)
	if resp.Status != "error" || resp.Error != "Source and destination paths are identical" {
		t.Fatalf("expected identical paths error, got %+v", resp)
	}

	// 3. Shorthand Remote fallback
	resp, _ = expSvc.MoveItem(ctx, models.MoveRequest{
		Remote:  "gdrive",
		SrcPath: "same.txt",
		DstPath: "same.txt",
	}, tmpDir)
	if resp.Status != "error" || resp.Error != "Source and destination paths are identical" {
		t.Fatalf("expected shorthand identical paths error, got %+v", resp)
	}

	// 4. Source does not exist on local
	resp, _ = expSvc.MoveItem(ctx, models.MoveRequest{
		SrcRemote: "local",
		SrcPath:   "nonexistent.txt",
		DstRemote: "local",
		DstPath:   "dest.txt",
	}, tmpDir)
	if resp.Status != "error" || resp.Error == "" {
		t.Fatalf("expected error for nonexistent source, got %+v", resp)
	}
}

func TestExplorerMove_LocalDirAndTrailingSlash(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{LocalPath: tmpDir}
	expSvc := NewExplorerService(cfg, nil, nil)
	ctx := context.Background()

	// 1. Move local directory
	subDir := filepath.Join(tmpDir, "folder_a")
	_ = os.MkdirAll(subDir, 0755)
	_ = os.WriteFile(filepath.Join(subDir, "file.txt"), []byte("data"), 0644)

	resp, err := expSvc.MoveItem(ctx, models.MoveRequest{
		SrcRemote: "local",
		SrcPath:   "folder_a",
		DstRemote: "local",
		DstPath:   "folder_b",
		IsDir:     true,
	}, tmpDir)
	if err != nil || resp.Status != "success" {
		t.Fatalf("expected directory move success, got: %+v, err: %v", resp, err)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "folder_b", "file.txt")); err != nil {
		t.Fatalf("expected folder_b/file.txt to exist after dir move: %v", err)
	}

	// 2. Move local file into existing directory with trailing slash
	destSub := filepath.Join(tmpDir, "dest_dir")
	_ = os.MkdirAll(destSub, 0755)
	srcFile := filepath.Join(tmpDir, "doc.txt")
	_ = os.WriteFile(srcFile, []byte("hello"), 0644)

	resp, err = expSvc.MoveItem(ctx, models.MoveRequest{
		SrcRemote: "local",
		SrcPath:   "doc.txt",
		DstRemote: "local",
		DstPath:   "dest_dir/",
	}, tmpDir)
	if err != nil || resp.Status != "success" {
		t.Fatalf("expected move with trailing slash to succeed: %+v, err: %v", resp, err)
	}
	if _, err := os.Stat(filepath.Join(destSub, "doc.txt")); err != nil {
		t.Fatalf("expected doc.txt inside dest_dir: %v", err)
	}
}

func TestExplorerMove_Remote(t *testing.T) {
	ctx := context.Background()

	// 1. Client not configured
	expNoClient := NewExplorerService(&config.Config{}, nil, nil)
	resp, _ := expNoClient.MoveItem(ctx, models.MoveRequest{
		SrcRemote: "gdrive",
		SrcPath:   "file.txt",
		DstRemote: "gdrive",
		DstPath:   "dest.txt",
	})
	if resp.Status != "error" || resp.Error != "client not configured" {
		t.Fatalf("expected client not configured, got: %+v", resp)
	}

	// 2. Successful remote file & directory moves
	var calledMoveDir, calledMoveFile bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		if r.URL.Path == "/operations/list" {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"list": []interface{}{}})
			return
		}
		if r.URL.Path == "/operations/movefile" {
			calledMoveFile = true
			_ = json.NewEncoder(w).Encode(map[string]interface{}{})
			return
		}
		if r.URL.Path == "/operations/movedir" {
			calledMoveDir = true
			_ = json.NewEncoder(w).Encode(map[string]interface{}{})
			return
		}
	}))
	defer srv.Close()

	rc := client.NewRcloneClient(srv.URL, "", "")
	expWithClient := NewExplorerService(&config.Config{}, rc, nil)

	// Move remote file
	resp, err := expWithClient.MoveItem(ctx, models.MoveRequest{
		SrcRemote: "gdrive",
		SrcPath:   "path/to/source.txt",
		DstRemote: "gdrive",
		DstPath:   "newpath/target.txt",
	})
	if err != nil || resp.Status != "success" || !calledMoveFile {
		t.Fatalf("expected remote MoveFile success: %+v, err: %v", resp, err)
	}

	// Move remote directory
	resp, err = expWithClient.MoveItem(ctx, models.MoveRequest{
		SrcRemote: "gdrive",
		SrcPath:   "path/dirA",
		DstRemote: "gdrive",
		DstPath:   "path/dirB",
		IsDir:     true,
	})
	if err != nil || resp.Status != "success" || !calledMoveDir {
		t.Fatalf("expected remote MoveDir success: %+v, err: %v", resp, err)
	}
}
