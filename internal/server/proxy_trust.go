package server

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// isTrustedProxy evaluates whether remoteAddr originates from a configured trusted proxy CIDR or host.
func (s *Server) isTrustedProxy(remoteAddr string) bool {
	cfg := s.currentConfig()
	if cfg == nil || len(cfg.TrustedProxies) == 0 {
		return false
	}

	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")

	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()

	for _, proxy := range cfg.TrustedProxies {
		entry := strings.TrimSpace(proxy)
		if entry == "" {
			continue
		}
		// If entry specifies CIDR notation
		if strings.Contains(entry, "/") {
			if prefix, err := netip.ParsePrefix(entry); err == nil {
				if prefix.Contains(addr) {
					return true
				}
			}
			continue
		}

		// Exact IP match
		if targetAddr, err := netip.ParseAddr(entry); err == nil {
			if targetAddr.Unmap() == addr {
				return true
			}
		}
	}

	return false
}

// resolveActor extracts and returns the authenticated actor for auditing purposes.
// If the request originates from a trusted reverse proxy, forwarded user headers are respected.
// Otherwise, spoofable forwarded headers are ignored and the default actor "USER" is returned.
func (s *Server) resolveActor(r *http.Request) string {
	if r != nil && s.isTrustedProxy(r.RemoteAddr) {
		if user := sanitizeForwardedActor(r.Header.Get("X-Forwarded-User")); user != "" {
			return user
		}
		if user := sanitizeForwardedActor(r.Header.Get("Remote-User")); user != "" {
			return user
		}
		if email := sanitizeForwardedActor(r.Header.Get("X-Forwarded-Email")); email != "" {
			return email
		}
	}
	return "USER"
}

func sanitizeForwardedActor(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var sb strings.Builder
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			continue
		}
		sb.WriteRune(r)
		if sb.Len() >= 128 {
			break
		}
	}
	return sb.String()
}
