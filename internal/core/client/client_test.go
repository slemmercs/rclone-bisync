package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckHealth(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/core/stats" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"bytes": 1024}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	healthy, latency, err := c.CheckHealth(context.Background(), 1, 10*time.Millisecond)
	if err != nil {
		t.Fatalf("unexpected health check error: %v", err)
	}
	if !healthy {
		t.Fatal("expected healthy to be true")
	}
	if latency <= 0 {
		t.Fatalf("expected positive latency, got %f", latency)
	}
}

func TestTriggerBisync(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sync/bisync" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"jobid": 42}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	jobID, err := c.TriggerBisync(context.Background(), map[string]interface{}{"path1": "local", "path2": "remote:"}, "test-group")
	if err != nil {
		t.Fatalf("unexpected trigger error: %v", err)
	}
	if jobID != 42 {
		t.Fatalf("expected jobID 42, got %d", jobID)
	}
}

func TestListDirectoryWithCanary(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/operations/list" {
			w.WriteHeader(http.StatusOK)
			res := map[string]interface{}{
				"list": []map[string]interface{}{
					{"Name": "file1.txt", "IsDir": false, "Size": 100},
					{"Name": "RCLONE_TEST", "IsDir": false, "Size": 0},
				},
			}
			_ = json.NewEncoder(w).Encode(res)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	listing := c.ListDirectory(context.Background(), "gdrive:", "photos")
	if listing.Error != "" {
		t.Fatalf("unexpected listing error: %s", listing.Error)
	}
	if !listing.HasCanary {
		t.Fatal("expected listing to detect RCLONE_TEST canary")
	}
	if len(listing.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(listing.Items))
	}
}

func TestListRemoteEntries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/operations/list" {
			w.WriteHeader(http.StatusOK)
			res := map[string]interface{}{
				"list": []map[string]interface{}{
					{"Name": "file1.txt", "Path": "photos/file1.txt", "IsDir": false, "ModTime": "2026-11-23T12:00:00Z"},
					{"Name": "subfolder", "Path": "photos/subfolder", "IsDir": true, "ModTime": "2026-11-23T13:00:00Z"},
				},
			}
			_ = json.NewEncoder(w).Encode(res)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	entries, err := c.ListRemoteEntries(context.Background(), "gdrive:", "photos")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if entries[0].Name != "file1.txt" || entries[0].IsDir {
		t.Errorf("unexpected entry[0]: %+v", entries[0])
	}
	if entries[1].Name != "subfolder" || !entries[1].IsDir {
		t.Errorf("unexpected entry[1]: %+v", entries[1])
	}
	if entries[0].ModTime.IsZero() || entries[1].ModTime.IsZero() {
		t.Errorf("expected non-zero modtimes: %+v, %+v", entries[0].ModTime, entries[1].ModTime)
	}
}

func TestRemoteConfigSanitization(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/config/get" {
			w.WriteHeader(http.StatusOK)
			res := map[string]interface{}{
				"type":          "drive",
				"scope":         "drive",
				"client_secret": "LEAKED_SECRET",
				"token":         "LEAKED_TOKEN",
			}
			_ = json.NewEncoder(w).Encode(res)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	cfg := c.GetRemoteConfig(context.Background(), "gdrive:")
	if cfg["type"] != "drive" {
		t.Fatalf("expected type drive, got %v", cfg["type"])
	}
	if _, exists := cfg["client_secret"]; exists {
		t.Fatal("expected client_secret to be stripped by GetRemoteConfig")
	}
	if _, exists := cfg["token"]; exists {
		t.Fatal("expected token to be stripped by GetRemoteConfig")
	}
}

func TestTouchFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/core/command" {
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["command"] == "touch" {
				args, _ := body["arg"].([]interface{})
				if len(args) > 0 {
					target := args[0].(string)
					if strings.Contains(target, "fail.txt") {
						w.WriteHeader(http.StatusOK)
						_, _ = w.Write([]byte(`{"error": true, "result": "permission denied"}`))
						return
					}
					if strings.Contains(target, "server-error.txt") {
						w.WriteHeader(http.StatusInternalServerError)
						_, _ = w.Write([]byte(`Internal Server Error`))
						return
					}
				}
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"error": false, "result": ""}`))
				return
			}
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	ok, err := c.TouchFile(context.Background(), "gdrive", "test.txt")
	if err != nil || !ok {
		t.Fatalf("expected TouchFile to succeed: %v", err)
	}

	// Local path target formatting
	okLocal, err := c.TouchFile(context.Background(), "/tmp/local", "sub/test.txt")
	if err != nil || !okLocal {
		t.Fatalf("expected TouchFile to succeed on local path: %v", err)
	}

	// Command failure path (error: true)
	if _, err := c.TouchFile(context.Background(), "gdrive", "fail.txt"); err == nil {
		t.Fatal("expected error on rclone command error")
	}

	// HTTP error path
	if _, err := c.TouchFile(context.Background(), "gdrive", "server-error.txt"); err == nil {
		t.Fatal("expected error on HTTP 500")
	}

	// Connection failure path
	cBad := NewRcloneClient("http://127.0.0.1:1", "user", "pass")
	if _, err := cBad.TouchFile(context.Background(), "gdrive", "test.txt"); err == nil {
		t.Fatal("expected error on connection failure")
	}
}

func TestDedupe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/core/command" {
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["command"] == "dedupe" {
				args, _ := body["arg"].([]interface{})
				if len(args) >= 3 {
					// Check for OneDrive exclusion
					hasExclude := false
					for _, a := range args {
						if a == "--exclude" {
							hasExclude = true
							break
						}
					}
					target := fmt.Sprintf("%v", args[len(args)-1])
					if strings.Contains(target, "onedrive") && !hasExclude {
						w.WriteHeader(http.StatusOK)
						_, _ = w.Write([]byte(`{"error": true, "result": "missing Personal Vault exclude"}`))
						return
					}
					if strings.Contains(target, "fail") {
						w.WriteHeader(http.StatusOK)
						_, _ = w.Write([]byte(`{"error": true, "result": "dedupe permission denied"}`))
						return
					}
					if strings.Contains(target, "server-error") {
						w.WriteHeader(http.StatusInternalServerError)
						_, _ = w.Write([]byte(`Internal Server Error`))
						return
					}
				}
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"error": false, "result": "2 duplicates removed"}`))
				return
			}
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	out, err := c.Dedupe(context.Background(), "gdrive", "photos", "oldest", true)
	if err != nil || !strings.Contains(out, "2 duplicates removed") {
		t.Fatalf("expected Dedupe to succeed, got output: %q, err: %v", out, err)
	}

	// OneDrive with Personal Vault exclude
	outOneDrive, err := c.Dedupe(context.Background(), "onedrive", "", "oldest", true)
	if err != nil || !strings.Contains(outOneDrive, "2 duplicates removed") {
		t.Fatalf("expected OneDrive Dedupe to succeed: %v", err)
	}

	// Default mode test
	outDefault, err := c.Dedupe(context.Background(), "/tmp/local", "", "", false)
	if err != nil || !strings.Contains(outDefault, "2 duplicates removed") {
		t.Fatalf("expected Dedupe default mode to succeed: %v", err)
	}

	// Command error
	if _, err := c.Dedupe(context.Background(), "gdrive", "fail", "oldest", true); err == nil {
		t.Fatal("expected error on command failure")
	}

	// HTTP error
	if _, err := c.Dedupe(context.Background(), "gdrive", "server-error", "oldest", true); err == nil {
		t.Fatal("expected error on HTTP 500")
	}
}

