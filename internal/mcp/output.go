package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/core/security"
)

// jsonResult serializes data to JSON with deep secret sanitization and string masking,
// while preserving ephemeral MCP confirmation tokens.
func jsonResult(data any) (*mcp.CallToolResult, error) {
	var token, ticketID string
	if m, ok := data.(map[string]any); ok {
		if t, ok := m["token"].(string); ok {
			token = t
		}
		if tid, ok := m["ticket_id"].(string); ok {
			ticketID = tid
		}
	}

	sanitized := security.RedactSecrets(data)
	if token != "" || ticketID != "" {
		if m, ok := sanitized.(map[string]any); ok {
			if token != "" {
				m["token"] = token
			}
			if ticketID != "" {
				m["ticket_id"] = ticketID
			}
		}
	}

	b, err := json.Marshal(sanitized)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("serialization failed: %v", err)), nil
	}

	masked := logger.MaskLine(string(b))
	if token != "" {
		quoted, _ := json.Marshal(token)
		masked = strings.ReplaceAll(masked, `"token":"`+security.RedactedString+`"`, `"token":`+string(quoted))
		masked = strings.ReplaceAll(masked, `"token": "`+security.RedactedString+`"`, `"token": `+string(quoted))
	}
	if ticketID != "" {
		quoted, _ := json.Marshal(ticketID)
		masked = strings.ReplaceAll(masked, `"ticket_id":"`+security.RedactedString+`"`, `"ticket_id":`+string(quoted))
		masked = strings.ReplaceAll(masked, `"ticket_id": "`+security.RedactedString+`"`, `"ticket_id": `+string(quoted))
	}

	return mcp.NewToolResultText(masked), nil
}

// jsonResourceContents serializes data to JSON with deep secret sanitization and string masking for MCP resources.
func jsonResourceContents(uri string, data any) ([]mcp.ResourceContents, error) {
	sanitized := security.RedactSecrets(data)
	b, err := json.Marshal(sanitized)
	if err != nil {
		return nil, fmt.Errorf("failed to encode resource content: %w", err)
	}
	masked := logger.MaskLine(string(b))
	return []mcp.ResourceContents{
		mcp.TextResourceContents{
			URI:      uri,
			MIMEType: "application/json",
			Text:     masked,
		},
	}, nil
}

// hasPathTraversal checks if a path contains any ".." segment across both '/' and '\\' separators,
// correctly inspecting the path component after any leading "remote:" specifier if present.
func hasPathTraversal(p string) bool {
	normalized := strings.ReplaceAll(p, "\\", "/")
	if idx := strings.Index(normalized, ":"); idx != -1 {
		normalized = normalized[idx+1:]
	}
	for _, part := range strings.Split(normalized, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}
