package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/simonbalfe/clankr/internal/store"
)

type GeminiClient struct {
	APIKey  string
	BaseURL string
	HTTP    *http.Client
}

func NewGemini(apiKey string) *GeminiClient {
	return &GeminiClient{
		APIKey:  apiKey,
		BaseURL: "https://generativelanguage.googleapis.com/v1beta",
		HTTP:    &http.Client{Timeout: 120 * time.Second},
	}
}

func (c *GeminiClient) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	if c.APIKey == "" {
		return ChatResponse{}, fmt.Errorf("GEMINI_API_KEY is not set")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" || strings.Contains(model, "/") {
		model = "gemini-2.5-flash"
	}

	var sysText string
	var contents []map[string]any
	toolNames := make(map[string]string)

	for _, m := range req.Messages {
		switch m.Role {
		case "system":
			if sysText != "" {
				sysText += "\n\n"
			}
			sysText += m.Content
		case "user":
			contents = append(contents, map[string]any{
				"role":  "user",
				"parts": []map[string]any{{"text": m.Content}},
			})
		case "assistant":
			var parts []map[string]any
			if m.Content != "" {
				parts = append(parts, map[string]any{"text": m.Content})
			}
			for _, tc := range m.ToolCalls {
				toolNames[tc.ID] = tc.Function.Name
				var args any = map[string]any{}
				if tc.Function.Arguments != "" {
					_ = json.Unmarshal([]byte(tc.Function.Arguments), &args)
				}
				fc := map[string]any{
					"name": tc.Function.Name,
					"args": args,
				}
				if tc.ID != "" {
					fc["id"] = tc.ID
				}
				parts = append(parts, map[string]any{"functionCall": fc})
			}
			if len(parts) > 0 {
				contents = append(contents, map[string]any{
					"role":  "model",
					"parts": parts,
				})
			}
		case "tool":
			fr := map[string]any{
				"name":     toolNames[m.ToolCallID],
				"response": map[string]any{"output": m.Content},
			}
			if m.ToolCallID != "" {
				fr["id"] = m.ToolCallID
			}
			contents = append(contents, map[string]any{
				"role":  "user",
				"parts": []map[string]any{{"functionResponse": fr}},
			})
		}
	}

	payload := map[string]any{
		"contents": contents,
	}
	if sysText != "" {
		payload["systemInstruction"] = map[string]any{
			"parts": []map[string]any{{"text": sysText}},
		}
	}
	if len(req.Tools) > 0 {
		decls := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			decls = append(decls, map[string]any{
				"name":        t.Function.Name,
				"description": t.Function.Description,
				"parameters":  t.Function.Parameters,
			})
		}
		payload["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return ChatResponse{}, err
	}
	url := fmt.Sprintf("%s/models/%s:streamGenerateContent?alt=sse", strings.TrimRight(c.BaseURL, "/"), model)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return ChatResponse{}, err
	}
	httpReq.Header.Set("x-goog-api-key", c.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return ChatResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(resp.Body)
		return ChatResponse{}, fmt.Errorf("gemini status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var textOut strings.Builder
	var calls []store.ToolCall
	callIdx := 0

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		var chunk struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text         string `json:"text"`
						FunctionCall *struct {
							ID   string          `json:"id"`
							Name string          `json:"name"`
							Args json.RawMessage `json:"args"`
						} `json:"functionCall"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		for _, cand := range chunk.Candidates {
			for _, part := range cand.Content.Parts {
				if part.Text != "" {
					textOut.WriteString(part.Text)
				}
				if part.FunctionCall != nil {
					callIdx++
					id := part.FunctionCall.ID
					if id == "" {
						id = fmt.Sprintf("gemini-tc-%d", callIdx)
					}
					args := string(part.FunctionCall.Args)
					if args == "" {
						args = "{}"
					}
					calls = append(calls, store.ToolCall{
						ID:   id,
						Type: "function",
						Function: store.ToolFunction{
							Name:      part.FunctionCall.Name,
							Arguments: args,
						},
					})
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		return ChatResponse{}, err
	}
	return ChatResponse{
		Content:   strings.TrimSpace(textOut.String()),
		ToolCalls: calls,
	}, nil
}
