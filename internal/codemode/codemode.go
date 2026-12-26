package codemode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/fastschema/qjs"
)

type ToolCaller func(ctx context.Context, name string, args json.RawMessage) (string, error)

type ToolCallRecord struct {
	Name       string `json:"name"`
	DurationMS int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

type Result struct {
	Value      any              `json:"result"`
	Logs       []string         `json:"logs,omitempty"`
	Calls      []ToolCallRecord `json:"calls,omitempty"`
	DurationMS int64            `json:"duration_ms"`
}

func IsToolAllowed(name string, allowlist []string) bool {
	if name == "" || name == "code_exec" {
		return false
	}
	if len(allowlist) == 0 {
		return true
	}
	for _, pat := range allowlist {
		p := strings.TrimSpace(pat)
		if p == "" {
			continue
		}
		if p == "*" || p == name {
			return true
		}
		if strings.HasSuffix(p, "*") && strings.HasPrefix(name, strings.TrimSuffix(p, "*")) {
			return true
		}
	}
	return false
}

func Run(ctx context.Context, code string, allowlist []string, call ToolCaller) (Result, error) {
	if strings.TrimSpace(code) == "" {
		return Result{}, fmt.Errorf("code is required")
	}
	start := time.Now()
	var stdout, stderr bytes.Buffer
	rt, err := qjs.New(qjs.Option{
		DisableFilesystem: true,
		MemoryLimit:       64 * 1024 * 1024,
		MaxExecutionTime:  30000,
		Context:           ctx,
		Stdout:            &stdout,
		Stderr:            &stderr,
	})
	if err != nil {
		return Result{}, fmt.Errorf("init wasm isolate: %w", err)
	}
	defer rt.Close()

	var mu sync.Mutex
	var logs []string
	var calls []ToolCallRecord

	qctx := rt.Context()
	qctx.SetFunc("__clankr_log", func(this *qjs.This) (*qjs.Value, error) {
		parts := make([]string, 0, len(this.Args()))
		for _, a := range this.Args() {
			parts = append(parts, a.String())
		}
		mu.Lock()
		logs = append(logs, strings.Join(parts, " "))
		mu.Unlock()
		return this.Context().NewUndefined(), nil
	})
	qctx.SetFunc("__clankr_call", func(this *qjs.This) (*qjs.Value, error) {
		args := this.Args()
		if len(args) < 1 {
			return nil, fmt.Errorf("tool name is required")
		}
		toolName := strings.TrimSpace(args[0].String())
		if !IsToolAllowed(toolName, allowlist) {
			return nil, fmt.Errorf("tool %q is not in this bot's allowed_tools", toolName)
		}
		rawArgs := "{}"
		if len(args) >= 2 {
			if s := strings.TrimSpace(args[1].String()); s != "" && s != "undefined" {
				rawArgs = s
			}
		}
		callStart := time.Now()
		out, err := call(ctx, toolName, json.RawMessage(rawArgs))
		rec := ToolCallRecord{Name: toolName, DurationMS: time.Since(callStart).Milliseconds()}
		if err != nil {
			rec.Error = err.Error()
		}
		mu.Lock()
		calls = append(calls, rec)
		mu.Unlock()
		if err != nil {
			return nil, err
		}
		return this.Context().NewString(out), nil
	})

	wrapped := fmt.Sprintf(`
const console = {
  log: (...a) => __clankr_log(...a.map(x => typeof x === "string" ? x : JSON.stringify(x))),
  warn: (...a) => __clankr_log(...a.map(x => typeof x === "string" ? x : JSON.stringify(x))),
  error: (...a) => __clankr_log(...a.map(x => typeof x === "string" ? x : JSON.stringify(x))),
};
const tools = new Proxy({}, {
  get(_, prop) {
    const name = String(prop);
    if (name === "call") {
      return async (toolName, args = {}) => {
        const raw = __clankr_call(String(toolName), JSON.stringify(args ?? {}));
        try { return JSON.parse(raw); } catch { return raw; }
      };
    }
    return async (args = {}) => {
      const raw = __clankr_call(name, JSON.stringify(args ?? {}));
      try { return JSON.parse(raw); } catch { return raw; }
    };
  }
});
(async () => {
%s
})().then(v => JSON.stringify({ ok: true, value: v === undefined ? null : v }))
`, code)

	val, err := qctx.Eval("codemode.js", qjs.Code(wrapped), qjs.FlagAsync())
	if err != nil {
		return Result{Logs: logs, Calls: calls, DurationMS: time.Since(start).Milliseconds()}, err
	}
	defer val.Free()
	if val.IsPromise() {
		resolved, err := val.Await()
		if err != nil {
			return Result{Logs: logs, Calls: calls, DurationMS: time.Since(start).Milliseconds()}, err
		}
		defer resolved.Free()
		val = resolved
	}

	var env struct {
		OK    bool `json:"ok"`
		Value any  `json:"value"`
	}
	rawStr := strings.TrimSpace(val.String())
	if err := json.Unmarshal([]byte(rawStr), &env); err == nil && env.OK {
		return Result{
			Value:      env.Value,
			Logs:       logs,
			Calls:      calls,
			DurationMS: time.Since(start).Milliseconds(),
		}, nil
	}
	return Result{
		Value:      rawStr,
		Logs:       logs,
		Calls:      calls,
		DurationMS: time.Since(start).Milliseconds(),
	}, nil
}
