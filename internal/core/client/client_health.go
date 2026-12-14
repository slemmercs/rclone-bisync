package client

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// CheckHealth queries /core/stats. Returns: (isHealthy, responseTimeMs, errorMessage).
func (c *RcloneClient) CheckHealth(ctx context.Context, retries int, retryDelay time.Duration) (bool, float64, error) {
	if retries <= 0 {
		retries = 1
	}

	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		start := time.Now()
		resp, _, err := c.post(ctx, "/core/stats", nil, 5*time.Second)
		if err == nil {
			latency := float64(time.Since(start).Microseconds()) / 1000.0
			if resp.StatusCode == http.StatusOK {
				return true, latency, nil
			}
			lastErr = fmt.Errorf("daemon returned HTTP status %d", resp.StatusCode)
		} else {
			lastErr = fmt.Errorf("cannot connect to daemon at %s: %w", c.APIURL, err)
		}

		if attempt < retries-1 {
			time.Sleep(retryDelay)
		}
	}

	return false, 0.0, lastErr
}

// WaitForHealthy blocks until the daemon /core/stats responds with 200 OK or timeout expires.
// Uses progressive backoff starting at 100ms up to 1s.
func (c *RcloneClient) WaitForHealthy(ctx context.Context, timeout time.Duration) (bool, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	delay := 100 * time.Millisecond
	for {
		healthy, _, err := c.CheckHealth(ctx, 1, 0)
		if healthy {
			return true, nil
		}
		select {
		case <-ctx.Done():
			return false, fmt.Errorf("daemon did not become healthy within %v: %w", timeout, err)
		case <-time.After(delay):
			delay *= 2
			if delay > 1*time.Second {
				delay = 1 * time.Second
			}
		}
	}
}

// GetCoreStats retrieves raw JSON metrics from /core/stats.
func (c *RcloneClient) GetCoreStats(ctx context.Context) ([]byte, error) {
	resp, body, err := c.post(ctx, "/core/stats", nil, 2*time.Second)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}
	return body, nil
}

// Quit sends POST /core/quit to shut down the rclone daemon (triggering supervisor or systemd restart).
// It executes as a non-idempotent call with no grace retries and treats connection drops after send as success.
func (c *RcloneClient) Quit(ctx context.Context) error {
	policy := CallPolicy{
		Idempotent: false,
		Timeout:    2 * time.Second,
		UseGrace:   false,
	}
	resp, _, err := c.postWithPolicy(ctx, "core/quit", nil, policy)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// When rclone terminates on core/quit, it immediately closes socket connections.
		// Connection drop/reset/EOF after dispatch is treated as successful daemon exit.
		errStr := err.Error()
		if strings.Contains(errStr, "EOF") ||
			strings.Contains(errStr, "connection reset") ||
			strings.Contains(errStr, "broken pipe") ||
			strings.Contains(errStr, "closed") {
			return nil
		}
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("core/quit failed with HTTP status %d", resp.StatusCode)
	}
	return nil
}