func TestCopyFileAndDir(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/operations/copyfile":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		case "/sync/copy":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	if ok, err := c.CopyFile(context.Background(), "src:", "a.txt", "dst:", "b.txt"); err != nil || !ok {
		t.Fatalf("expected CopyFile to succeed: %v", err)
	}
	if ok, err := c.CopyDir(context.Background(), "src:", "dst:"); err != nil || !ok {
		t.Fatalf("expected CopyDir to succeed: %v", err)
	}
}

func TestClientMkdir(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/operations/mkdir" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	if ok, err := c.Mkdir(context.Background(), "gdrive:", "folder"); err != nil || !ok {
		t.Fatalf("expected Mkdir to succeed: %v", err)
	}
}

func TestNormalizeFs(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"", ""},
		{"gdrive", "gdrive:"},
		{"gdrive:", "gdrive:"},
		{"onedrive:Documents", "onedrive:Documents"},
		{"onedrive:path/to/folder", "onedrive:path/to/folder"},
		{"/tmp/test/remote", "/tmp/test/remote"},
		{"/tmp/test/remote:", "/tmp/test/remote"},
		{"./local/path", "./local/path"},
		{"~/local/path", "~/local/path"},
		{"  myremote  ", "myremote:"},
		{"C:/Users/name", "C:/Users/name"},
		{"C:\\Users\\name", "C:\\Users\\name"},
	}
	for _, tt := range tests {
		got := NormalizeFs(tt.input)
		if got != tt.expected {
			t.Errorf("NormalizeFs(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}

func TestDeleteFileAndPurgeDir(t *testing.T) {
	var lastFs, lastRemote string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]string
		_ = json.NewDecoder(r.Body).Decode(&req)
		lastFs = req["fs"]
		lastRemote = req["remote"]
		switch r.URL.Path {
		case "/operations/deletefile":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		case "/operations/purge":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")

	// 1. Cloud remote should normalize to "remote:"
	if ok, err := c.DeleteFile(context.Background(), "remote", "a.txt"); err != nil || !ok {
		t.Fatalf("expected DeleteFile to succeed: %v", err)
	}
	if lastFs != "remote:" || lastRemote != "a.txt" {
		t.Fatalf("expected fs='remote:', remote='a.txt', got fs='%s', remote='%s'", lastFs, lastRemote)
	}

	// 2. Local directory path MUST NOT have trailing colon
	if ok, err := c.DeleteFile(context.Background(), "/tmp/sandbox/remote", "a.txt"); err != nil || !ok {
		t.Fatalf("expected DeleteFile with local path to succeed: %v", err)
	}
	if lastFs != "/tmp/sandbox/remote" {
		t.Fatalf("expected fs='/tmp/sandbox/remote' (no trailing colon), got fs='%s'", lastFs)
	}

	if ok, err := c.PurgeDir(context.Background(), "/tmp/sandbox/remote", "folder"); err != nil || !ok {
		t.Fatalf("expected PurgeDir to succeed: %v", err)
	}
	if lastFs != "/tmp/sandbox/remote" {
		t.Fatalf("expected fs='/tmp/sandbox/remote' (no trailing colon), got fs='%s'", lastFs)
	}
}

func TestListRemotesAndAbout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/listremotes":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"remotes": ["gdrive", "onedrive"]}`))
		case "/operations/about":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"total": 1000000, "used": 500000, "free": 500000}`))
		case "/core/stats":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"bytes": 1024, "speed": 100}`))
		case "/operations/fsinfo":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"Features": {"PublicLink": true}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")

	remotes, err := c.ListRemotes(context.Background())
	if err != nil || len(remotes) != 2 {
		t.Fatalf("expected 2 remotes: %v, %v", remotes, err)
	}

	about := c.GetRemoteAbout(context.Background(), "gdrive")
	if about == nil || about["total"] != float64(1000000) {
		t.Fatalf("unexpected about response: %v", about)
	}

	fsinfo := c.GetRemoteFsInfo(context.Background(), "gdrive")
	if fsinfo == nil {
		t.Fatal("expected non-nil fsinfo")
	}

	stats, err := c.GetCoreStats(context.Background())
	if err != nil || len(stats) == 0 {
		t.Fatalf("unexpected stats: %v, %v", stats, err)
	}
}

