package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
)

func (s *Server) resolveProfileFilterID(query string) string {
	if query == "" || s.ProfileService == nil {
		return query
	}
	profiles := s.ProfileService.List(true)
	for _, p := range profiles {
		if strings.EqualFold(p.Name, query) {
			return p.ID
		}
	}
	return query
}

func (s *Server) enrichAuditRecordProfileNames(records []audit.AuditRecord) {
	nameMap := make(map[string]string)
	if s.ProfileService != nil {
		profiles := s.ProfileService.List(true)
		for _, p := range profiles {
			nameMap[p.ID] = p.Name
		}
	}
	for i := range records {
		if name, ok := nameMap[records[i].ProfileID]; ok && name != "" {
			records[i].ProfileName = name
		} else if records[i].ProfileID == "default" {
			records[i].ProfileName = "Default"
		} else {
			records[i].ProfileName = records[i].ProfileID
		}
	}
}

func (s *Server) handleAuditRecords(w http.ResponseWriter, r *http.Request) {
	if s.AuditService == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":  "error",
			"error":   "Audit service is not available",
			"records": []audit.AuditRecord{},
			"total":   0,
		})
		return
	}

	q := r.URL.Query()
	limit := 50
	if lStr := q.Get("limit"); lStr != "" {
		if l, err := strconv.Atoi(lStr); err == nil && l > 0 && l <= 1000 {
			limit = l
		}
	}

	const maxAuditPage = 1_000_000
	const maxAuditOffset = 1_000_000_000

	page := 1
	if pStr := q.Get("page"); pStr != "" {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
			if p > maxAuditPage {
				page = maxAuditPage
			} else {
				page = p
			}
		}
	}

	offset := (page - 1) * limit
	if oStr := q.Get("offset"); oStr != "" {
		if o, err := strconv.Atoi(oStr); err == nil && o >= 0 {
			if o > maxAuditOffset {
				offset = maxAuditOffset
			} else {
				offset = o
			}
			page = (offset / limit) + 1
		}
	}
	if offset < 0 {
		offset = 0
	}

	filter := audit.Filter{
		ProfileID: s.resolveProfileFilterID(q.Get("profile_id")),
		Action:    audit.Action(q.Get("action")),
		Actor:     q.Get("actor"),
		Limit:     limit,
		Offset:    offset,
	}

	records, total, err := s.AuditService.Query(filter)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to query audit records: %v", err))
		return
	}

	if records == nil {
		records = []audit.AuditRecord{}
	}

	s.enrichAuditRecordProfileNames(records)

	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "success",
		"records": records,
		"total":   total,
		"page":    page,
		"limit":   limit,
	})
}

func (s *Server) handleAuditVerify(w http.ResponseWriter, r *http.Request) {
	if s.AuditService == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "error",
			"valid":  false,
			"error":  "Audit service is not available",
		})
		return
	}

	res, err := s.AuditService.Verify()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("Ledger verification check failed: %v", err))
		return
	}

	statusCode := http.StatusOK
	statusText := "success"
	if !res.Valid {
		statusText = "invalid"
	}

	writeJSON(w, statusCode, map[string]any{
		"status":        statusText,
		"valid":         res.Valid,
		"total_records": res.TotalRecords,
		"checked_at":    res.CheckedAt,
		"head_hash":     res.HeadHash,
		"error":         res.Error,
	})
}

func (s *Server) handleAuditExport(w http.ResponseWriter, r *http.Request) {
	if s.AuditService == nil {
		http.Error(w, "Audit service is not available", http.StatusServiceUnavailable)
		return
	}

	q := r.URL.Query()
	format := q.Get("format")
	if format == "" {
		format = "jsonl"
	}

	filter := audit.Filter{
		ProfileID: s.resolveProfileFilterID(q.Get("profile_id")),
		Action:    audit.Action(q.Get("action")),
		Actor:     q.Get("actor"),
	}

	data, mimeType, filename, err := s.AuditService.Export(format, filter)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to export audit ledger: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.WriteHeader(http.StatusOK)
	// #nosec G705 - exported audit data is served as an attachment download with nosniff
	_, _ = w.Write(data)
}

func (s *Server) handleAuditReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if s.AuditService == nil {
		writeJSONError(w, http.StatusOK, "Audit service is not available")
		return
	}

	var req struct {
		ConfirmationToken string `json:"confirmation_token,omitempty"`
	}
	if r.Body != nil {
		_ = decodeJSONBody(w, r, &req)
	}

	token := req.ConfirmationToken
	if token == "" {
		token = r.URL.Query().Get("confirmation_token")
	}
	if token == "" {
		token = r.Header.Get("X-Confirmation-Token")
	}

	if token == "" {
		ticket := s.getTicketManager().CreateTicket("audit:reset", "ledger", nil)
		writeJSON(w, http.StatusOK, map[string]any{
			"status":                "confirmation_required",
			"confirmation_required": true,
			"message":               "Resetting the audit ledger requires confirmation.",
			"ticket_id":             ticket.ID,
			"token":                 ticket.ID,
			"expires_at":            ticket.ExpiresAt.Format(time.RFC3339),
			"ttl_seconds":           int(time.Until(ticket.ExpiresAt).Seconds()),
		})
		return
	}

	if _, err := s.getTicketManager().ConsumeTicket(token, "audit:reset", "ledger"); err != nil {
		writeJSONError(w, http.StatusOK, "invalid or expired confirmation token: "+err.Error())
		return
	}

	backup, err := s.AuditService.Reset(s.resolveActor(r))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to reset audit ledger: %v", err))
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "success",
		"message": "Audit ledger reset successfully",
		"backup":  backup,
	})
}
