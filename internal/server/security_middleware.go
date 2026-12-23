package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/config"
)

// maxJSONBodyBytes limits request payload to 1MB to prevent memory exhaustion attacks
const maxJSONBodyBytes int64 = 1 << 20

// currentConfig returns a thread-safe snapshot of Server.Config.
func (s *Server) currentConfig() *config.Config {
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	return s.Config
}

// validateAPIKey performs constant-time validation of X-API-Key and Authorization Bearer headers.
func (s *Server) validateAPIKey(r *http.Request, cfg *config.Config) bool {
	if cfg == nil || cfg.DashboardAPIKey == "" {
		return false
	}
	expectedKey := cfg.DashboardAPIKey
	if apiKey := strings.TrimSpace(r.Header.Get("X-API-Key")); apiKey != "" {
		return subtle.ConstantTimeCompare([]byte(apiKey), []byte(expectedKey)) == 1
	}
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		token := strings.TrimSpace(authHeader[7:])
		return subtle.ConstantTimeCompare([]byte(token), []byte(expectedKey)) == 1
	}
	return false
}

// isDirectLoopbackHealthProbe returns true iff the request is a GET /api/health originating
// directly from a local loopback interface (127.0.0.1 or ::1) without untrusted proxy forwarding headers.
func (s *Server) isDirectLoopbackHealthProbe(r *http.Request) bool {
	if r == nil || r.Method != http.MethodGet || r.URL.Path != "/api/health" {
		return false
	}
	// Direct probes must not carry proxy forwarding headers.
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "" || r.Header.Get("Forwarded") != "" {
		return false
	}
	remote := strings.TrimSpace(r.RemoteAddr)
	if remote == "" {
		return false
	}
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	host = strings.Trim(host, "[]")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return addr.Unmap().IsLoopback()
}

// allowExampleComInTests permits httptest.NewRequest default host ("example.com") strictly during test execution.
// Defaults to false in production builds to prevent DNS rebinding or Host spoofing vulnerabilities.
var allowExampleComInTests = false

// isAllowedHost verifies Host against loopback, private networks, mDNS/LAN, and configured proxy hosts.
func isAllowedHost(r *http.Request) bool {
	if r == nil {
		return false
	}
	rawHost := r.Host
	if rawHost == "" {
		return allowExampleComInTests && r.RemoteAddr == ""
	}
	host := strings.TrimSpace(rawHost)
	hostname, _, err := net.SplitHostPort(host)
	if err != nil {
		hostname = host
	}
	hostname = strings.Trim(hostname, "[]")
	if hostname == "" || strings.HasPrefix(hostname, ".") {
		return false
	}

	if hostname == "localhost" || strings.HasSuffix(hostname, ".localhost") ||
		strings.HasSuffix(hostname, ".local") || strings.HasSuffix(hostname, ".lan") {
		return true
	}

	if allowExampleComInTests && (hostname == "example.com" || strings.HasSuffix(hostname, ".example.com")) {
		return true
	}

	if isConfiguredHost(hostname) {
		return true
	}

	ip := net.ParseIP(hostname)
	if ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
			return true
		}
		if ip4 := ip.To4(); ip4 != nil {
			if ip4[0] == 100 && (ip4[1]&0xc0) == 64 {
				return true
			}
		}
	}

	return false
}

// isConfiguredHost checks if a hostname matches operator-configured reverse-proxy domains via PUBLIC_HOST or ALLOWED_HOSTS.
func isConfiguredHost(hostname string) bool {
	lowerHost := strings.ToLower(hostname)
	if pubHost := strings.TrimSpace(os.Getenv("PUBLIC_HOST")); pubHost != "" {
		pubHost = strings.Trim(pubHost, "[]")
		pubName, _, err := net.SplitHostPort(pubHost)
		if err != nil {
			pubName = pubHost
		}
		if strings.EqualFold(lowerHost, strings.ToLower(pubName)) {
			return true
		}
	}
	if allowed := os.Getenv("ALLOWED_HOSTS"); allowed != "" {
		for _, h := range strings.Split(allowed, ",") {
			h = strings.TrimSpace(h)
			if h == "" {
				continue
			}
			h = strings.Trim(h, "[]")
			hName, _, err := net.SplitHostPort(h)
			if err != nil {
				hName = h
			}
			lowerPattern := strings.ToLower(hName)
			if strings.EqualFold(lowerHost, lowerPattern) {
				return true
			}
			// Hardened wildcard match: "*.example.com" requires valid non-empty subdomain
			if strings.HasPrefix(lowerPattern, "*.") && len(lowerPattern) > 2 {
				suffix := lowerPattern[1:] // e.g. ".example.com"
				if strings.HasSuffix(lowerHost, suffix) && len(lowerHost) > len(suffix) {
					subdomain := lowerHost[:len(lowerHost)-len(suffix)]
					if !strings.HasSuffix(subdomain, ".") && len(subdomain) > 0 {
						return true
					}
				}
			}
		}
	}
	return false
}

// isAllowedOrigin checks if the origin URL parses and has an allowed host.
func isAllowedOrigin(rawURL string) bool {
	if rawURL == "" {
		return true
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	req := &http.Request{Host: u.Host}
	return isAllowedHost(req)
}

// decodeJSONBody decodes JSON with a 1 MiB limit and disallows unknown/trailing fields.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	return decodeJSONBodyWithLimit(w, r, maxJSONBodyBytes, dst)
}

// decodeJSONBodyWithLimit decodes JSON with an explicit byte limit and disallows unknown/trailing fields.
func decodeJSONBodyWithLimit(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	if r.Body == nil {
		return fmt.Errorf("missing request body")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("malformed request payload: %w", err)
	}
	if dec.More() {
		return fmt.Errorf("malformed request payload: unexpected trailing content")
	}
	var trailingToken json.Token
	if err := dec.Decode(&trailingToken); err != io.EOF {
		if err != nil {
			return fmt.Errorf("malformed request payload: %w", err)
		}
		return fmt.Errorf("malformed request payload: unexpected trailing tokens")
	}
	return nil
}

// decodeOptionalJSONBody decodes JSON if present, allowing an empty body (io.EOF).
func decodeOptionalJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("malformed request payload: %w", err)
	}
	if dec.More() {
		return fmt.Errorf("malformed request payload: unexpected trailing content")
	}
	var trailingToken json.Token
	if err := dec.Decode(&trailingToken); err != io.EOF {
		if err != nil {
			return fmt.Errorf("malformed request payload: %w", err)
		}
		return fmt.Errorf("malformed request payload: unexpected trailing tokens")
	}
	return nil
}

// hasPathTraversal checks if a path contains any ".." segment across both '/' and '\\' separators,
// correctly inspecting the path component after any leading "remote:" specifier if present.
func hasPathTraversal(path string) bool {
	normalized := strings.ReplaceAll(path, "\\", "/")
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
