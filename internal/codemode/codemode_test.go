package codemode

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestRunChainedToolsAndAllowlist(t *testing.T) {
	caller := func(_ context.Context, name string, args json.RawMessage) (string, error) {
		switch name {
		case "sandbox_list_files":
			return `["a.ts","b.ts","c.ts"]`, nil
		case "sandbox_read_file":
			var in struct {
				Path string `json:"path"`
			}
			_ = json.Unmarshal(args, &in)
			if in.Path == "b.ts" {
				return `{"content":"const throttle = 15;"}`, nil
			}
			return `{"content":"other"}`, nil
		default:
			return `{}`, nil
		}
	}

	res, err := Run(context.Background(), `
		const files = await tools.sandbox_list_files({ path: "src" });
		const contents = await Promise.all(files.map(f => tools.sandbox_read_file({ path: f })));
		console.log("checked", files.length);
		return contents.filter(c => c.content.includes("throttle")).length;
	`, []string{"sandbox_*"}, caller)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if res.Value != float64(1) {
		t.Fatalf("expected 1, got %#v", res.Value)
	}
	if len(res.Calls) != 4 {
		t.Fatalf("expected 4 tool calls, got %d", len(res.Calls))
	}
	if len(res.Logs) != 1 || res.Logs[0] != "checked 3" {
		t.Fatalf("unexpected logs: %#v", res.Logs)
	}

	_, err = Run(context.Background(), `return await tools.stripe_refund({ id: "ch_1" });`, []string{"sandbox_*"}, caller)
	if err == nil || !strings.Contains(err.Error(), "allowed_tools") {
		t.Fatalf("expected allowlist denial, got %v", err)
	}

	_, err = Run(context.Background(), `const r = await fetch("https://example.com"); return r.status;`, []string{"sandbox_*"}, caller)
	if err == nil {
		t.Fatalf("expected outbound fetch to be blocked by globalOutbound: null")
	}
}
