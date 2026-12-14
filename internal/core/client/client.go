package client

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// RcloneClient communicates with the Rclone Remote Control (RC) HTTP API.
type RcloneClient struct {
	APIURL               string
	Username             string
	Password             string
	HTTPClient           *http.Client
	MaxRetries           int
	BaseDelay            time.Duration
	ReconnectGracePeriod time.Duration

	mu      sync.RWMutex
	sleepFn func(ctx context.Context, d time.Duration) error
	nowFn   func() time.Time
}

// NewRcloneClient constructs a new client with sensible connection pooling and retry defaults.
func NewRcloneClient(apiURL, username, password string) *RcloneClient {
	cleanURL := strings.TrimRight(apiURL, "/")
	tr := &http.Transport{
		MaxIdleConns:        50,
		MaxIdleConnsPerHost: 20,
		IdleConnTimeout:     90 * time.Second,
	}
	return &RcloneClient{
		APIURL:     cleanURL,
		Username:   username,
		Password:   password,
		MaxRetries: 3,
		BaseDelay:  150 * time.Millisecond,
		HTTPClient: &http.Client{
			Transport: tr,
			Timeout:   0, // Fallback per-call context timeouts are applied per request
		},
	}
}

// SetReconnectGracePeriod sets the auto-reconnect backoff grace period for network dial failures.
func (c *RcloneClient) SetReconnectGracePeriod(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ReconnectGracePeriod = d
}

// getReconnectGracePeriod returns the current ReconnectGracePeriod safely.
func (c *RcloneClient) getReconnectGracePeriod() time.Duration {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ReconnectGracePeriod
}

func (c *RcloneClient) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

func (c *RcloneClient) sleep(ctx context.Context, d time.Duration) error {
	if c.sleepFn != nil {
		return c.sleepFn(ctx, d)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// String implements fmt.Stringer, masking sensitive passwords.
func (c *RcloneClient) String() string {
	if c == nil {
		return "<nil>"
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	user := c.Username
	passMasked := ""
	if c.Password != "" {
		passMasked = ":********"
	}
	if user != "" {
		return fmt.Sprintf("RcloneClient(%s@%s)", user+passMasked, c.APIURL)
	}
	return fmt.Sprintf("RcloneClient(%s)", c.APIURL)
}

// GoString implements fmt.GoStringer, masking sensitive passwords.
func (c *RcloneClient) GoString() string {
	return c.String()
}

// ValidateCredentials checks whether basic authentication credentials are accepted by rclone.
func (c *RcloneClient) ValidateCredentials(ctx context.Context) error {
	if c == nil {
		return fmt.Errorf("rclone client is nil")
	}
	resp, body, err := c.post(ctx, "/core/stats", nil, 5*time.Second)
	if err != nil {
		return fmt.Errorf("daemon connection failed: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("invalid daemon credentials: HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("daemon responded with HTTP %d: %s", resp.StatusCode, string(body))
	}
	return nil
}
