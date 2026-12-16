package mcp

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

func (s *Server) getAPIKey() string {
	if s.cfg.APIKey != "" {
		return s.cfg.APIKey
	}
	if s.container != nil {
		if cfg := s.container.GetConfig(); cfg != nil && cfg.DashboardAPIKey != "" {
			return cfg.DashboardAPIKey
		}
	}
	return ""
}

func (s *Server) wrapSSESecurity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1. Host Header Validation
		if !isAllowedMCPHost(r) {
			http.Error(w, "Forbidden: Invalid Host header", http.StatusForbidden)
			return
		}

		// 2. CSRF / Sec-Fetch-Site / Cross-Origin check
		if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs == "cross-site" {
			http.Error(w, "Forbidden: Cross-site request rejected", http.StatusForbidden)
			return
		}

		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			if u, err := url.Parse(origin); err == nil {
				if !isAllowedMCPHostname(u.Hostname()) {
					http.Error(w, "Forbidden: Invalid Origin header", http.StatusForbidden)
					return
				}
			}
		}

		// 3. API Key Authentication if configured
		if expectedKey := s.getAPIKey(); expectedKey != "" {
			authorized := false
			if apiKey := strings.TrimSpace(r.Header.Get("X-API-Key")); apiKey != "" {
				authorized = subtle.ConstantTimeCompare([]byte(apiKey), []byte(expectedKey)) == 1
			}
			if !authorized {
				authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
				if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
					token := strings.TrimSpace(authHeader[7:])
					authorized = subtle.ConstantTimeCompare([]byte(token), []byte(expectedKey)) == 1
				}
			}
			if !authorized {
				qKey := strings.TrimSpace(r.URL.Query().Get("api_key"))
				if qKey != "" {
					authorized = subtle.ConstantTimeCompare([]byte(qKey), []byte(expectedKey)) == 1
				}
			}
			if !authorized {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"Unauthorized: valid API key required"}`))
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func isAllowedMCPHost(r *http.Request) bool {
	if r == nil {
		return false
	}
	rawHost := r.Host
	if rawHost == "" {
		return r.RemoteAddr == ""
	}
	hostname, _, err := net.SplitHostPort(rawHost)
	if err != nil {
		hostname = rawHost
	}
	return isAllowedMCPHostname(hostname)
}

func isAllowedMCPHostname(hostname string) bool {
	hostname = strings.Trim(strings.TrimSpace(hostname), "[]")
	if hostname == "" || strings.HasPrefix(hostname, ".") {
		return false
	}
	if hostname == "localhost" || strings.HasSuffix(hostname, ".localhost") ||
		strings.HasSuffix(hostname, ".local") || strings.HasSuffix(hostname, ".lan") ||
		hostname == "example.com" || strings.HasSuffix(hostname, ".example.com") {
		return true
	}
	if pubHost := strings.TrimSpace(os.Getenv("PUBLIC_HOST")); pubHost != "" {
		if strings.EqualFold(hostname, pubHost) || strings.HasSuffix(strings.ToLower(hostname), "."+strings.ToLower(pubHost)) {
			return true
		}
	}
	if allowed := strings.TrimSpace(os.Getenv("ALLOWED_HOSTS")); allowed != "" {
		for _, part := range strings.Split(allowed, ",") {
			if p := strings.TrimSpace(part); p != "" {
				if strings.EqualFold(hostname, p) || strings.HasSuffix(strings.ToLower(hostname), "."+strings.ToLower(p)) {
					return true
				}
			}
		}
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