func TestJobManagement(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/job/stop":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		case "/job/list":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"jobids": [10, 20]}`))
		case "/job/status":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"finished": true, "success": true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	if ok := c.StopJob(context.Background(), 10); !ok {
		t.Fatalf("StopJob failed")
	}

	jobs := c.ListJobs(context.Background())
	if len(jobs) != 2 {
		t.Fatalf("ListJobs failed, got: %v", jobs)
	}

	status, err := c.GetJobStatus(context.Background(), 10)
	if err != nil || status["finished"] != true || status["success"] != true {
		t.Fatalf("GetJobStatus failed: %v, %v", status, err)
	}
}

func TestCheckHealthFailureAndRetries(t *testing.T) {
	// 1. Non-200 status code
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	healthy, _, err := c.CheckHealth(context.Background(), 1, 1*time.Millisecond)
	if healthy || err == nil {
		t.Fatalf("expected unhealthy for 500 status, got healthy=%v, err=%v", healthy, err)
	}

	// 2. Unreachable host
	cBad := NewRcloneClient("http://127.0.0.1:1", "user", "pass")
	h2, _, err2 := cBad.CheckHealth(context.Background(), 1, 1*time.Millisecond)
	if h2 || err2 == nil {
		t.Fatalf("expected error for unreachable host")
	}
}

func TestClientErrorBranches(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("internal server failure"))
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	ctx := context.Background()

	// 1. ListDirectory error
	listing := c.ListDirectory(ctx, "gdrive", "folder")
	if listing.Error == "" {
		t.Fatal("expected listing error on 500 status")
	}

	// 2. ListRemotes error
	if _, err := c.ListRemotes(ctx); err == nil {
		t.Fatal("expected ListRemotes error on 500 status")
	}

	// 3. GetRemoteAbout error
	if about := c.GetRemoteAbout(ctx, "gdrive"); about != nil {
		t.Fatalf("expected nil about on 500 status: %v", about)
	}

	// 4. GetCoreStats error
	if _, err := c.GetCoreStats(ctx); err == nil {
		t.Fatal("expected GetCoreStats error on 500 status")
	}

	// 5. CopyFile, CopyDir, DeleteFile, PurgeDir error paths
	if _, err := c.CopyFile(ctx, "a", "1", "b", "2"); err == nil {
		t.Fatal("expected error on CopyFile 500")
	}
	if _, err := c.CopyDir(ctx, "a", "b"); err == nil {
		t.Fatal("expected error on CopyDir 500")
	}
	if _, err := c.DeleteFile(ctx, "a", "1"); err == nil {
		t.Fatal("expected error on DeleteFile 500")
	}
	if _, err := c.PurgeDir(ctx, "a", "dir"); err == nil {
		t.Fatal("expected error on PurgeDir 500")
	}
	// 6. TriggerBisync error
	if _, err := c.TriggerBisync(ctx, map[string]interface{}{}, "test-group"); err == nil {
		t.Fatal("expected error on TriggerBisync 500")
	}

	// 7. GetRemoteConfig error
	if cfg := c.GetRemoteConfig(ctx, "invalid"); cfg != nil {
		t.Fatal("expected nil GetRemoteConfig on 500")
	}

}

func TestOAuthClient(t *testing.T) {
	// Arrange
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/get":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["name"] == "drive_shared" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{
					"type": "drive",
					"scope": "drive",
					"client_id": "",
					"client_secret": "",
					"token": "{\"access_token\":\"ya29.sample\",\"token_type\":\"Bearer\",\"refresh_token\":\"1//sample\",\"expiry\":\"2026-10-22T20:00:00Z\"}"
				}`))
			} else if req["name"] == "drive_custom" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{
					"type": "drive",
					"scope": "drive",
					"client_id": "custom-id.apps.googleusercontent.com",
					"client_secret": "custom-secret",
					"token": "{\"access_token\":\"ya29.sample2\",\"token_type\":\"Bearer\",\"refresh_token\":\"1//sample2\",\"expiry\":\"2026-10-22T21:00:00Z\"}"
				}`))
			} else if req["name"] == "bad_json_token" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{
					"type": "drive",
					"token": "not-a-valid-json"
				}`))
			} else if req["name"] == "map_token" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{
					"type": "onedrive",
					"token": {"access_token":"token123","refresh_token":"ref123","expiry":"2026-10-23T00:00:00Z"}
				}`))
			} else {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error": "remote not found"}`))
			}
		case "/config/update":
			var req map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["name"] == "drive_custom" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			} else {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error": "cannot update remote"}`))
			}
		case "/config/oauthstatus":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status": "running", "authUrl": "http://127.0.0.1:53682/auth?state=123"}`))
		case "/config/oauthstop":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	ctx := context.Background()

	// Act & Assert 1: GetRemoteAuthConfig for shared client_id remote
	infoShared, err := c.GetRemoteAuthConfig(ctx, "drive_shared:")
	if err != nil {
		t.Fatalf("unexpected error for drive_shared: %v", err)
	}
	if infoShared["type"] != "drive" {
		t.Fatalf("expected type drive, got %v", infoShared["type"])
	}
	if infoShared["client_id"] != "" {
		t.Fatalf("expected empty client_id, got %v", infoShared["client_id"])
	}
	if infoShared["has_client_secret"] != false {
		t.Fatalf("expected has_client_secret=false, got %v", infoShared["has_client_secret"])
	}
	if infoShared["has_token"] != true {
		t.Fatalf("expected has_token=true, got %v", infoShared["has_token"])
	}
	if infoShared["token_expiry"] != "2026-10-22T20:00:00Z" {
		t.Fatalf("expected expiry 2026-10-22T20:00:00Z, got %v", infoShared["token_expiry"])
	}
	// Assert no secret keys leaked
	if _, leaked := infoShared["client_secret"]; leaked {
		t.Fatal("security violation: client_secret leaked in GetRemoteAuthConfig")
	}
	if _, leaked := infoShared["token"]; leaked {
		t.Fatal("security violation: raw token leaked in GetRemoteAuthConfig")
	}

	// Act & Assert 2: GetRemoteAuthConfig for custom credentials remote
	infoCustom, err := c.GetRemoteAuthConfig(ctx, "drive_custom")
	if err != nil {
		t.Fatalf("unexpected error for drive_custom: %v", err)
	}
	if infoCustom["client_id"] != "custom-id.apps.googleusercontent.com" {
		t.Fatalf("unexpected client_id: %v", infoCustom["client_id"])
	}
	if infoCustom["has_client_secret"] != true {
		t.Fatalf("expected has_client_secret=true, got %v", infoCustom["has_client_secret"])
	}

	// Act & Assert 3: bad json token and map token
	infoBad, err := c.GetRemoteAuthConfig(ctx, "bad_json_token")
	if err != nil || infoBad["has_token"] != true {
		t.Fatalf("expected has_token=true for bad_json_token fallback, got: %v, %v", infoBad, err)
	}
	infoMap, err := c.GetRemoteAuthConfig(ctx, "map_token")
	if err != nil || infoMap["has_token"] != true || infoMap["token_expiry"] != "2026-10-23T00:00:00Z" {
		t.Fatalf("expected has_token=true and expiry for map_token, got: %v, %v", infoMap, err)
	}

	// Act & Assert 4: not found remote
	if _, err := c.GetRemoteAuthConfig(ctx, "nonexistent"); err == nil {
		t.Fatal("expected error for nonexistent remote")
	}

	// Act & Assert 5: UpdateRemoteConfig success and error
	if err := c.UpdateRemoteConfig(ctx, "drive_custom", map[string]string{"client_id": "new-id"}); err != nil {
		t.Fatalf("expected UpdateRemoteConfig to succeed: %v", err)
	}
	if err := c.UpdateRemoteConfig(ctx, "unknown_remote", map[string]string{"client_id": "bad"}); err == nil {
		t.Fatal("expected error on UpdateRemoteConfig for unknown_remote")
	}

	// Act & Assert 6: OAuthStatus
	status, authURL, err := c.OAuthStatus(ctx)
	if err != nil {
		t.Fatalf("expected OAuthStatus to succeed: %v", err)
	}
	if status != "running" || authURL != "http://127.0.0.1:53682/auth?state=123" {
		t.Fatalf("unexpected OAuthStatus result: status=%s, authURL=%s", status, authURL)
	}

	// Act & Assert 7: OAuthStop
	if err := c.OAuthStop(ctx); err != nil {
		t.Fatalf("expected OAuthStop to succeed: %v", err)
	}
}

