package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type PiRPCRunner struct {
	Bin      string
	OnUpdate func(kind, text string)
}

func NewPiRPCRunner(bin string) *PiRPCRunner {
	if bin == "" {
		bin = "pi"
	}
	return &PiRPCRunner{Bin: bin}
}

func (p *PiRPCRunner) Run(ctx context.Context, req Request) (string, error) {
	if req.SessionFile != "" {
		if err := os.MkdirAll(filepath.Dir(req.SessionFile), 0o755); err != nil {
			return "", err
		}
	}
	if req.Workdir != "" {
		if err := os.MkdirAll(req.Workdir, 0o755); err != nil {
			return "", err
		}
	}
	args := []string{"--mode", "rpc", "--no-extensions", "--no-mcp", "--no-skills", "--no-context-files"}
	if req.SessionFile != "" {
		args = append(args, "--session", req.SessionFile)
	} else {
		args = append(args, "--no-session")
	}

	cmd := exec.CommandContext(ctx, p.Bin, args...)
	if req.Workdir != "" {
		cmd.Dir = req.Workdir
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start %s --mode rpc: %w", p.Bin, err)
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

	promptText := req.Prompt
	if req.IsResume && req.SessionFile != "" {
		if _, err := os.Stat(req.SessionFile); err == nil {
			promptText = "Continue from where you left off: " + req.Prompt
		}
	}
	payload, err := json.Marshal(map[string]any{
		"id":      "1",
		"type":    "prompt",
		"message": promptText,
	})
	if err != nil {
		return "", err
	}
	if _, err := stdin.Write(append(payload, '\n')); err != nil {
		return "", err
	}

	var lastAssistantText string
	var runErr string

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var ev struct {
			Type    string `json:"type"`
			Success *bool  `json:"success"`
			Error   string `json:"error"`
			Message *struct {
				Role         string `json:"role"`
				StopReason   string `json:"stopReason"`
				ErrorMessage string `json:"errorMessage"`
				Content      []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
			Messages []struct {
				Role         string `json:"role"`
				StopReason   string `json:"stopReason"`
				ErrorMessage string `json:"errorMessage"`
				Content      []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Type == "response" && ev.Success != nil && !*ev.Success {
			runErr = ev.Error
			break
		}
		if ev.Type == "message_end" && ev.Message != nil && ev.Message.Role == "assistant" {
			if ev.Message.ErrorMessage != "" {
				runErr = ev.Message.ErrorMessage
			}
			var sb strings.Builder
			for _, part := range ev.Message.Content {
				if part.Type == "text" && part.Text != "" {
					sb.WriteString(part.Text)
				}
			}
			if s := strings.TrimSpace(sb.String()); s != "" {
				lastAssistantText = s
				if p.OnUpdate != nil {
					p.OnUpdate("assistant", s)
				}
			}
		}
		if ev.Type == "agent_end" {
			for _, m := range ev.Messages {
				if m.Role == "assistant" {
					if m.ErrorMessage != "" {
						runErr = m.ErrorMessage
					}
					var sb strings.Builder
					for _, part := range m.Content {
						if part.Type == "text" && part.Text != "" {
							sb.WriteString(part.Text)
						}
					}
					if s := strings.TrimSpace(sb.String()); s != "" {
						lastAssistantText = s
					}
				}
			}
			break
		}
	}
	_ = stdin.Close()
	if runErr != "" {
		return lastAssistantText, fmt.Errorf("pi rpc error: %s", runErr)
	}
	if err := sc.Err(); err != nil {
		return lastAssistantText, err
	}
	return lastAssistantText, nil
}
