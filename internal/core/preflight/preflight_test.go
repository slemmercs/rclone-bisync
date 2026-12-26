package preflight

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/core/classifier"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
)

type fakeProbeClient struct {
	aboutErr error
	listErr  string
}

func (f *fakeProbeClient) GetRemoteAboutWithError(_ context.Context, _ string) (map[string]interface{}, error) {
	if f.aboutErr != nil {
		return nil, f.aboutErr
	}
	return map[string]interface{}{"free": 1000}, nil
}

func (f *fakeProbeClient) ListDirectory(_ context.Context, _, _ string) client.DirectoryListing {
	if f.listErr != "" {
		return client.DirectoryListing{Error: f.listErr}
	}
	return client.DirectoryListing{}
}

func TestCheckFreeDiskSpace(t *testing.T) {
	const gb = uint64(1024 * 1024 * 1024)
	dir := t.TempDir()

	// Disabled when threshold <= 0
	if res := CheckFreeDiskSpace(dir, 0, nil); !res.OK {
		t.Fatalf("expected OK when disabled, got %+v", res)
	}
	if res := CheckFreeDiskSpace(dir, -1, nil); !res.OK {
		t.Fatalf("expected OK for negative threshold, got %+v", res)
	}

	// Pass when available >= required
	res := CheckFreeDiskSpace(dir, 2.0, func(_ string) (uint64, error) {
		return 5 * gb, nil
	})
	if !res.OK || res.AvailableBytes != 5*gb || res.RequiredBytes != 2*gb {
		t.Fatalf("unexpected pass result: %+v", res)
	}

	// Fail when available < required
	res = CheckFreeDiskSpace(dir, 10.0, func(_ string) (uint64, error) {
		return 2 * gb, nil
	})
	if res.OK || res.Err == nil || !strings.Contains(res.Message, "insufficient disk space") {
		t.Fatalf("expected low-disk error, got %+v", res)
	}

	// Walk up missing nested directories to an existing parent
	var probedPath string
	nested := filepath.Join(dir, "missing", "sub")
	res = CheckFreeDiskSpace(nested, 1.0, func(p string) (uint64, error) {
		probedPath = p
		return 2 * gb, nil
	})
	if !res.OK || probedPath != dir {
		t.Fatalf("expected walk-up to %q, got %q (%+v)", dir, probedPath, res)
	}

	// Statfs error propagates cleanly
	res = CheckFreeDiskSpace(dir, 1.0, func(_ string) (uint64, error) {
		return 0, errors.New("permission denied")
	})
	if res.OK || res.Err == nil {
		t.Fatalf("expected error on statfs failure, got %+v", res)
	}

	// DefaultStatfs succeeds on temp dir
	if avail, err := DefaultStatfs(dir); err != nil || avail == 0 {
		t.Fatalf("expected real statfs success on temp dir, got avail=%d err=%v", avail, err)
	}
}

func TestExtractRemoteName(t *testing.T) {
	cases := map[string]string{
		"":              "",
		"/local/path":   "",
		"./relative":    "",
		"../parent":     "",
		"no-colon-path": "",
		"gdrive:":       "gdrive",
		"gdrive:docs":   "gdrive",
		"my_remote:a/b": "my_remote",
	}
	for input, want := range cases {
		if got := ExtractRemoteName(input); got != want {
			t.Errorf("ExtractRemoteName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestProbeRemoteHealth(t *testing.T) {
	ctx := context.Background()

	// Skip empty/local paths
	if res := ProbeRemoteHealth(ctx, "/tmp/local", nil, 0); !res.OK || !res.Skipped {
		t.Fatalf("expected skipped OK for local path, got %+v", res)
	}

	// Missing client fails cleanly
	if res := ProbeRemoteHealth(ctx, "gdrive:docs", nil, 0); res.OK || res.Err == nil {
		t.Fatalf("expected error when probe client is nil, got %+v", res)
	}

	// Pass via operations/about
	res := ProbeRemoteHealth(ctx, "gdrive:docs", &fakeProbeClient{}, 0)
	if !res.OK || res.Remote != "gdrive" {
		t.Fatalf("expected pass via about, got %+v", res)
	}

	// Pass via operations/list fallback when about is unsupported
	res = ProbeRemoteHealth(ctx, "s3:bucket", &fakeProbeClient{aboutErr: errors.New("about not supported")}, 0)
	if !res.OK || res.Remote != "s3" {
		t.Fatalf("expected pass via list fallback, got %+v", res)
	}

	// Fast-fail on expired OAuth token
	res = ProbeRemoteHealth(ctx, "gdrive:docs", &fakeProbeClient{aboutErr: errors.New("invalid_grant: token expired")}, 0)
	if res.OK || res.Category != classifier.CategoryPermission || !strings.Contains(res.Guidance, "reconnect in Storage Remotes") {
		t.Fatalf("expected expired OAuth guidance, got %+v", res)
	}

	// Fallback classifies network timeout
	res = ProbeRemoteHealth(ctx, "onedrive:files", &fakeProbeClient{aboutErr: errors.New("unsupported"), listErr: "dial tcp: i/o timeout"}, 0)
	if res.OK || res.Category != classifier.CategoryNetwork || !strings.Contains(res.Guidance, "unreachable") {
		t.Fatalf("expected network guidance, got %+v", res)
	}

	// Rate limit classification
	res = ProbeRemoteHealth(ctx, "gdrive:docs", &fakeProbeClient{aboutErr: errors.New("unsupported"), listErr: "HTTP 429 Too Many Requests"}, 0)
	if res.OK || res.Category != classifier.CategoryRateLimit {
		t.Fatalf("expected rate limit classification, got %+v", res)
	}
}