func TestGetProviders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/config/providers" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{
				"providers": [
					{
						"Name": "drive",
						"Description": "Google Drive",
						"Prefix": "drive",
						"Hide": false,
						"Options": [
							{
								"Name": "client_id",
								"Help": "OAuth Client Id",
								"Type": "string",
								"Required": false
							}
						]
					},
					{
						"Name": "onedrive",
						"Description": "Microsoft OneDrive",
						"Prefix": "onedrive",
						"Hide": false,
						"Options": []
					}
				]
			}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	providers, err := c.GetProviders(context.Background())
	if err != nil {
		t.Fatalf("unexpected error fetching providers: %v", err)
	}

	if len(providers) != 2 {
		t.Fatalf("expected 2 providers, got %d", len(providers))
	}
	if providers[0].Name != "drive" || providers[0].Description != "Google Drive" {
		t.Fatalf("unexpected provider[0]: %+v", providers[0])
	}
	if len(providers[0].Options) != 1 || providers[0].Options[0].Name != "client_id" {
		t.Fatalf("unexpected options in provider[0]: %+v", providers[0].Options)
	}

	// Test error status code
	errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error": "providers failed"}`))
	}))
	defer errServer.Close()

	cErr := NewRcloneClient(errServer.URL, "user", "pass")
	if _, err := cErr.GetProviders(context.Background()); err == nil {
		t.Fatal("expected error on HTTP 500, got nil")
	}

	// Test malformed JSON
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`invalid-json`))
	}))
	defer badServer.Close()

	cBad := NewRcloneClient(badServer.URL, "user", "pass")
	if _, err := cBad.GetProviders(context.Background()); err == nil {
		t.Fatal("expected error on invalid JSON, got nil")
	}
}

