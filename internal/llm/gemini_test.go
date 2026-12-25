package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGeminiClientRequestAndSSEParsing(t *testing.T) {
	var gotKey, gotPath, gotQuery string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-goog-api-key")
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		_ = json.NewDecoder(r.Body).Decode(&gotBody)

		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"candidates":[{"content":{"role":"model","parts":[{"text":"Hello "}]}}]}`)
		fmt.Fprintln(w, `data: {"candidates":[{"content":{"role":"model","parts":[{"text":"world"},{"functionCall":{"id":"fc-1","name":"update_memory","args":{"memory":"saved"}}}]}}]}`)
	}))
	defer srv.Close()

	c := NewGemini("test-key-123")
	c.BaseURL = srv.URL
	resp, err := c.Chat(context.Background(), ChatRequest{
		Model: "gemini-2.5-flash",
		Messages: []ChatMessage{
			{Role: "system", Content: "Be brief."},
			{Role: "user", Content: "Hi"},
		},
		Tools: []ToolSpec{{
			Type: "function",
			Function: ToolSpecFunc{
				Name:        "update_memory",
				Description: "Save memory",
				Parameters:  map[string]any{"type": "object"},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "test-key-123" {
		t.Fatalf("expected x-goog-api-key header, got %q", gotKey)
	}
	if gotPath != "/models/gemini-2.5-flash:streamGenerateContent" || gotQuery != "alt=sse" {
		t.Fatalf("unexpected url %s?%s", gotPath, gotQuery)
	}
	if resp.Content != "Hello world" {
		t.Fatalf("expected streamed text 'Hello world', got %q", resp.Content)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Function.Name != "update_memory" {
		t.Fatalf("unexpected tool calls: %+v", resp.ToolCalls)
	}
}
