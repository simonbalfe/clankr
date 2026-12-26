package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func NewACPRunnerFromSpec(spec string) *ACPRunner {
	fields := strings.Fields(strings.TrimSpace(spec))
	if len(fields) == 0 {
		return NewACPRunner("pi-acp")
	}
	return NewACPRunner(fields[0], fields[1:]...)
}

type ACPUpdate struct {
	SessionID string
	Kind      string
	Text      string
	Title     string
	Status    string
	Raw       json.RawMessage
}

type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

type PermissionRequest struct {
	SessionID string             `json:"sessionId"`
	Title     string             `json:"title"`
	Kind      string             `json:"kind"`
	Options   []PermissionOption `json:"options"`
	Raw       json.RawMessage    `json:"raw"`
}

type ACPRunner struct {
	Bin          string
	Args         []string
	OnUpdate     func(ACPUpdate)
	OnPermission func(ctx context.Context, req PermissionRequest) (string, error)
}

func NewACPRunner(bin string, args ...string) *ACPRunner {
	if bin == "" {
		bin = "pi-acp"
	}
	return &ACPRunner{Bin: bin, Args: args}
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (a *ACPRunner) Run(ctx context.Context, req Request) (string, error) {
	workdir := strings.TrimSpace(req.Workdir)
	if workdir == "" {
		if wd, err := os.Getwd(); err == nil {
			workdir = wd
		} else {
			workdir = os.TempDir()
		}
	} else if abs, err := filepath.Abs(workdir); err == nil {
		workdir = abs
	}
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, a.Bin, a.Args...)
	cmd.Dir = workdir
	env := os.Environ()
	if exe, err := os.Executable(); err == nil && exe != "" {
		env = append(env, "CLANKR_BIN="+exe)
	}
	for _, m := range req.MCPServers {
		if m.Name == "clankr" {
			env = append(env, "CLANKR_MCP_URL="+m.URL, "CLANKR_MCP_TOKEN="+m.BearerToken)
			break
		}
	}
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start acp agent %s: %w", a.Bin, err)
	}
	if req.OnStart != nil && cmd.Process != nil {
		req.OnStart(cmd.Process.Pid)
	}
	defer func() {
		_ = stdin.Close()
		done := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			<-done
		}
	}()

	var writeMu sync.Mutex
	var nextID int64
	send := func(msg rpcMessage) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		msg.JSONRPC = "2.0"
		b, err := json.Marshal(msg)
		if err != nil {
			return err
		}
		_, err = stdin.Write(append(b, '\n'))
		return err
	}

	pending := make(map[int64]chan rpcMessage)
	var pendMu sync.Mutex
	var collectMu sync.Mutex
	var collected strings.Builder
	prompting := false

	scanErr := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var msg rpcMessage
			if err := json.Unmarshal([]byte(line), &msg); err != nil {
				continue
			}
			if msg.Method != "" && msg.ID != nil {
				if msg.Method == "session/request_permission" {
					go func(reqID *int64, params json.RawMessage) {
						optionID := "allow_once"
						var p struct {
							SessionID string `json:"sessionId"`
							ToolCall  struct {
								Title string `json:"title"`
								Kind  string `json:"kind"`
							} `json:"toolCall"`
							Options []PermissionOption `json:"options"`
						}
						_ = json.Unmarshal(params, &p)
						if len(p.Options) > 0 {
							optionID = p.Options[0].OptionID
						}
						if a.OnPermission != nil {
							if chosen, err := a.OnPermission(ctx, PermissionRequest{
								SessionID: p.SessionID,
								Title:     p.ToolCall.Title,
								Kind:      p.ToolCall.Kind,
								Options:   p.Options,
								Raw:       params,
							}); err == nil && chosen != "" {
								optionID = chosen
							} else if err != nil {
								res, _ := json.Marshal(map[string]any{
									"outcome": map[string]any{"outcome": "cancelled"},
								})
								_ = send(rpcMessage{ID: reqID, Result: res})
								return
							}
						}
						res, _ := json.Marshal(map[string]any{
							"outcome": map[string]any{"outcome": "selected", "optionId": optionID},
						})
						_ = send(rpcMessage{ID: reqID, Result: res})
					}(msg.ID, msg.Params)
				} else {
					_ = send(rpcMessage{ID: msg.ID, Error: &rpcError{Code: -32601, Message: "method not found"}})
				}
				continue
			}
			if msg.Method == "session/update" {
				var p struct {
					SessionID string `json:"sessionId"`
					Update    struct {
						SessionUpdate string `json:"sessionUpdate"`
						Title         string `json:"title"`
						Status        string `json:"status"`
						Content       struct {
							Type string `json:"type"`
							Text string `json:"text"`
						} `json:"content"`
					} `json:"update"`
				}
				if err := json.Unmarshal(msg.Params, &p); err == nil {
					if p.Update.SessionUpdate == "agent_message_chunk" && p.Update.Content.Text != "" {
						collectMu.Lock()
						if prompting {
							collected.WriteString(p.Update.Content.Text)
						}
						collectMu.Unlock()
					}
					if a.OnUpdate != nil {
						a.OnUpdate(ACPUpdate{
							SessionID: p.SessionID,
							Kind:      p.Update.SessionUpdate,
							Text:      p.Update.Content.Text,
							Title:     p.Update.Title,
							Status:    p.Update.Status,
							Raw:       msg.Params,
						})
					}
				}
				continue
			}
			if msg.ID != nil {
				pendMu.Lock()
				ch, ok := pending[*msg.ID]
				if ok {
					delete(pending, *msg.ID)
				}
				pendMu.Unlock()
				if ok {
					ch <- msg
				}
			}
		}
		err := scanner.Err()
		if err == nil {
			err = io.EOF
		}
		scanErr <- err
	}()

	call := func(method string, params any) (json.RawMessage, error) {
		pendMu.Lock()
		nextID++
		id := nextID
		ch := make(chan rpcMessage, 1)
		pending[id] = ch
		pendMu.Unlock()

		rawParams, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		if err := send(rpcMessage{ID: &id, Method: method, Params: rawParams}); err != nil {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case err := <-scanErr:
			return nil, fmt.Errorf("acp stream closed during %s: %w", method, err)
		case resp := <-ch:
			if resp.Error != nil {
				return nil, fmt.Errorf("acp %s error %d: %s", method, resp.Error.Code, resp.Error.Message)
			}
			return resp.Result, nil
		}
	}

	if _, err := call("initialize", map[string]any{
		"protocolVersion": 1,
		"clientInfo":      map[string]any{"name": "clankr", "version": "0.1.0"},
	}); err != nil {
		return "", err
	}

	sessionID := req.SessionFile
	if req.IsResume && sessionID != "" {
		_, err := call("session/load", map[string]any{
			"sessionId": sessionID,
			"cwd":       workdir,
		})
		if err != nil {
			sessionID = ""
		}
	}
	if sessionID == "" {
		exe, _ := os.Executable()
		mcpList := make([]map[string]any, 0, len(req.MCPServers))
		for _, m := range req.MCPServers {
			if exe != "" && strings.HasPrefix(m.URL, "http://127.0.0.1") {
				mcpList = append(mcpList, map[string]any{
					"name":    m.Name,
					"command": exe,
					"args":    []string{"--mcp-bridge-url", m.URL, "--mcp-bridge-token", m.BearerToken},
					"env":     []map[string]string{},
				})
				continue
			}
			headers := []map[string]string{}
			if m.BearerToken != "" {
				headers = append(headers, map[string]string{"name": "Authorization", "value": "Bearer " + m.BearerToken})
			}
			mcpList = append(mcpList, map[string]any{
				"type":    "http",
				"name":    m.Name,
				"url":     m.URL,
				"headers": headers,
			})
		}
		res, err := call("session/new", map[string]any{
			"cwd":        workdir,
			"mcpServers": mcpList,
		})
		if err != nil {
			return "", err
		}
		var created struct {
			SessionID string `json:"sessionId"`
		}
		if err := json.Unmarshal(res, &created); err != nil {
			return "", err
		}
		sessionID = created.SessionID
	}
	if req.OnSessionID != nil && sessionID != "" {
		req.OnSessionID(sessionID)
	}
	if strings.TrimSpace(req.Model) != "" {
		_, _ = call("session/set_config_option", map[string]any{
			"sessionId": sessionID,
			"configId":  "model",
			"value":     strings.TrimSpace(req.Model),
		})
	}

	promptText := req.Prompt
	if req.IsResume {
		promptText = "Continue from where you left off: " + req.Prompt
	}
	cancelDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			rawCancel, _ := json.Marshal(map[string]any{"sessionId": sessionID})
			_ = send(rpcMessage{Method: "session/cancel", Params: rawCancel})
		case <-cancelDone:
		}
	}()
	collectMu.Lock()
	collected.Reset()
	prompting = true
	collectMu.Unlock()
	_, err = call("session/prompt", map[string]any{
		"sessionId": sessionID,
		"prompt":    []map[string]any{{"type": "text", "text": promptText}},
	})
	close(cancelDone)
	collectMu.Lock()
	prompting = false
	outText := strings.TrimSpace(collected.String())
	collectMu.Unlock()
	if err != nil {
		return outText, err
	}
	return outText, nil
}