func TestRemoteCRUD(t *testing.T) {
	var createdPayload map[string]interface{}
	var deletedPayload map[string]interface{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/create":
			_ = json.NewDecoder(r.Body).Decode(&createdPayload)
			if name, ok := createdPayload["name"].(string); ok && name == "fail_create" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error": "failed to create"}`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		case "/config/delete":
			_ = json.NewDecoder(r.Body).Decode(&deletedPayload)
			if name, ok := deletedPayload["name"].(string); ok && name == "fail_delete" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error": "failed to delete"}`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	ctx := context.Background()

	// 1. Validation tests
	if err := c.CreateRemote(ctx, "", "drive", nil, nil); err == nil {
		t.Fatal("expected error creating remote with empty name")
	}
	if err := c.CreateRemote(ctx, "test:", "", nil, nil); err == nil {
		t.Fatal("expected error creating remote with empty type")
	}
	if err := c.DeleteRemote(ctx, ""); err == nil {
		t.Fatal("expected error deleting remote with empty name")
	}

	// 2. Successful CreateRemote
	params := map[string]interface{}{"scope": "drive", "client_id": "cid123"}
	opt := map[string]interface{}{"nonInteractive": true}
	if err := c.CreateRemote(ctx, "my-gdrive:", "drive", params, opt); err != nil {
		t.Fatalf("unexpected error creating remote: %v", err)
	}
	if createdPayload["name"] != "my-gdrive" || createdPayload["type"] != "drive" {
		t.Fatalf("unexpected create payload: %+v", createdPayload)
	}

	// 3. Failed CreateRemote
	if err := c.CreateRemote(ctx, "fail_create", "drive", nil, nil); err == nil {
		t.Fatal("expected error on failed CreateRemote")
	}

	// 4. Successful DeleteRemote
	if err := c.DeleteRemote(ctx, "my-gdrive:"); err != nil {
		t.Fatalf("unexpected error deleting remote: %v", err)
	}
	if deletedPayload["name"] != "my-gdrive" {
		t.Fatalf("unexpected delete payload: %+v", deletedPayload)
	}

	// 5. Failed DeleteRemote
	if err := c.DeleteRemote(ctx, "fail_delete"); err == nil {
		t.Fatal("expected error on failed DeleteRemote")
	}
}

func TestPostWithRetry429And503(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts <= 2 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error": "rate limit exceeded"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"success": true}`))
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	c.BaseDelay = 5 * time.Millisecond
	c.MaxRetries = 3

	resp, body, err := c.post(context.Background(), "/test-retry", nil, 5*time.Second)
	if err != nil {
		t.Fatalf("unexpected error after retries: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK after retries, got %d", resp.StatusCode)
	}
	if string(body) != `{"success": true}` {
		t.Fatalf("unexpected body: %s", string(body))
	}
	if attempts != 3 {
		t.Fatalf("expected exactly 3 attempts, got %d", attempts)
	}

	// Test retry exhaustion returns status code
	exhaustServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error": "rate limit permanent"}`))
	}))
	defer exhaustServer.Close()

	cExhaust := NewRcloneClient(exhaustServer.URL, "user", "pass")
	cExhaust.BaseDelay = 2 * time.Millisecond
	cExhaust.MaxRetries = 2

	respExhaust, bodyExhaust, err := cExhaust.post(context.Background(), "/test-exhaust", nil, 5*time.Second)
	if err != nil {
		t.Fatalf("unexpected transport error: %v", err)
	}
	if respExhaust.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests, got %d", respExhaust.StatusCode)
	}
	if string(bodyExhaust) != `{"error": "rate limit permanent"}` {
		t.Fatalf("unexpected body: %s", string(bodyExhaust))
	}

	// Test context cancellation during backoff
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	_, _, err = c.post(cancelCtx, "/test-cancelled", nil, 5*time.Second)
	if err == nil {
		t.Fatal("expected error on cancelled context, got nil")
	}

	// Test mutating call (Idempotent: false) does NOT retry on 503 or 429
	mutatingAttempts := 0
	mutatingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mutatingAttempts++
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error": "temporarily unavailable"}`))
	}))
	defer mutatingServer.Close()

	cMutating := NewRcloneClient(mutatingServer.URL, "user", "pass")
	cMutating.BaseDelay = 2 * time.Millisecond
	cMutating.MaxRetries = 3

	nonIdempotentPolicy := CallPolicy{
		Idempotent: false,
		Timeout:    2 * time.Second,
		UseGrace:   false,
	}
	respMutating, _, errMutating := cMutating.postWithPolicy(context.Background(), "/test-mutating", nil, nonIdempotentPolicy)
	if errMutating != nil {
		t.Fatalf("unexpected transport error: %v", errMutating)
	}
	if respMutating.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 Service Unavailable, got %d", respMutating.StatusCode)
	}
	if mutatingAttempts != 1 {
		t.Fatalf("expected exactly 1 attempt for mutating request, got %d", mutatingAttempts)
	}

	// Test default and explicit MaxBody response bounding
	largePayload := strings.Repeat("A", 1000)
	bodyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(largePayload))
	}))
	defer bodyServer.Close()

	cBody := NewRcloneClient(bodyServer.URL, "user", "pass")
	boundedPolicy := CallPolicy{
		Idempotent: true,
		Timeout:    2 * time.Second,
		MaxBody:    100,
	}
	_, boundedBytes, errBounded := cBody.postWithPolicy(context.Background(), "/test-body", nil, boundedPolicy)
	if errBounded != nil {
		t.Fatalf("unexpected error reading bounded body: %v", errBounded)
	}
	if len(boundedBytes) != 100 {
		t.Fatalf("expected bounded bytes length 100, got %d", len(boundedBytes))
	}
}

