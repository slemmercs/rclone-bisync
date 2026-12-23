package transfer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

var ErrRCJobNotFound = errors.New("rclone job not found")

type RCStartResult struct {
	JobID     int    `json:"jobid"`
	ExecuteID string `json:"executeId"`
}

type RCJobStatus struct {
	ID        int     `json:"id"`
	ExecuteID string  `json:"executeId"`
	Group     string  `json:"group"`
	Finished  bool    `json:"finished"`
	Success   bool    `json:"success"`
	Error     string  `json:"error"`
	Duration  float64 `json:"duration"`
}

type RCJobList struct {
	ExecuteID   string `json:"executeId"`
	JobIDs      []int  `json:"jobids"`
	RunningIDs  []int  `json:"runningIds"`
	FinishedIDs []int  `json:"finishedIds"`
}

type RCClient interface {
	StartAsync(ctx context.Context, op models.TransferOperation, req models.TransferRequest, group string, dryRun bool) (RCStartResult, error)
	GetJobStatus(ctx context.Context, jobID int) (RCJobStatus, error)
	ListJobs(ctx context.Context) (RCJobList, error)
	StopJob(ctx context.Context, jobID int) error
	GetGroupStats(ctx context.Context, group string) (models.TransferJobStats, error)
}

type HTTPTransferRC struct {
	baseURL    string
	username   string
	password   string
	httpClient *http.Client
}

func NewHTTPTransferRC(rc *client.RcloneClient) *HTTPTransferRC {
	httpClient := &http.Client{Timeout: 30 * time.Second}
	if rc != nil && rc.HTTPClient != nil {
		httpClient = rc.HTTPClient
	}
	baseURL, user, pass := "", "", ""
	if rc != nil {
		baseURL = strings.TrimRight(rc.APIURL, "/")
		user = rc.Username
		pass = rc.Password
	}
	return &HTTPTransferRC{baseURL: baseURL, username: user, password: pass, httpClient: httpClient}
}

func (h *HTTPTransferRC) StartAsync(ctx context.Context, op models.TransferOperation, req models.TransferRequest, group string, dryRun bool) (RCStartResult, error) {
	endpoint, err := rcEndpointForOp(op)
	if err != nil {
		return RCStartResult{}, err
	}
	payload := map[string]any{
		"srcFs":  client.NormalizeFs(req.SrcFs),
		"dstFs":  client.NormalizeFs(req.DstFs),
		"_async": true,
		"_group": group,
	}
	if op == models.TransferOpCopyFile || op == models.TransferOpMoveFile {
		payload["srcRemote"] = req.SrcRemote
		payload["dstRemote"] = req.DstRemote
	}
	if len(req.ExcludeRules) > 0 {
		payload["_filter"] = map[string]any{"ExcludeRule": NormalizeExcludeRules(req.ExcludeRules)}
	}
	if dryRun {
		payload["_config"] = map[string]any{"DryRun": true}
	}
	status, body, err := h.post(ctx, endpoint, payload)
	if err != nil {
		return RCStartResult{}, err
	}
	if status != http.StatusOK {
		return RCStartResult{}, fmt.Errorf("%s failed: %s", endpoint, extractRCErrorMessage(status, body))
	}
	var res RCStartResult
	if err := json.Unmarshal(body, &res); err != nil {
		return RCStartResult{}, fmt.Errorf("decode %s response: %w", endpoint, err)
	}
	return res, nil
}

func (h *HTTPTransferRC) GetJobStatus(ctx context.Context, jobID int) (RCJobStatus, error) {
	status, body, err := h.post(ctx, "job/status", map[string]any{"jobid": jobID})
	if err != nil {
		return RCJobStatus{}, err
	}
	if status != http.StatusOK {
		if isJobNotFoundBody(status, body) {
			return RCJobStatus{}, ErrRCJobNotFound
		}
		return RCJobStatus{}, fmt.Errorf("job/status failed: %s", extractRCErrorMessage(status, body))
	}
	var out RCJobStatus
	if err := json.Unmarshal(body, &out); err != nil {
		return RCJobStatus{}, fmt.Errorf("decode job/status response: %w", err)
	}
	return out, nil
}

func (h *HTTPTransferRC) ListJobs(ctx context.Context) (RCJobList, error) {
	status, body, err := h.post(ctx, "job/list", map[string]any{})
	if err != nil {
		return RCJobList{}, err
	}
	if status != http.StatusOK {
		return RCJobList{}, fmt.Errorf("job/list failed: %s", extractRCErrorMessage(status, body))
	}
	var out RCJobList
	if err := json.Unmarshal(body, &out); err != nil {
		return RCJobList{}, fmt.Errorf("decode job/list response: %w", err)
	}
	return out, nil
}

