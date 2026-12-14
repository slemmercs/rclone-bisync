package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

// GetConfigPaths queries /config/paths to obtain runtime configuration, cache, and temp directory paths.
func (c *RcloneClient) GetConfigPaths(ctx context.Context) (*models.ConfigPathsResponse, error) {
	resp, body, err := c.post(ctx, "config/paths", nil, 5*time.Second)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, ExtractRCError("config/paths", resp.StatusCode, body)
	}

	var res models.ConfigPathsResponse
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("failed to decode config/paths response: %w", err)
	}
	return &res, nil
}

// UnlockConfig sends POST /config/unlock to unlock the encrypted configuration file in memory.
// It fails closed, does not retry mutating unlock requests, and strips credentials from errors.
func (c *RcloneClient) UnlockConfig(ctx context.Context, password string) error {
	payload := map[string]string{"configPassword": password}
	policy := CallPolicy{
		Idempotent: false,
		Timeout:    5 * time.Second,
		UseGrace:   false,
	}
	resp, body, err := c.postWithPolicy(ctx, "config/unlock", payload, policy)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return ExtractRCError("config/unlock", resp.StatusCode, body)
	}
	return nil
}

// GetPID sends POST /core/pid to retrieve the process ID of the running rclone daemon.
// It fails closed if the response is non-200 or returns an invalid PID <= 0.
func (c *RcloneClient) GetPID(ctx context.Context) (int, error) {
	resp, body, err := c.post(ctx, "core/pid", nil, 2*time.Second)
	if err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, ExtractRCError("core/pid", resp.StatusCode, body)
	}
	var res struct {
		PID int `json:"pid"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return 0, fmt.Errorf("failed to parse PID response: %w", err)
	}
	if res.PID <= 0 {
		return 0, fmt.Errorf("daemon returned invalid PID: %d", res.PID)
	}
	return res.PID, nil
}