func TestWaitForHealthyAndReconnectGrace(t *testing.T) {
	var isHealthy atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isHealthy.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"bytes": 500}`))
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	c.BaseDelay = 5 * time.Millisecond
	c.SetReconnectGracePeriod(150 * time.Millisecond)

	if c.ReconnectGracePeriod != 150*time.Millisecond {
		t.Fatalf("expected 150ms reconnect grace period, got %v", c.ReconnectGracePeriod)
	}

	// 1. WaitForHealthy times out if never healthy
	timeoutCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	ok, err := c.WaitForHealthy(timeoutCtx, 50*time.Millisecond)
	if ok || err == nil {
		t.Fatal("expected WaitForHealthy to fail when server is unhealthy")
	}

	// 2. WaitForHealthy recovers when server becomes healthy
	go func() {
		time.Sleep(30 * time.Millisecond)
		isHealthy.Store(true)
	}()

	ok, err = c.WaitForHealthy(context.Background(), 500*time.Millisecond)
	if !ok || err != nil {
		t.Fatalf("expected WaitForHealthy to succeed after server recovered, got %v, err: %v", ok, err)
	}
}

func TestQuit(t *testing.T) {
	quitReceived := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/core/quit" {
			quitReceived = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	if err := c.Quit(context.Background()); err != nil {
		t.Fatalf("expected Quit to succeed: %v", err)
	}
	if !quitReceived {
		t.Fatal("expected server to receive /core/quit")
	}

	// Test Quit treating connection drop/reset as success
	dropServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/core/quit" {
			// Hijack the connection and close it immediately to simulate rclone process death
			hj, ok := w.(http.Hijacker)
			if ok {
				conn, _, _ := hj.Hijack()
				if conn != nil {
					_ = conn.Close()
					return
				}
			}
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer dropServer.Close()

	cDrop := NewRcloneClient(dropServer.URL, "user", "pass")
	if err := cDrop.Quit(context.Background()); err != nil {
		t.Fatalf("expected Quit with connection drop to succeed, got error: %v", err)
	}
}

func TestUnlockConfig(t *testing.T) {
	unlocked := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/config/unlock" {
			unlocked = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	if err := c.UnlockConfig(context.Background(), "pass123"); err != nil {
		t.Fatalf("expected UnlockConfig to succeed: %v", err)
	}
	if !unlocked {
		t.Fatal("expected server to receive /config/unlock")
	}
}

func TestGetPID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/core/pid" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"pid": 12345}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")
	pid, err := c.GetPID(context.Background())
	if err != nil {
		t.Fatalf("expected GetPID to succeed: %v", err)
	}
	if pid != 12345 {
		t.Fatalf("expected PID 12345, got %d", pid)
	}
}
func TestGetMainOptions(t *testing.T) {
	// Arrange
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/options/get" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{
				"main": {
					"Checkers": 16,
					"Transfers": 8,
					"TPSLimit": 12.5,
					"TPSLimitBurst": 25
				}
			}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")

	// Act
	opts, err := c.GetMainOptions(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("unexpected error from GetMainOptions: %v", err)
	}
	if opts.GetCheckers(0) != 16 {
		t.Errorf("expected Checkers 16, got %d", opts.GetCheckers(0))
	}
	if opts.GetTransfers(0) != 8 {
		t.Errorf("expected Transfers 8, got %d", opts.GetTransfers(0))
	}
	if opts.GetTPSLimit(0) != 12.5 {
		t.Errorf("expected TPSLimit 12.5, got %f", opts.GetTPSLimit(0))
	}
	if opts.GetTPSLimitBurst(0) != 25 {
		t.Errorf("expected TPSLimitBurst 25, got %d", opts.GetTPSLimitBurst(0))
	}
}

func TestGetMainOptions_EmptyAndErrors(t *testing.T) {
	// 1. Empty main section
	serverEmpty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"main": {}}`))
	}))
	defer serverEmpty.Close()

	cEmpty := NewRcloneClient(serverEmpty.URL, "user", "pass")
	opts, err := cEmpty.GetMainOptions(context.Background())
	if err != nil {
		t.Fatalf("unexpected error for empty main: %v", err)
	}
	if opts.GetCheckers(4) != 4 {
		t.Errorf("expected default Checkers fallback 4, got %d", opts.GetCheckers(4))
	}

	// 2. Malformed JSON
	serverBadJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{invalid-json`))
	}))
	defer serverBadJSON.Close()

	cBadJSON := NewRcloneClient(serverBadJSON.URL, "user", "pass")
	if _, err := cBadJSON.GetMainOptions(context.Background()); err == nil {
		t.Fatal("expected error for malformed json")
	}

	// 3. Server HTTP 500 error
	serverError := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`internal server error`))
	}))
	defer serverError.Close()

	cError := NewRcloneClient(serverError.URL, "user", "pass")
	if _, err := cError.GetMainOptions(context.Background()); err == nil {
		t.Fatal("expected error on HTTP 500")
	}
}

func TestSetMainOptions(t *testing.T) {
	var receivedBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/options/set" {
			_ = json.NewDecoder(r.Body).Decode(&receivedBody)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")

	// Act with zero TPSLimit (unlimited) and custom Checkers
	opts := &MainOptions{
		Checkers: IntPtr(8),
		TPSLimit: Float64Ptr(0.0), // Explicit zero must not be omitted!
	}
	err := c.SetMainOptions(context.Background(), opts)
	if err != nil {
		t.Fatalf("unexpected SetMainOptions error: %v", err)
	}

	mainMap, ok := receivedBody["main"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected 'main' section in payload, got %v", receivedBody)
	}
	if checkers, ok := mainMap["Checkers"].(float64); !ok || int(checkers) != 8 {
		t.Errorf("expected Checkers: 8, got %v", mainMap["Checkers"])
	}
	if tpsLimit, ok := mainMap["TPSLimit"].(float64); !ok || tpsLimit != 0 {
		t.Errorf("expected TPSLimit: 0, got %v", mainMap["TPSLimit"])
	}
	// Transfers was nil and should be omitted
	if _, exists := mainMap["Transfers"]; exists {
		t.Errorf("expected Transfers to be omitted when nil, got %v", mainMap["Transfers"])
	}

	// Nil opts error
	if err := c.SetMainOptions(context.Background(), nil); err == nil {
		t.Fatal("expected error when opts is nil")
	}

	// Server error
	serverError := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`failed to update options`))
	}))
	defer serverError.Close()

	cErr := NewRcloneClient(serverError.URL, "user", "pass")
	if err := cErr.SetMainOptions(context.Background(), opts); err == nil {
		t.Fatal("expected error on HTTP 500 from SetMainOptions")
	}
}

func TestSetOptions(t *testing.T) {
	var receivedBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/options/set" {
			_ = json.NewDecoder(r.Body).Decode(&receivedBody)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")

	// Empty map should be a no-op
	if err := c.SetOptions(context.Background(), nil); err != nil {
		t.Fatalf("expected nil options to be no-op: %v", err)
	}
	if err := c.SetOptions(context.Background(), map[string]interface{}{}); err != nil {
		t.Fatalf("expected empty options to be no-op: %v", err)
	}

	// Arbitrary options
	err := c.SetOptions(context.Background(), map[string]interface{}{
		"main": map[string]interface{}{"Checkers": 4},
	})
	if err != nil {
		t.Fatalf("unexpected SetOptions error: %v", err)
	}
	if receivedBody["main"] == nil {
		t.Fatal("expected main section in received body")
	}

	// Server error
	serverError := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`failed`))
	}))
	defer serverError.Close()

	cErr := NewRcloneClient(serverError.URL, "user", "pass")
	if err := cErr.SetOptions(context.Background(), map[string]interface{}{"main": 1}); err == nil {
		t.Fatal("expected error on HTTP 500 from SetOptions")
	}
}

func TestMainOptions_GettersAndPointers(t *testing.T) {
	var nilOpts *MainOptions
	if nilOpts.GetCheckers(10) != 10 {
		t.Errorf("expected default 10 for nilOpts")
	}
	if nilOpts.GetTransfers(4) != 4 {
		t.Errorf("expected default 4 for nilOpts")
	}
	if nilOpts.GetTPSLimit(5.0) != 5.0 {
		t.Errorf("expected default 5.0 for nilOpts")
	}
	if nilOpts.GetTPSLimitBurst(1) != 1 {
		t.Errorf("expected default 1 for nilOpts")
	}

	populated := &MainOptions{
		Checkers:      IntPtr(12),
		Transfers:     IntPtr(6),
		TPSLimit:      Float64Ptr(8.5),
		TPSLimitBurst: IntPtr(15),
	}
	if populated.GetCheckers(1) != 12 {
		t.Errorf("expected 12, got %d", populated.GetCheckers(1))
	}
	if populated.GetTransfers(1) != 6 {
		t.Errorf("expected 6, got %d", populated.GetTransfers(1))
	}
	if populated.GetTPSLimit(1) != 8.5 {
		t.Errorf("expected 8.5, got %f", populated.GetTPSLimit(1))
	}
	if populated.GetTPSLimitBurst(1) != 15 {
		t.Errorf("expected 15, got %d", populated.GetTPSLimitBurst(1))
	}
}

func TestObscure(t *testing.T) {
	t.Run("empty string returns empty", func(t *testing.T) {
		c := NewRcloneClient("http://localhost:5572", "user", "pass")
		obs, err := c.Obscure(context.Background(), "")
		if err != nil {
			t.Fatalf("unexpected error for empty string: %v", err)
		}
		if obs != "" {
			t.Fatalf("expected empty result, got %q", obs)
		}
	})

	t.Run("successful obscuring", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/core/obscure" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			var req map[string]string
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if req["clear"] == "my-secret-password" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"obscured": "K2_kE1jI6V_nC-d1b8qGmA"}`))
				return
			}
			w.WriteHeader(http.StatusBadRequest)
		}))
		defer server.Close()

		c := NewRcloneClient(server.URL, "user", "pass")
		obs, err := c.Obscure(context.Background(), "my-secret-password")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if obs != "K2_kE1jI6V_nC-d1b8qGmA" {
			t.Fatalf("expected obscured string, got %q", obs)
		}
	})

	t.Run("server error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("internal error"))
		}))
		defer server.Close()

		c := NewRcloneClient(server.URL, "user", "pass")
		_, err := c.Obscure(context.Background(), "secret")
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestExtractRCError_SecretSafety(t *testing.T) {
	// Simulated response where rclone reflects request input including passwords
	rawBody := []byte(`{
		"error": "failed to unlock configuration with provided password",
		"input": {
			"configPassword": "super_secret_password_123",
			"clear": "my_clear_pass"
		}
	}`)

	rcErr := ExtractRCError("config/unlock", http.StatusUnauthorized, rawBody)
	if rcErr == nil {
		t.Fatal("expected non-nil RCError")
	}

	errStr := rcErr.Error()
	if strings.Contains(errStr, "super_secret_password_123") {
		t.Errorf("expected secret password to NOT be present in error, got: %s", errStr)
	}
	if strings.Contains(errStr, "my_clear_pass") {
		t.Errorf("expected clear pass to NOT be present in error, got: %s", errStr)
	}
	if !strings.Contains(errStr, "failed to unlock configuration") {
		t.Errorf("expected clean error message to be preserved, got: %s", errStr)
	}
}

