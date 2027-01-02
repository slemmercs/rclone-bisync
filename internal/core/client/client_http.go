package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/slemmercs/bisync-hub/internal/core/classifier"
	"github.com/slemmercs/bisync-hub/internal/core/logger"
	"github.com/slemmercs/bisync-hub/internal/core/security"
	"github.com/slemmercs/bisync-hub/internal/models"
)

// DefaultMaxResponseBody defines the maximum response size (16MB) to read from RC server.
const DefaultMaxResponseBody int64 = 16 * 1024 * 1024

// CallPolicy specifies execution rules for RC HTTP requests.
type CallPolicy struct {
	Idempotent bool
	Timeout    time.Duration
	MaxBody    int64
	UseGrace   bool
}

// RCError represents a non-200 HTTP response from the Rclone RC server.
type RCError struct {
	Status      int
	Endpoint    string
	Message     string
	Attribution *models.ErrorAttribution
}

func (e *RCError) Error() string {
	return fmt.Sprintf("rc %s error (HTTP %d): %s", e.Endpoint, e.Status, e.Message)
}

func sanitizeRawError(raw string) string {
	if raw == "" {
		return ""
	}
	masked := logger.MaskLine(raw)
	for _, pat := range security.SensitiveValueRegexes {
		masked = pat.ReplaceAllString(masked, security.RedactedString)
	}
	return masked
}

// ExtractRCError extracts and truncates the error field from a response body in a secret-safe manner,
// preventing request payload reflection, and attaches redacted ErrorAttribution metadata.
func ExtractRCError(endpoint string, status int, body []byte) *RCError {
	var errResp struct {
		Error string `json:"error"`
	}
	errMsg := ""
	if jsonErr := json.Unmarshal(body, &errResp); jsonErr == nil && errResp.Error != "" {
		errMsg = errResp.Error
	} else {
		errMsg = string(body)
	}
	const maxErrLen = 256
	if len(errMsg) > maxErrLen {
		errMsg = errMsg[:maxErrLen] + "...[truncated]"
	}
	errMsg = sanitizeRawError(errMsg)
	cat, _ := classifier.ClassifyErrorWithReason(errMsg)
	source := classifier.InferErrorSource(cat)
	return &RCError{
		Status:   status,
		Endpoint: endpoint,
		Message:  errMsg,
		Attribution: &models.ErrorAttribution{
			Source:     source,
			Component:  "rc",
			ErrorType:  string(cat),
			ErrorRaw:   errMsg,
			Endpoint:   endpoint,
			HTTPStatus: status,
		},
	}
}

func backoffWithJitter(attempt int, baseDelay time.Duration) time.Duration {
	if baseDelay <= 0 {
		baseDelay = 100 * time.Millisecond
	}
	multiplier := 1 << attempt
	if multiplier > 32 {
		multiplier = 32
	}
	backoff := baseDelay * time.Duration(multiplier)
	jitterMax := int64(backoff / 4)
	if jitterMax > 0 {
		var b [8]byte
		_, _ = rand.Read(b[:])
		n := int64(binary.LittleEndian.Uint64(b[:]) & 0x7fffffffffffffff)
		jitter := time.Duration(n % jitterMax)
		backoff += jitter
	}
	return backoff
}

func parseRetryAfter(headerVal string) time.Duration {
	if headerVal == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(headerVal); err == nil && seconds > 0 {
		dur := time.Duration(seconds) * time.Second
		if dur > 60*time.Second {
			dur = 60 * time.Second
		}
		return dur
	}
	if t, err := http.ParseTime(headerVal); err == nil {
		dur := time.Until(t)
		if dur > 60*time.Second {
			dur = 60 * time.Second
		}
		if dur < 0 {
			dur = 0
		}
		return dur
	}
	return 0
}

func (c *RcloneClient) post(ctx context.Context, endpoint string, payload interface{}, timeout time.Duration) (*http.Response, []byte, error) {
	policy := CallPolicy{
		Idempotent: true,
		Timeout:    timeout,
		UseGrace:   true,
	}
	return c.postWithPolicy(ctx, endpoint, payload, policy)
}

func (c *RcloneClient) postWithPolicy(ctx context.Context, endpoint string, payload interface{}, policy CallPolicy) (*http.Response, []byte, error) {
	fullURL := fmt.Sprintf("%s/%s", c.APIURL, strings.TrimLeft(endpoint, "/"))

	var payloadBytes []byte
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to marshal request: %w", err)
		}
		payloadBytes = data
	} else {
		payloadBytes = []byte("{}")
	}

	maxAttempts := c.MaxRetries
	if maxAttempts <= 0 {
		maxAttempts = 1
	} else {
		maxAttempts = maxAttempts + 1
	}

	baseDelay := c.BaseDelay
	if baseDelay <= 0 {
		baseDelay = 100 * time.Millisecond
	}

	var lastResp *http.Response
	var lastBytes []byte
	var lastErr error
	startTime := c.now()

	for attempt := 0; attempt < maxAttempts; attempt++ {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}

		reqCtx := ctx
		var cancel context.CancelFunc
		reqTimeout := policy.Timeout
		if reqTimeout <= 0 {
			reqTimeout = 60 * time.Second
		}
		reqCtx, cancel = context.WithTimeout(ctx, reqTimeout)

		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, fullURL, bytes.NewReader(payloadBytes))
		if err != nil {
			cancel()
			return nil, nil, fmt.Errorf("failed to create request: %w", err)
		}

		req.Header.Set("Content-Type", "application/json")
		if c.Username != "" && c.Password != "" {
			req.SetBasicAuth(c.Username, c.Password)
		}

		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			cancel()
			lastErr = err
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			if !policy.Idempotent {
				return nil, nil, err
			}
			grace := c.getReconnectGracePeriod()
			if policy.UseGrace && grace > 0 {
				sleepDur := backoffWithJitter(attempt, baseDelay)
				if c.now().Sub(startTime)+sleepDur < grace {
					if err := c.sleep(ctx, sleepDur); err != nil {
						return nil, nil, err
					}
					// Grace period permits continuing retries even if standard maxAttempts is reached.
					// We advance attempt count monotonically to scale backoff delay.
					maxAttempts = attempt + 2
					continue
				}
			}
			if attempt < maxAttempts-1 {
				if err := c.sleep(ctx, backoffWithJitter(attempt, baseDelay)); err != nil {
					return nil, nil, err
				}
				continue
			}
			return nil, nil, err
		}

		maxBody := policy.MaxBody
		if maxBody <= 0 {
			maxBody = DefaultMaxResponseBody
		}
		reader := io.LimitReader(resp.Body, maxBody)
		respBytes, readErr := io.ReadAll(reader)
		_ = resp.Body.Close()
		cancel()

		if readErr != nil {
			lastErr = fmt.Errorf("failed to read response: %w", readErr)
			if policy.Idempotent && attempt < maxAttempts-1 {
				if err := c.sleep(ctx, backoffWithJitter(attempt, baseDelay)); err != nil {
					return resp, nil, err
				}
				continue
			}
			return resp, nil, lastErr
		}

		if policy.Idempotent && (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && attempt < maxAttempts-1 {
			lastResp = resp
			lastBytes = respBytes
			sleepDur := backoffWithJitter(attempt, baseDelay)
			if parsed := parseRetryAfter(resp.Header.Get("Retry-After")); parsed > 0 {
				sleepDur = parsed
			}
			if err := c.sleep(ctx, sleepDur); err != nil {
				return lastResp, lastBytes, err
			}
			continue
		}

		return resp, respBytes, nil
	}

	return lastResp, lastBytes, lastErr
}
