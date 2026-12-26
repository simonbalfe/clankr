package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/simonbalfe/clankr/internal/store"
)

type AgyClient struct {
	Bin string
}

func NewAgy(bin string) *AgyClient {
	if bin == "" {
		bin = "agy"
	}
	return &AgyClient{Bin: bin}
}

type agyEvent struct {
	Event      string `json:"event"`
	StepUpdate *struct {
		StepType  string `json:"step_type"`
		TextDelta string `json:"text_delta"`
	} `json:"step_update"`
	Result *struct {
		Status   string `json:"status"`
		Response string `json:"response"`
		Error    string `json:"error"`
	} `json:"result"`
}

func (c *AgyClient) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" || strings.Contains(model, "/") {
		model = "gemini-4-neon-medium"
	}
	prompt := formatAgyPrompt(req.Messages, req.Tools)
	args := []string{"-p", prompt, "--output-format", "stream-json", "--model", model, "--disable-slash-commands"}
	cmd := exec.CommandContext(ctx, c.Bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return ChatResponse{}, fmt.Errorf("agy failed: %w: %s", err, errMsg)
		}
		return ChatResponse{}, fmt.Errorf("agy failed: %w", err)
	}

	var streamed strings.Builder
	var finalResp string
	var resultErr string

	sc := bufio.NewScanner(&stdout)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev agyEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Event == "step_update" && ev.StepUpdate != nil && ev.StepUpdate.StepType == "agent_response" && ev.StepUpdate.TextDelta != "" {
			streamed.WriteString(ev.StepUpdate.TextDelta)
		}
		if ev.Event == "result" && ev.Result != nil {
			if ev.Result.Response != "" {
				finalResp = ev.Result.Response
			}
			if ev.Result.Error != "" {
				resultErr = ev.Result.Error
			}
		}
	}
	if resultErr != "" {
		return ChatResponse{}, fmt.Errorf("agy error: %s", resultErr)
	}
	text := strings.TrimSpace(streamed.String())
	if text == "" {
		text = strings.TrimSpace(finalResp)
	}
	return parseAgyResponse(text), nil
}

func formatAgyPrompt(msgs []ChatMessage, tools []ToolSpec) string {
	var sb strings.Builder
	if len(tools) > 0 {
		sb.WriteString("[AVAILABLE TOOLS]\nIf you need to call a tool, reply ONLY with a JSON object: {\"tool_calls\":[{\"id\":\"tc1\",\"name\":\"<tool>\",\"arguments\":{...}}]}\nOtherwise reply in plain text.\n")
		for _, t := range tools {
			b, _ := json.Marshal(t.Function.Parameters)
			fmt.Fprintf(&sb, "- %s: %s (params: %s)\n", t.Function.Name, t.Function.Description, string(b))
		}
		sb.WriteString("\n")
	}
	for _, m := range msgs {
		content := m.Content
		if len(m.ToolCalls) > 0 {
			tcJSON, _ := json.Marshal(m.ToolCalls)
			if content != "" {
				content += "\n"
			}
			content += "Tool calls: " + string(tcJSON)
		}
		fmt.Fprintf(&sb, "[%s]\n%s\n\n", strings.ToUpper(m.Role), content)
	}
	return sb.String()
}

func parseAgyResponse(text string) ChatResponse {
	trimmed := strings.TrimSpace(text)
	trimmed = strings.TrimPrefix(trimmed, "```json")
	trimmed = strings.TrimPrefix(trimmed, "```")
	trimmed = strings.TrimSuffix(trimmed, "```")
	trimmed = strings.TrimSpace(trimmed)

	var envelope struct {
		ToolCalls []struct {
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"tool_calls"`
	}
	if strings.HasPrefix(trimmed, "{") && json.Unmarshal([]byte(trimmed), &envelope) == nil && len(envelope.ToolCalls) > 0 {
		calls := make([]store.ToolCall, 0, len(envelope.ToolCalls))
		ts := time.Now().UnixNano()
		for i, tc := range envelope.ToolCalls {
			id := fmt.Sprintf("agy-%d-%d", ts, i+1)
			calls = append(calls, store.ToolCall{
				ID:   id,
				Type: "function",
				Function: store.ToolFunction{
					Name:      tc.Name,
					Arguments: string(tc.Arguments),
				},
			})
		}
		return ChatResponse{ToolCalls: calls}
	}
	return ChatResponse{Content: text}
}
