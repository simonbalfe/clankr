package codemode

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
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

type activeCall struct {
	ctx       context.Context
	allowlist []string
	call      ToolCaller
	mu        sync.Mutex
	calls     []ToolCallRecord
}

type workerdSidecar struct {
	mu           sync.Mutex
	workerdAddr  string
	callbackSrv  *http.Server
	cmd          *exec.Cmd
	tempDir      string
	active       map[string]*activeCall
	activeMu     sync.Mutex
	httpClient   *http.Client
}

var defaultSidecar = &workerdSidecar{
	active:     make(map[string]*activeCall),
	httpClient: &http.Client{Timeout: 45 * time.Second},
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

func findWorkerdBin() (string, error) {
	if env := strings.TrimSpace(os.Getenv("WORKERD_BIN")); env != "" {
		if _, err := os.Stat(env); err == nil {
			return env, nil
		}
	}
	if p, err := exec.LookPath("workerd"); err == nil {
		return p, nil
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidate := filepath.Join(home, ".local", "bin", "workerd")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("workerd binary not found (install workerd in PATH or set WORKERD_BIN)")
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

const dispatcherJS = `
export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (url.pathname === "/health") {
      return new Response("ok");
    }
    if (request.method !== "POST" || url.pathname !== "/exec") {
      return new Response("not found", { status: 404 });
    }
    const { id, code, token } = await request.json();
    const userModule = [
      "export default {",
      "  async fetch(req, env) {",
      "    const logs = [];",
      "    const console = {",
      "      log: (...a) => logs.push(a.map(x => typeof x === 'string' ? x : JSON.stringify(x)).join(' ')),",
      "      warn: (...a) => logs.push(a.map(x => typeof x === 'string' ? x : JSON.stringify(x)).join(' ')),",
      "      error: (...a) => logs.push(a.map(x => typeof x === 'string' ? x : JSON.stringify(x)).join(' ')),",
      "    };",
      "    const callHost = async (toolName, args) => {",
      "      const resp = await env.HOST.fetch('http://host/call', {",
      "        method: 'POST',",
      "        headers: { 'Content-Type': 'application/json', 'X-Call-Token': env.TOKEN },",
      "        body: JSON.stringify({ tool: String(toolName), args: args ?? {} }),",
      "      });",
      "      const text = await resp.text();",
      "      if (!resp.ok) throw new Error(text || ('tool call failed: ' + resp.status));",
      "      try { return JSON.parse(text); } catch { return text; }",
      "    };",
      "    const tools = new Proxy({}, {",
      "      get(_, prop) {",
      "        const name = String(prop);",
      "        if (name === 'call') return (t, a = {}) => callHost(t, a);",
      "        return (a = {}) => callHost(name, a);",
      "      }",
      "    });",
      "    try {",
      "      const value = await (async () => {",
      code,
      "      })();",
      "      return Response.json({ ok: true, value: value === undefined ? null : value, logs });",
      "    } catch (err) {",
      "      return Response.json({ ok: false, error: err && err.message ? err.message : String(err), logs }, { status: 400 });",
      "    }",
      "  }",
      "};",
    ].join("\n");

    const worker = env.LOADER.get(id, () => ({
      compatibilityDate: "2026-01-01",
      mainModule: "user.js",
      modules: { "user.js": userModule },
      globalOutbound: null,
      env: {
        HOST: env.HOST_CALLBACK,
        TOKEN: token,
      },
    }));
    return worker.getEntrypoint().fetch(new Request("http://isolate/run"));
  },
};
`

func (w *workerdSidecar) ensureStarted() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.workerdAddr != "" && w.cmd != nil && w.cmd.Process != nil && w.cmd.ProcessState == nil {
		return nil
	}

	bin, err := findWorkerdBin()
	if err != nil {
		return err
	}

	cbLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	cbAddr := cbLn.Addr().String()

	mux := http.NewServeMux()
	mux.HandleFunc("POST /call", w.handleToolCallback)
	w.callbackSrv = &http.Server{Handler: mux}
	go func() { _ = w.callbackSrv.Serve(cbLn) }()

	wPort, err := freePort()
	if err != nil {
		return err
	}
	wAddr := fmt.Sprintf("127.0.0.1:%d", wPort)

	dir, err := os.MkdirTemp("", "clankr-workerd-*")
	if err != nil {
		return err
	}
	w.tempDir = dir

	if err := os.WriteFile(filepath.Join(dir, "dispatcher.js"), []byte(dispatcherJS), 0o600); err != nil {
		return err
	}
	capnp := fmt.Sprintf(`using Workerd = import "/workerd/workerd.capnp";

const config :Workerd.Config = (
  services = [
    (name = "dispatcher", worker = .dispatcher),
    (name = "host", external = (address = "%s", http = ())),
  ],
  sockets = [
    (name = "http", address = "%s", http = (), service = "dispatcher"),
  ],
);

const dispatcher :Workerd.Worker = (
  modules = [
    (name = "dispatcher.js", esModule = embed "dispatcher.js"),
  ],
  compatibilityDate = "2026-01-01",
  bindings = [
    (name = "LOADER", workerLoader = ()),
    (name = "HOST_CALLBACK", service = "host"),
  ],
);
`, cbAddr, wAddr)
	cfgPath := filepath.Join(dir, "config.capnp")
	if err := os.WriteFile(cfgPath, []byte(capnp), 0o600); err != nil {
		return err
	}

	cmd := exec.Command(bin, "serve", "--experimental", cfgPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start workerd: %w", err)
	}
	w.cmd = cmd
	w.workerdAddr = wAddr

	healthURL := "http://" + wAddr + "/health"
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := w.httpClient.Get(healthURL)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	w.cmd = nil
	w.workerdAddr = ""
	return fmt.Errorf("workerd failed to become ready: %s", strings.TrimSpace(stderr.String()))
}

func (w *workerdSidecar) handleToolCallback(rw http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.Header.Get("X-Call-Token"))
	w.activeMu.Lock()
	ac := w.active[token]
	w.activeMu.Unlock()
	if ac == nil {
		http.Error(rw, "invalid call token", http.StatusUnauthorized)
		return
	}
	var in struct {
		Tool string          `json:"tool"`
		Args json.RawMessage `json:"args"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(rw, err.Error(), http.StatusBadRequest)
		return
	}
	if !IsToolAllowed(in.Tool, ac.allowlist) {
		http.Error(rw, fmt.Sprintf("tool %q is not in this bot's allowed_tools", in.Tool), http.StatusForbidden)
		return
	}
	if len(in.Args) == 0 {
		in.Args = json.RawMessage(`{}`)
	}
	callStart := time.Now()
	out, err := ac.call(ac.ctx, in.Tool, in.Args)
	rec := ToolCallRecord{Name: in.Tool, DurationMS: time.Since(callStart).Milliseconds()}
	if err != nil {
		rec.Error = err.Error()
	}
	ac.mu.Lock()
	ac.calls = append(ac.calls, rec)
	ac.mu.Unlock()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusBadGateway)
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	_, _ = rw.Write([]byte(out))
}

func Run(ctx context.Context, code string, allowlist []string, call ToolCaller) (Result, error) {
	if strings.TrimSpace(code) == "" {
		return Result{}, fmt.Errorf("code is required")
	}
	if err := defaultSidecar.ensureStarted(); err != nil {
		return Result{}, err
	}
	start := time.Now()
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	token := hex.EncodeToString(buf)
	ac := &activeCall{
		ctx:       ctx,
		allowlist: allowlist,
		call:      call,
	}
	defaultSidecar.activeMu.Lock()
	defaultSidecar.active[token] = ac
	defaultSidecar.activeMu.Unlock()
	defer func() {
		defaultSidecar.activeMu.Lock()
		delete(defaultSidecar.active, token)
		defaultSidecar.activeMu.Unlock()
	}()

	payload, _ := json.Marshal(map[string]string{
		"id":    "run-" + token,
		"code":  code,
		"token": token,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+defaultSidecar.workerdAddr+"/exec", bytes.NewReader(payload))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := defaultSidecar.httpClient.Do(req)
	if err != nil {
		return Result{Calls: ac.calls, DurationMS: time.Since(start).Milliseconds()}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)

	var out struct {
		OK    bool     `json:"ok"`
		Value any      `json:"value"`
		Error string   `json:"error"`
		Logs  []string `json:"logs"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Result{Calls: ac.calls, DurationMS: time.Since(start).Milliseconds()}, fmt.Errorf("workerd response (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	res := Result{
		Value:      out.Value,
		Logs:       out.Logs,
		Calls:      ac.calls,
		DurationMS: time.Since(start).Milliseconds(),
	}
	if !out.OK {
		return res, fmt.Errorf("%s", out.Error)
	}
	return res, nil
}
