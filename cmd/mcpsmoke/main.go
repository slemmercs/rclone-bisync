package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type sseEvent struct{ event, data string }

func main() {
	sseURL := flag.String("url", "http://127.0.0.1:8086/sse", "MCP SSE endpoint URL")
	apiKey := flag.String("api-key", "", "Optional X-API-Key header")
	timeout := flag.Duration("timeout", 15*time.Second, "Overall smoke test timeout")
	mutate := flag.Bool("mutate", false, "Run end-to-end mutating lifecycle tests (create, update, confirmation-gated delete, safety refusal)")
	flag.Parse()

	if err := runWithOptions(*sseURL, *apiKey, *timeout, *mutate); err != nil {
		fmt.Fprintf(os.Stderr, "mcpsmoke FAILED: %v\n", err)
		os.Exit(1)
	}
}

func run(sseURL, apiKey string, timeout time.Duration) error {
	return runWithOptions(sseURL, apiKey, timeout, false)
}

func runWithOptions(sseURL, apiKey string, timeout time.Duration, mutate bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	baseURL, err := url.Parse(sseURL)
	if err != nil {
		return fmt.Errorf("invalid --url %q: %w", sseURL, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sseURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("connect SSE %s: %w", sseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("SSE returned HTTP %d", resp.StatusCode)
	}

	events := make(chan sseEvent, 32)
	scanErr := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		var evName string
		var evData []string
		for sc.Scan() {
			line := sc.Text()
			if line == "" {
				if evName != "" || len(evData) > 0 {
					events <- sseEvent{event: evName, data: strings.Join(evData, "\n")}
					evName, evData = "", nil
				}
				continue
			}
			if strings.HasPrefix(line, "event:") {
				evName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			} else if strings.HasPrefix(line, "data:") {
				evData = append(evData, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			}
		}
		scanErr <- sc.Err()
	}()

	waitEvent := func(want string) (sseEvent, error) {
		for {
			select {
			case ev := <-events:
				if want == "" || ev.event == want {
					return ev, nil
				}
			case err := <-scanErr:
				if err == nil {
					return sseEvent{}, fmt.Errorf("SSE closed waiting for %q", want)
				}
				return sseEvent{}, fmt.Errorf("SSE error: %w", err)
			case <-ctx.Done():
				return sseEvent{}, fmt.Errorf("timeout waiting for %q", want)
			}
		}
	}

	ep, err := waitEvent("endpoint")
	if err != nil {
		return err
	}
	postURL := ep.data
	if strings.HasPrefix(postURL, "/") {
		postURL = fmt.Sprintf("%s://%s%s", baseURL.Scheme, baseURL.Host, postURL)
	}

	postRPC := func(payload map[string]any) error {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, postURL, bytes.NewReader(b))
		if err != nil {
			return err
		}
		r.Header.Set("Content-Type", "application/json")
		if apiKey != "" {
			r.Header.Set("X-API-Key", apiKey)
		}
		pr, err := http.DefaultClient.Do(r)
		if err != nil {
			return err
		}
		defer pr.Body.Close()
		if pr.StatusCode < 200 || pr.StatusCode >= 300 {
			return fmt.Errorf("POST %s returned HTTP %d", postURL, pr.StatusCode)
		}
		return nil
	}

	if err := postRPC(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "mcpsmoke", "version": "1.0"},
		},
	}); err != nil {
		return err
	}
	initEv, err := waitEvent("message")
	if err != nil {
		return err
	}
	var initResp struct {
		Result struct {
			ServerInfo struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(initEv.data), &initResp); err != nil {
		return err
	}
	if initResp.Result.ServerInfo.Name != "bisync-hub" {
		return fmt.Errorf("unexpected serverInfo.name=%q", initResp.Result.ServerInfo.Name)
	}

	if err := postRPC(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}); err != nil {
		return err
	}

	if err := postRPC(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": map[string]any{}}); err != nil {
		return err
	}
	toolsEv, err := waitEvent("message")
	if err != nil {
		return err
	}
	var toolsResp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(toolsEv.data), &toolsResp); err != nil {
		return err
	}
	if len(toolsResp.Result.Tools) == 0 {
		return fmt.Errorf("tools/list returned 0 tools")
	}

	if err := postRPC(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "resources/list", "params": map[string]any{}}); err != nil {
		return err
	}
	resEv, err := waitEvent("message")
	if err != nil {
		return err
	}
	var resResp struct {
		Result struct {
			Resources []struct {
				URI string `json:"uri"`
			} `json:"resources"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(resEv.data), &resResp); err != nil {
		return err
	}

	if mutate {
		nextID := 4
		callTool := func(name string, args map[string]any) (string, bool, error) {
			id := nextID
			nextID++
			if args == nil {
				args = map[string]any{}
			}
			if err := postRPC(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"method":  "tools/call",
				"params": map[string]any{
					"name":      name,
					"arguments": args,
				},
			}); err != nil {
				return "", false, fmt.Errorf("call %s: %w", name, err)
			}
			ev, err := waitEvent("message")
			if err != nil {
				return "", false, fmt.Errorf("wait %s response: %w", name, err)
			}
			var rpcResp struct {
				Error *struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
				Result struct {
					IsError bool `json:"isError"`
					Content []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
				} `json:"result"`
			}
			if err := json.Unmarshal([]byte(ev.data), &rpcResp); err != nil {
				return "", false, fmt.Errorf("decode %s response: %w", name, err)
			}
			if rpcResp.Error != nil {
				return rpcResp.Error.Message, true, nil
			}
			var text string
			if len(rpcResp.Result.Content) > 0 {
				text = rpcResp.Result.Content[0].Text
			}
			return text, rpcResp.Result.IsError, nil
		}

		if err := runMutateSuite(callTool); err != nil {
			return fmt.Errorf("mutate suite failed: %w", err)
		}
		fmt.Printf("mcpsmoke OK: server=%s tools=%d resources=%d mutate=passed\n",
			initResp.Result.ServerInfo.Name, len(toolsResp.Result.Tools), len(resResp.Result.Resources))
		return nil
	}

	fmt.Printf("mcpsmoke OK: server=%s tools=%d resources=%d\n",
		initResp.Result.ServerInfo.Name, len(toolsResp.Result.Tools), len(resResp.Result.Resources))
	return nil
}
