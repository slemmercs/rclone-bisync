package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBackendCommand_Validation(t *testing.T) {
	ctx := context.Background()

	// 1. Nil client
	var nilClient *RcloneClient
	if _, err := nilClient.BackendCommand(ctx, "myremote:", "dump", nil, nil); err == nil {
		t.Fatal("expected error on nil client, got nil")
	}

	c := NewRcloneClient("http://localhost:5572", "", "")

	// 2. Empty fs
	if _, err := c.BackendCommand(ctx, "", "dump", nil, nil); err == nil {
		t.Fatal("expected error on empty fs, got nil")
	}

	// 3. Connection string injection in fs
	if _, err := c.BackendCommand(ctx, ":s3,provider=AWS:", "dump", nil, nil); err == nil {
		t.Fatal("expected error on connection string fs, got nil")
	}
	if _, err := c.BackendCommand(ctx, "myremote,env=bad:", "dump", nil, nil); err == nil {
		t.Fatal("expected error on comma in fs, got nil")
	}

	// 4. Empty command
	if _, err := c.BackendCommand(ctx, "myremote:", "", nil, nil); err == nil {
		t.Fatal("expected error on empty command, got nil")
	}

	// 5. Invalid command characters
	if _, err := c.BackendCommand(ctx, "myremote:", "dump; rm -rf", nil, nil); err == nil {
		t.Fatal("expected error on command with invalid chars, got nil")
	}

	// 6. Command not in allowlist
	if _, err := c.BackendCommand(ctx, "myremote:", "disallowed_cmd", nil, nil); err == nil {
		t.Fatal("expected error on disallowed command, got nil")
	}

	// 7. Empty argument values
	if _, err := c.BackendCommand(ctx, "myremote:", "dump", []string{"valid", "   "}, nil); err == nil {
		t.Fatal("expected error on empty argument string, got nil")
	}
}

func TestBackendCommand_SuccessAndPayload(t *testing.T) {
	ctx := context.Background()

	var receivedPayload map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend/command" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&receivedPayload)

		cmd, _ := receivedPayload["command"].(string)
		switch cmd {
		case "dump":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"result": map[string]interface{}{
					"count": 42,
					"files": []string{"file1.txt", "file2.txt"},
				},
			})
		case "drop":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"result": "cache dropped successfully",
			})
		case "raw":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status": "ok",
				"items":  []string{"a", "b"},
			})
		case "fail":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error": "invalid command arguments", "input": {"secret": "token123"}}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	c := NewRcloneClient(server.URL, "", "")

	// 1. Test "dump" command with result unmarshaling
	res, err := c.BackendCommand(ctx, "hasher_remote:", "dump", []string{"arg1"}, map[string]string{"opt1": "val1"})
	if err != nil {
		t.Fatalf("unexpected error executing dump: %v", err)
	}

	if receivedPayload["fs"] != "hasher_remote:" {
		t.Fatalf("expected fs 'hasher_remote:', got %v", receivedPayload["fs"])
	}
	if receivedPayload["command"] != "dump" {
		t.Fatalf("expected command 'dump', got %v", receivedPayload["command"])
	}
	resMap, ok := res.(map[string]interface{})
	if !ok {
		t.Fatalf("expected result map, got %v", res)
	}
	countNum, ok := resMap["count"].(json.Number)
	if !ok || countNum.String() != "42" {
		t.Fatalf("expected json.Number count 42, got %v", resMap["count"])
	}

	// 2. Test "drop" command with string result
	resDrop, err := c.BackendCommand(ctx, "hasher_remote", "drop", nil, nil)
	if err != nil {
		t.Fatalf("unexpected error executing drop: %v", err)
	}
	if resDrop != "cache dropped successfully" {
		t.Fatalf("expected 'cache dropped successfully', got %v", resDrop)
	}
	if receivedPayload["fs"] != "hasher_remote:" {
		t.Fatalf("expected NormalizeFs to append colon, got %v", receivedPayload["fs"])
	}

	// 3. Test command returning payload without explicit "result" key
	resRaw, err := c.BackendCommand(ctx, "hasher_remote:", "raw", nil, nil)
	if err != nil {
		t.Fatalf("unexpected error executing raw: %v", err)
	}
	rawMap, ok := resRaw.(map[string]interface{})
	if !ok || rawMap["status"] != "ok" {
		t.Fatalf("expected raw payload containing status: ok, got %v", resRaw)
	}

	// 4. Test error handling returns RCError and does not echo request input
	_, _ = c.BackendCommand(ctx, "hasher_remote:", "dump", nil, nil)
	// Point to failure server by mocking
	failServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error": "invalid command arguments", "input": {"secret": "leaked_token"}}`))
	}))
	defer failServer.Close()

	cFail := NewRcloneClient(failServer.URL, "", "")
	_, err = cFail.BackendCommand(ctx, "hasher_remote:", "dump", nil, nil)
	if err == nil {
		t.Fatal("expected error on failure command, got nil")
	}

	var rcErr *RCError
	if !errors.As(err, &rcErr) {
		t.Fatalf("expected *RCError, got: %T (%v)", err, err)
	}
	if rcErr.Status != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", rcErr.Status)
	}
	if strings.Contains(rcErr.Error(), "leaked_token") {
		t.Errorf("error leaked request input token: %s", rcErr.Error())
	}
	if !strings.Contains(rcErr.Error(), "invalid command arguments") {
		t.Errorf("expected parsed error message, got: %s", rcErr.Error())
	}
}
