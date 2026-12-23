package notifier

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestShouldNotifyError(t *testing.T) {
	d := NewDispatcher("TestApp", "", 5, true, 6.0, "")

	// New error type should trigger alert
	if !d.ShouldNotifyError("CRITICAL_ERR", "OTHER_ERR", float64(time.Now().Unix())) {
		t.Fatal("expected new error type to trigger notification")
	}

	// Repeated error immediately should NOT trigger alert
	now := float64(time.Now().Unix())
	if d.ShouldNotifyError("CRITICAL_ERR", "CRITICAL_ERR", now) {
		t.Fatal("expected recent duplicate error to be suppressed")
	}

	// Repeated error older than 6 hours should trigger alert
	oldTime := float64(time.Now().Unix()) - (7 * 3600)
	if !d.ShouldNotifyError("CRITICAL_ERR", "CRITICAL_ERR", oldTime) {
		t.Fatal("expected old repeated error to trigger notification after interval")
	}
}

func TestSendWebhook(t *testing.T) {
	var receivedPayload map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&receivedPayload)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	d := NewDispatcher("TestApp", server.URL, 5, true, 6.0, "")
	err := d.SendWebhook("sync_complete", map[string]interface{}{
		"files": 42,
	})
	if err != nil {
		t.Fatalf("unexpected webhook dispatch error: %v", err)
	}

	if receivedPayload["event"] != "sync_complete" {
		t.Fatalf("expected event sync_complete, got %v", receivedPayload["event"])
	}
	if receivedPayload["app"] != "TestApp" {
		t.Fatalf("expected app TestApp, got %v", receivedPayload["app"])
	}
}

func TestNotifierEdgeCases(t *testing.T) {
	// 1. Defaults in NewDispatcher
	d := NewDispatcher("", "", 0, false, 0, "")
	if d.AppName != "Rclone Bisync" || d.WebhookTimeoutSec != 5 || d.ErrorRepeatHours != 6.0 {
		t.Fatalf("unexpected defaults: %+v", d)
	}

	// 2. ShouldNotifyError when smart notifications disabled
	if !d.ShouldNotifyError("ERR", "ERR", float64(time.Now().Unix())) {
		t.Fatal("expected true when smart notifications disabled")
	}

	// 3. SendWebhook with empty URL
	if err := d.SendWebhook("test", nil); err != nil {
		t.Fatalf("expected nil for empty webhook URL: %v", err)
	}

	// 4. SendDesktop execution (auto-dismiss in tests so critical notifications are not sticky)
	t.Setenv("BISYNC_TEST_NOTIFICATIONS", "1")
	d.expireMs = 1500
	_ = d.SendDesktop("Test Title", "Test Message", "normal")
	_ = d.SendDesktop("Test Critical", "Test Message", "critical")

	// 5. resolveIcon
	icon := d.resolveIcon()
	if icon == "" {
		t.Fatal("expected non-empty icon string")
	}
	// Verify favicon.svg prioritization when present in working directory
	if icon != "icons/favicon.svg" && icon != "sync-synchronizing" {
		t.Logf("resolved icon candidate: %s", icon)
	}
}

func TestNotifier_SendWebhookRedactsSecretsAndChecksStatus(t *testing.T) {
	var receivedBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&receivedBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	d := NewDispatcher("TestApp", server.URL, 2, false, 1.0, "")

	payload := map[string]interface{}{
		"api_key":   "topsecretkey123",
		"normal_id": "job_999",
	}

	if err := d.SendWebhook("test_event", payload); err != nil {
		t.Fatalf("SendWebhook failed: %v", err)
	}

	dataMap, ok := receivedBody["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected data map in webhook body: %v", receivedBody)
	}

	if dataMap["api_key"] != "********" {
		t.Errorf("expected api_key redacted in webhook payload, got: %v", dataMap["api_key"])
	}
	if dataMap["normal_id"] != "job_999" {
		t.Errorf("expected normal_id preserved, got: %v", dataMap["normal_id"])
	}

	// Verify error on non-2xx status
	errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
	}))
	defer errServer.Close()

	dErr := NewDispatcher("TestApp", errServer.URL, 2, false, 1.0, "")
	if err := dErr.SendWebhook("test_event", payload); err == nil {
		t.Fatal("expected error on 500 response, got nil")
	}
}

