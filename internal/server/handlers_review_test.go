package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReviewHandlers_MalformedJSONReturns400(t *testing.T) {
	s, _ := setupTestServerWithProfiles(t)

	endpoints := []string{
		"/api/review/execute",
		"/api/review/rollback",
		"/api/review/dismiss",
		"/api/review/action-batch",
	}

	for _, ep := range endpoints {
		req := httptest.NewRequest(http.MethodPost, ep, bytes.NewReader([]byte("{invalid-json")))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Dashboard-Request", "1")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400 Bad Request on malformed JSON, got %d: %s", ep, w.Code, w.Body.String())
		}
	}
}