func TestPostWithPolicy_NonIdempotentAndGrace(t *testing.T) {
	t.Run("non-idempotent mutating calls do not retry network failure", func(t *testing.T) {
		var callCount atomic.Int32
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount.Add(1)
			// Hijack connection to simulate abrupt connection drop
			hj, ok := w.(http.Hijacker)
			if ok {
				conn, _, _ := hj.Hijack()
				_ = conn.Close()
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer ts.Close()

		c := NewRcloneClient(ts.URL, "user", "pass")
		c.MaxRetries = 3
		c.BaseDelay = 5 * time.Millisecond

		policy := CallPolicy{
			Idempotent: false,
			Timeout:    1 * time.Second,
			UseGrace:   false,
		}
		_, _, err := c.postWithPolicy(context.Background(), "sync/bisync", map[string]interface{}{"path1": "a"}, policy)
		if err == nil {
			t.Fatal("expected error from dropped connection")
		}
		if got := callCount.Load(); got != 1 {
			t.Fatalf("expected exactly 1 attempt for non-idempotent call, got %d", got)
		}
	})

	t.Run("grace period loop monotonic backoff advances attempts", func(t *testing.T) {
		var simulatedAttempts atomic.Int32
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			simulatedAttempts.Add(1)
			hj, ok := w.(http.Hijacker)
			if ok {
				conn, _, _ := hj.Hijack()
				_ = conn.Close()
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer ts.Close()

		c := NewRcloneClient(ts.URL, "user", "pass")
		c.MaxRetries = 0 // 1 initial attempt configured
		c.BaseDelay = 5 * time.Millisecond
		c.SetReconnectGracePeriod(50 * time.Millisecond)

		policy := CallPolicy{
			Idempotent: true,
			Timeout:    1 * time.Second,
			UseGrace:   true,
		}
		_, _, err := c.postWithPolicy(context.Background(), "operations/about", nil, policy)
		if err == nil {
			t.Fatal("expected error when server consistently drops connection")
		}
		if got := simulatedAttempts.Load(); got <= 1 {
			t.Fatalf("expected multiple grace period retry attempts, got %d", got)
		}
	})
}

func TestValidateDestructivePath(t *testing.T) {
	cases := []struct {
		fs     string
		remote string
		valid  bool
	}{
		{"gdrive:", "folder/sub", true},
		{"gdrive:", "", false},
		{"gdrive:", ".", false},
		{"gdrive:", "folder/../escape", false},
		{"gdrive:", "folder/../../etc/passwd", false},
		{"-injected-flag", "valid/path", false},
		{"", "valid/path", false},
		{"   ", "valid/path", false},
	}

	for _, c := range cases {
		err := ValidateDestructivePath(c.fs, c.remote)
		if c.valid && err != nil {
			t.Errorf("expected valid path for fs=%q, remote=%q, got error: %v", c.fs, c.remote, err)
		} else if !c.valid && err == nil {
			t.Errorf("expected invalid path for fs=%q, remote=%q, got nil error", c.fs, c.remote)
		}
	}
}

func TestDestructiveOperations_ValidationAndRCError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error": "not found on server"}`))
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "user", "pass")

	// 1. DeleteFile path traversal rejection
	if _, err := c.DeleteFile(context.Background(), "gdrive:", "../escape.txt"); err == nil {
		t.Fatal("expected DeleteFile to reject path traversal")
	}

	// 2. PurgeDir root wipe rejection
	if _, err := c.PurgeDir(context.Background(), "gdrive:", ""); err == nil {
		t.Fatal("expected PurgeDir to reject empty/root remote")
	}

	// 3. DeleteFile non-200 returns *RCError
	_, err := c.DeleteFile(context.Background(), "gdrive:", "missing.txt")
	if err == nil {
		t.Fatal("expected error on 404")
	}
	var rcErr *RCError
	if !errors.As(err, &rcErr) {
		t.Fatalf("expected *RCError from DeleteFile, got %T: %v", err, err)
	}
	if rcErr.Status != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", rcErr.Status)
	}

	// 4. PurgeDir non-200 returns *RCError
	_, err = c.PurgeDir(context.Background(), "gdrive:", "missing_dir")
	if err == nil {
		t.Fatal("expected error on 404")
	}
	if !errors.As(err, &rcErr) {
		t.Fatalf("expected *RCError from PurgeDir, got %T: %v", err, err)
	}
}