func TestNotifier_SendWatchdogPing(t *testing.T) {
	t.Run("empty URL is a no-op", func(t *testing.T) {
		d := NewDispatcher("BisyncHub", "", 5, false, 1.0, "")
		if err := d.SendWatchdogPing(context.Background()); err != nil {
			t.Fatalf("expected nil for empty watchdog URL, got: %v", err)
		}
	})

	t.Run("200 OK sends GET with User-Agent", func(t *testing.T) {
		var gotMethod, gotUA, gotPath string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotUA = r.UserAgent()
			gotPath = r.URL.Path
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		d := NewDispatcher("BisyncHub", "", 5, false, 1.0, "")
		d.SetWatchdog(srv.URL+"/secret-token-123", 3)

		if err := d.SendWatchdogPing(context.Background()); err != nil {
			t.Fatalf("unexpected watchdog ping error: %v", err)
		}
		if gotMethod != http.MethodGet {
			t.Fatalf("expected GET, got %s", gotMethod)
		}
		if gotUA != "BisyncHub" {
			t.Fatalf("expected User-Agent BisyncHub, got %q", gotUA)
		}
		if gotPath != "/secret-token-123" {
			t.Fatalf("expected path /secret-token-123, got %q", gotPath)
		}
	})

	t.Run("non-2xx returns sanitized error", func(t *testing.T) {
		const secret = "super-secret-ping-token"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		d := NewDispatcher("BisyncHub", "", 5, false, 1.0, "")
		d.SetWatchdog(srv.URL+"/"+secret, 2)

		err := d.SendWatchdogPing(context.Background())
		if err == nil {
			t.Fatal("expected error on 500 response, got nil")
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("watchdog error leaked secret token: %v", err)
		}
	})

	t.Run("timeout returns sanitized error", func(t *testing.T) {
		const secret = "timeout-secret-token"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(2 * time.Second):
				w.WriteHeader(http.StatusOK)
			case <-r.Context().Done():
			}
		}))
		defer srv.Close()

		d := NewDispatcher("BisyncHub", "", 5, false, 1.0, "")
		d.SetWatchdog(srv.URL+"/"+secret, 1)

		err := d.SendWatchdogPing(context.Background())
		if err == nil {
			t.Fatal("expected timeout error, got nil")
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("watchdog timeout error leaked secret token: %v", err)
		}
	})

	t.Run("invalid scheme returns sanitized error", func(t *testing.T) {
		const secret = "ftp-secret-token"
		d := NewDispatcher("BisyncHub", "", 5, false, 1.0, "")
		d.SetWatchdog("ftp://example.com/"+secret, 2)

		err := d.SendWatchdogPing(context.Background())
		if err == nil {
			t.Fatal("expected error for invalid scheme, got nil")
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("watchdog validation error leaked secret token: %v", err)
		}
	})
}

func TestIsHeadless(t *testing.T) {
	origGOOS := headlessGOOS
	origExists := headlessFileExists
	origGetenv := headlessGetenv
	defer func() {
		headlessGOOS = origGOOS
		headlessFileExists = origExists
		headlessGetenv = origGetenv
	}()

	setState := func(goos string, env map[string]string, files map[string]bool) {
		headlessGOOS = func() string { return goos }
		headlessGetenv = func(k string) string { return env[k] }
		headlessFileExists = func(p string) bool { return files[p] }
	}

	tests := []struct {
		name  string
		goos  string
		env   map[string]string
		files map[string]bool
		want  bool
	}{
		{
			name: "BISYNC_HEADLESS=true forces headless",
			goos: "linux",
			env:  map[string]string{"BISYNC_HEADLESS": "true", "DISPLAY": ":0"},
			want: true,
		},
		{
			name: "BISYNC_HEADLESS=1 forces headless",
			goos: "darwin",
			env:  map[string]string{"BISYNC_HEADLESS": "1"},
			want: true,
		},
		{
			name:  "/.dockerenv marks container headless",
			goos:  "linux",
			env:   map[string]string{"DISPLAY": ":0"},
			files: map[string]bool{"/.dockerenv": true},
			want:  true,
		},
		{
			name:  "/run/.containerenv marks podman container headless",
			goos:  "linux",
			env:   map[string]string{"WAYLAND_DISPLAY": "wayland-0"},
			files: map[string]bool{"/run/.containerenv": true},
			want:  true,
		},
		{
			name: "linux with no GUI env vars is headless",
			goos: "linux",
			env:  map[string]string{},
			want: true,
		},
		{
			name: "linux with DISPLAY is not headless",
			goos: "linux",
			env:  map[string]string{"DISPLAY": ":0"},
			want: false,
		},
		{
			name: "linux with WAYLAND_DISPLAY is not headless",
			goos: "linux",
			env:  map[string]string{"WAYLAND_DISPLAY": "wayland-0"},
			want: false,
		},
		{
			name: "linux with DBUS_SESSION_BUS_ADDRESS is not headless",
			goos: "linux",
			env:  map[string]string{"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus"},
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setState(tc.goos, tc.env, tc.files)
			if got := IsHeadless(); got != tc.want {
				t.Fatalf("IsHeadless() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSendDesktop_SuppressedWhenHeadless(t *testing.T) {
	t.Setenv("BISYNC_HEADLESS", "true")
	d := NewDispatcher("TestApp", "", 5, false, 1.0, "")
	if err := d.SendDesktop("Title", "Message", "critical"); err != nil {
		t.Fatalf("expected nil error when headless, got: %v", err)
	}
}
