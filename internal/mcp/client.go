package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type ServerConfig struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	BearerToken string `json:"-"`
	HasToken    bool   `json:"has_token"`
	Enabled     bool   `json:"enabled"`
}

type RemoteTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type Client struct {
	HTTP *http.Client
}

func NewClient() *Client {
	return &Client{HTTP: &http.Client{Timeout: 30 * time.Second}}
}

func (c *Client) ListTools(ctx context.Context, srv ServerConfig) ([]RemoteTool, error) {
	raw, err := c.rpc(ctx, srv, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Tools []RemoteTool `json:"tools"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	return parsed.Tools, nil
}

func (c *Client) CallTool(ctx context.Context, srv ServerConfig, name string, args json.RawMessage) (string, error) {
	var parsedArgs any = map[string]any{}
	if len(args) > 0 {
		_ = json.Unmarshal(args, &parsedArgs)
	}
	raw, err := c.rpc(ctx, srv, "tools/call", map[string]any{
		"name":      name,
		"arguments": parsedArgs,
	})
	if err != nil {
		return "", err
	}
	var res struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return string(raw), nil
	}
	var sb strings.Builder
	for _, part := range res.Content {
		if part.Text != "" {
			if sb.Len() > 0 {
				sb.WriteByte('\n')
			}
			sb.WriteString(part.Text)
		}
	}
	if res.IsError {
		return sb.String(), fmt.Errorf("mcp tool %s error: %s", name, sb.String())
	}
	return sb.String(), nil
}

func (c *Client) rpc(ctx context.Context, srv ServerConfig, method string, params any) (json.RawMessage, error) {
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if srv.BearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+srv.BearerToken)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("mcp %s status %d: %s", method, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	payload := extractJSONPayload(raw)
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return nil, err
	}
	if envelope.Error != nil {
		return nil, fmt.Errorf("mcp %s error %d: %s", method, envelope.Error.Code, envelope.Error.Message)
	}
	return envelope.Result, nil
}

func extractJSONPayload(raw []byte) []byte {
	s := strings.TrimSpace(string(raw))
	if strings.HasPrefix(s, "{") {
		return []byte(s)
	}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "data:") {
			candidate := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if strings.HasPrefix(candidate, "{") {
				return []byte(candidate)
			}
		}
	}
	return raw
}