func (h *HTTPTransferRC) StopJob(ctx context.Context, jobID int) error {
	status, body, err := h.post(ctx, "job/stop", map[string]any{"jobid": jobID})
	if err != nil {
		return err
	}
	if status == http.StatusOK || isJobNotFoundBody(status, body) {
		return nil
	}
	return fmt.Errorf("job/stop failed: %s", extractRCErrorMessage(status, body))
}

func (h *HTTPTransferRC) GetGroupStats(ctx context.Context, group string) (models.TransferJobStats, error) {
	status, body, err := h.post(ctx, "core/stats", map[string]any{"group": group})
	if err != nil {
		return models.TransferJobStats{}, err
	}
	if status != http.StatusOK {
		return models.TransferJobStats{}, fmt.Errorf("core/stats failed: %s", extractRCErrorMessage(status, body))
	}
	var raw struct {
		Bytes               int64    `json:"bytes"`
		TotalBytes          int64    `json:"totalBytes"`
		Transfers           int64    `json:"transfers"`
		TotalTransfers      int64    `json:"totalTransfers"`
		Checks              int64    `json:"checks"`
		TotalChecks         int64    `json:"totalChecks"`
		Deletes             int64    `json:"deletes"`
		DeletedDirs         int64    `json:"deletedDirs"`
		Listed              int64    `json:"listed"`
		Renames             int64    `json:"renames"`
		ServerSideCopies    int64    `json:"serverSideCopies"`
		ServerSideMoves     int64    `json:"serverSideMoves"`
		ServerSideMoveBytes int64    `json:"serverSideMoveBytes"`
		Errors              int64    `json:"errors"`
		FatalError          bool     `json:"fatalError"`
		RetryError          bool     `json:"retryError"`
		Speed               float64  `json:"speed"`
		ETA                 *float64 `json:"eta"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return models.TransferJobStats{}, fmt.Errorf("decode core/stats response: %w", err)
	}
	return models.TransferJobStats{
		Bytes: raw.Bytes, TotalBytes: raw.TotalBytes,
		Transfers: raw.Transfers, TotalTransfers: raw.TotalTransfers,
		Checks: raw.Checks, TotalChecks: raw.TotalChecks,
		Deletes: raw.Deletes, DeletedDirs: raw.DeletedDirs,
		Listed: raw.Listed, Renames: raw.Renames,
		ServerSideCopies: raw.ServerSideCopies, ServerSideMoves: raw.ServerSideMoves,
		ServerSideMoveBytes: raw.ServerSideMoveBytes,
		Errors:              raw.Errors, FatalError: raw.FatalError, RetryError: raw.RetryError,
		Speed: raw.Speed, ETA: raw.ETA,
	}, nil
}

func rcEndpointForOp(op models.TransferOperation) (string, error) {
	switch op {
	case models.TransferOpCopy:
		return "sync/copy", nil
	case models.TransferOpSync:
		return "sync/sync", nil
	case models.TransferOpMove:
		return "sync/move", nil
	case models.TransferOpCopyFile:
		return "operations/copyfile", nil
	case models.TransferOpMoveFile:
		return "operations/movefile", nil
	default:
		return "", fmt.Errorf("unsupported transfer operation %q", op)
	}
}

func (h *HTTPTransferRC) post(ctx context.Context, endpoint string, payload any) (int, []byte, error) {
	if h.baseURL == "" {
		return 0, nil, fmt.Errorf("rclone RC base URL is not configured")
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, h.baseURL+"/"+strings.TrimLeft(endpoint, "/"), bytes.NewReader(data))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if h.username != "" || h.password != "" {
		req.SetBasicAuth(h.username, h.password)
	}
	resp, err := h.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}

func isJobNotFoundBody(status int, body []byte) bool {
	if status != http.StatusNotFound && status != http.StatusInternalServerError {
		return false
	}
	var parsed struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error != "" {
		return strings.EqualFold(strings.TrimSpace(parsed.Error), "job not found")
	}
	return false
}

func extractRCErrorMessage(status int, body []byte) string {
	var parsed struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error != "" {
		return fmt.Sprintf("HTTP %d: %s", status, parsed.Error)
	}
	msg := strings.TrimSpace(string(body))
	if msg == "" {
		return fmt.Sprintf("HTTP %d", status)
	}
	return fmt.Sprintf("HTTP %d: %s", status, msg)
}
