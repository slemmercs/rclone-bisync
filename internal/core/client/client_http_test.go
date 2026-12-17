package client

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestParseRetryAfter(t *testing.T) {
	// Empty string
	if dur := parseRetryAfter(""); dur != 0 {
		t.Errorf("expected 0 for empty string, got %v", dur)
	}

	// Positive seconds
	if dur := parseRetryAfter("15"); dur != 15*time.Second {
		t.Errorf("expected 15s, got %v", dur)
	}

	// Clamping at 60s
	if dur := parseRetryAfter("120"); dur != 60*time.Second {
		t.Errorf("expected 60s clamp, got %v", dur)
	}

	// Negative / zero seconds
	if dur := parseRetryAfter("0"); dur != 0 {
		t.Errorf("expected 0 for '0', got %v", dur)
	}
	if dur := parseRetryAfter("-5"); dur != 0 {
		t.Errorf("expected 0 for negative, got %v", dur)
	}

	// HTTP-Date in the future (within 60s)
	future := time.Now().Add(20 * time.Second).UTC().Format(http.TimeFormat)
	dur := parseRetryAfter(future)
	if dur <= 10*time.Second || dur > 25*time.Second {
		t.Errorf("expected ~20s for future date, got %v", dur)
	}

	// HTTP-Date in the future (> 60s) clamped
	farFuture := time.Now().Add(300 * time.Second).UTC().Format(http.TimeFormat)
	if dur := parseRetryAfter(farFuture); dur != 60*time.Second {
		t.Errorf("expected 60s clamp for far future date, got %v", dur)
	}

	// HTTP-Date in the past
	past := time.Now().Add(-20 * time.Second).UTC().Format(http.TimeFormat)
	if dur := parseRetryAfter(past); dur != 0 {
		t.Errorf("expected 0 for past date, got %v", dur)
	}

	// Unparseable string
	if dur := parseRetryAfter("invalid-string"); dur != 0 {
		t.Errorf("expected 0 for unparseable, got %v", dur)
	}
}

func TestExtractRCError(t *testing.T) {
	// JSON error format
	rcErr := ExtractRCError("core/version", 400, []byte(`{"error":"directory not found"}`))
	if rcErr.Message != "directory not found" || rcErr.Status != 400 || rcErr.Endpoint != "core/version" {
		t.Errorf("unexpected rcErr: %+v", rcErr)
	}

	// Non-JSON plain text body
	rcErrPlain := ExtractRCError("sync/bisync", 500, []byte("fatal error"))
	if rcErrPlain.Message != "fatal error" {
		t.Errorf("unexpected rcErr message: %s", rcErrPlain.Message)
	}

	// Truncation for long messages (>256 chars)
	longMsg := strings.Repeat("a", 300)
	rcErrLong := ExtractRCError("test", 500, []byte(longMsg))
	if !strings.HasSuffix(rcErrLong.Message, "...[truncated]") || len(rcErrLong.Message) != 256+len("...[truncated]") {
		t.Errorf("expected truncation, got length %d", len(rcErrLong.Message))
	}
}

func TestBackoffWithJitter(t *testing.T) {
	// Default baseDelay if non-positive
	dur := backoffWithJitter(0, 0)
	if dur < 100*time.Millisecond || dur > 200*time.Millisecond {
		t.Errorf("unexpected dur: %v", dur)
	}

	// High attempt clamping multiplier to 32
	durHigh := backoffWithJitter(10, 10*time.Millisecond)
	if durHigh < 320*time.Millisecond || durHigh > 450*time.Millisecond {
		t.Errorf("unexpected durHigh: %v", durHigh)
	}
}
