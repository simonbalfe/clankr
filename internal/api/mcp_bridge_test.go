package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/simonbalfe/clankr/internal/actor"
	"github.com/simonbalfe/clankr/internal/store"
)

func TestBotMCPBridgeListsAndExecutesTools(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	sup := actor.NewSupervisor(st, nil, nil, t.TempDir())
	botA, err := st.CreateBot(context.Background(), store.Bot{Name: "planner", Role: "Plans"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateBot(context.Background(), store.Bot{Name: "coder", Role: "Codes"}); err != nil {
		t.Fatal(err)
	}

	srv := &Server{Store: st, Sup: sup}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	callMCP := func(body map[string]any) map[string]any {
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp/bots/"+botA.ID, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+sup.LocalMCPToken)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("unexpected status %d", resp.StatusCode)
		}
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	listResp := callMCP(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	toolsArr := listResp["result"].(map[string]any)["tools"].([]any)
	foundBrowser, foundSandbox := false, false
	for _, item := range toolsArr {
		name := item.(map[string]any)["name"].(string)
		if name == "browser_open" {
			foundBrowser = true
		}
		if name == "sandbox_exec" {
			foundSandbox = true
		}
		if name == "run_coding_task" {
			t.Fatal("run_coding_task should not be exposed recursively over MCP")
		}
	}
	if !foundBrowser || !foundSandbox {
		t.Fatalf("expected browser_open and sandbox_exec in MCP tools/list, got browser=%v sandbox=%v", foundBrowser, foundSandbox)
	}

	callResp := callMCP(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params":  map[string]any{"name": "list_bots", "arguments": map[string]any{}},
	})
	content := callResp["result"].(map[string]any)["content"].([]any)
	text := content[0].(map[string]any)["text"].(string)
	if !bytes.Contains([]byte(text), []byte(`"coder"`)) {
		t.Fatalf("expected list_bots to return coder, got %s", text)
	}
}