func TestStopJob_NonIdempotentPolicy(t *testing.T) {
	var callCount atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount.Add(1)
		hj, ok := w.(http.Hijacker)
		if ok {
			conn, _, _ := hj.Hijack()
			_ = conn.Close()
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	c := NewRcloneClient(ts.URL, "user", "pass")
	c.MaxRetries = 3
	c.BaseDelay = 5 * time.Millisecond

	// StopJob should not retry when connection is dropped
	ok := c.StopJob(context.Background(), 999)
	if ok {
		t.Fatal("expected StopJob to return false on connection error")
	}
	if got := callCount.Load(); got != 1 {
		t.Fatalf("expected exactly 1 attempt for non-idempotent StopJob, got %d", got)
	}
}

func TestClient_StringAndGoString(t *testing.T) {
	var nilClient *RcloneClient
	if nilClient.String() != "<nil>" {
		t.Errorf("expected <nil>, got %s", nilClient.String())
	}

	cUserPass := NewRcloneClient("http://127.0.0.1:5572", "admin", "secret")
	expected := "RcloneClient(admin:********@http://127.0.0.1:5572)"
	if cUserPass.String() != expected {
		t.Errorf("expected %q, got %q", expected, cUserPass.String())
	}
	if cUserPass.GoString() != expected {
		t.Errorf("expected GoString %q, got %q", expected, cUserPass.GoString())
	}

	cNoPass := NewRcloneClient("http://127.0.0.1:5572", "admin", "")
	if cNoPass.String() != "RcloneClient(admin@http://127.0.0.1:5572)" {
		t.Errorf("expected admin without pass, got %s", cNoPass.String())
	}

	cNoAuth := NewRcloneClient("http://127.0.0.1:5572", "", "")
	if cNoAuth.String() != "RcloneClient(http://127.0.0.1:5572)" {
		t.Errorf("expected no auth client string, got %s", cNoAuth.String())
	}
}

func TestClient_ValidateCredentials(t *testing.T) {
	var nilClient *RcloneClient
	if err := nilClient.ValidateCredentials(context.Background()); err == nil {
		t.Fatal("expected error on nil client")
	}

	// 1. Unauthorized 401
	sAuthFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer sAuthFail.Close()

	cFail := NewRcloneClient(sAuthFail.URL, "user", "badpass")
	if err := cFail.ValidateCredentials(context.Background()); err == nil || !strings.Contains(err.Error(), "invalid daemon credentials") {
		t.Fatalf("expected invalid daemon credentials error, got %v", err)
	}

	// 2. 500 error
	sErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error": "internal failure"}`))
	}))
	defer sErr.Close()

	cErr := NewRcloneClient(sErr.URL, "user", "pass")
	if err := cErr.ValidateCredentials(context.Background()); err == nil {
		t.Fatal("expected error on 500")
	}

	// 3. Network dial error
	cBadConn := NewRcloneClient("http://127.0.0.1:1", "user", "pass")
	if err := cBadConn.ValidateCredentials(context.Background()); err == nil || !strings.Contains(err.Error(), "daemon connection failed") {
		t.Fatalf("expected connection failed error, got %v", err)
	}

	// 4. Success 200
	sOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"bytes": 100}`))
	}))
	defer sOK.Close()

	cOK := NewRcloneClient(sOK.URL, "user", "pass")
	if err := cOK.ValidateCredentials(context.Background()); err != nil {
		t.Fatalf("unexpected error on valid credentials: %v", err)
	}
}

func TestClient_SleepNowAndGracePeriod(t *testing.T) {
	c := NewRcloneClient("http://127.0.0.1:5572", "user", "pass")

	// Test now() default and custom
	n1 := c.now()
	if n1.IsZero() {
		t.Fatal("expected non-zero time")
	}
	fixedTime := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	c.nowFn = func() time.Time { return fixedTime }
	if c.now() != fixedTime {
		t.Errorf("expected fixed time, got %v", c.now())
	}

	// Test sleep() with custom func
	customSlept := false
	c.sleepFn = func(ctx context.Context, d time.Duration) error {
		customSlept = true
		return nil
	}
	if err := c.sleep(context.Background(), time.Millisecond); err != nil || !customSlept {
		t.Fatalf("custom sleepFn failed, err: %v", err)
	}

	// Test sleep() default path with cancel
	c.sleepFn = nil
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.sleep(cancelCtx, 50*time.Millisecond); err == nil {
		t.Fatal("expected error on cancelled context")
	}

	// Test sleep() default path normal
	if err := c.sleep(context.Background(), time.Millisecond); err != nil {
		t.Fatalf("sleep failed: %v", err)
	}

	// Test getReconnectGracePeriod
	c.SetReconnectGracePeriod(75 * time.Millisecond)
	if got := c.getReconnectGracePeriod(); got != 75*time.Millisecond {
		t.Errorf("expected 75ms grace period, got %v", got)
	}
}
