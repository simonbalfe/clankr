package browser

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/simonbalfe/clankr/internal/sandbox"
)

type PageSummary struct {
	URL         string    `json:"url"`
	Title       string    `json:"title"`
	Text        string    `json:"text"`
	Interactive []Element `json:"interactive,omitempty"`
}

type Element struct {
	Tag      string `json:"tag"`
	Text     string `json:"text,omitempty"`
	Selector string `json:"selector"`
	Href     string `json:"href,omitempty"`
}

type Frame struct {
	ImageBase64 string `json:"image_base64"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
}

type Provider interface {
	Open(ctx context.Context, botID, targetURL string) (PageSummary, error)
	Snapshot(ctx context.Context, botID string) (PageSummary, error)
	Click(ctx context.Context, botID, selector string) (PageSummary, error)
	Type(ctx context.Context, botID, selector, text string, submit bool) (PageSummary, error)
	Eval(ctx context.Context, botID, expression string) (string, error)
	Screenshot(ctx context.Context, botID string, width, height int) (Frame, error)
	MouseClick(ctx context.Context, botID string, x, y, width, height int) (Frame, error)
	KeyInput(ctx context.Context, botID, text, key string, width, height int) (Frame, error)
	Scroll(ctx context.Context, botID string, deltaY, width, height int) (Frame, error)
}

func NewDefault(sbx sandbox.Provider) Provider {
	if cdp := strings.TrimSpace(os.Getenv("CLANKR_BROWSER_CDP_URL")); cdp != "" {
		return NewRemoteCDP(cdp)
	}
	if sbx != nil {
		return NewSandboxBrowser(sbx)
	}
	return nil
}

type SandboxBrowser struct {
	Sandbox sandbox.Provider
	mu      sync.Mutex
}

func NewSandboxBrowser(sbx sandbox.Provider) *SandboxBrowser {
	return &SandboxBrowser{Sandbox: sbx}
}

const cdpRunnerJS = `
const action = process.env.CLANKR_ACTION || "snapshot";
const targetUrl = process.env.CLANKR_URL || "";
const selector = process.env.CLANKR_SELECTOR || "";
const textVal = process.env.CLANKR_TEXT || "";
const submit = process.env.CLANKR_SUBMIT === "1";
const expr = process.env.CLANKR_EXPR || "";
const mouseX = Number(process.env.CLANKR_X || "0");
const mouseY = Number(process.env.CLANKR_Y || "0");
const keyName = process.env.CLANKR_KEY || "";
const deltaY = Number(process.env.CLANKR_DELTA_Y || "0");
const vpWidth = Math.max(320, Math.min(2560, Number(process.env.CLANKR_W || "1280")));
const vpHeight = Math.max(320, Math.min(2000, Number(process.env.CLANKR_H || "800")));
const cdpBase = process.env.CLANKR_CDP_BASE || "http://127.0.0.1:9222";

async function getWsUrl() {
  const res = await fetch(cdpBase + "/json/list");
  const list = await res.json();
  let page = list.find((t) => t.type === "page" && t.webSocketDebuggerUrl);
  if (!page) {
    const created = await (await fetch(cdpBase + "/json/new?about:blank", { method: "PUT" })).json();
    page = created;
  }
  return page.webSocketDebuggerUrl;
}

async function run() {
  const wsUrl = await getWsUrl();
  const ws = new WebSocket(wsUrl);
  await new Promise((resolve, reject) => {
    ws.addEventListener("open", resolve, { once: true });
    ws.addEventListener("error", reject, { once: true });
  });
  let nextId = 1;
  const pending = new Map();
  ws.addEventListener("message", (ev) => {
    const msg = JSON.parse(String(ev.data));
    if (msg.id && pending.has(msg.id)) {
      const { resolve, reject } = pending.get(msg.id);
      pending.delete(msg.id);
      if (msg.error) reject(new Error(msg.error.message || JSON.stringify(msg.error)));
      else resolve(msg.result);
    }
  });
  const send = (method, params = {}) =>
    new Promise((resolve, reject) => {
      const id = nextId++;
      const timer = setTimeout(() => {
        pending.delete(id);
        reject(new Error("CDP timeout on " + method));
      }, 15000);
      pending.set(id, {
        resolve: (v) => { clearTimeout(timer); resolve(v); },
        reject: (e) => { clearTimeout(timer); reject(e); },
      });
      ws.send(JSON.stringify({ id, method, params }));
    });
  const evalJS = async (expression) => {
    const r = await send("Runtime.evaluate", {
      expression,
      returnByValue: true,
      awaitPromise: true,
    });
    if (r.exceptionDetails) {
      throw new Error(r.exceptionDetails.text || "JS evaluation error");
    }
    return r.result ? r.result.value : undefined;
  };
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const snapshotJS = ` + "`" + `(() => {
    const clean = (s) => (s || "").replace(/\s+/g, " ").trim();
    const sel = (el) => {
      if (el.id) return "#" + CSS.escape(el.id);
      const name = el.getAttribute("name");
      if (name) return el.tagName.toLowerCase() + '[name="' + name.replace(/"/g, '\\"') + '"]';
      const aria = el.getAttribute("aria-label");
      if (aria) return el.tagName.toLowerCase() + '[aria-label="' + aria.replace(/"/g, '\\"') + '"]';
      const parent = el.parentElement;
      if (!parent) return el.tagName.toLowerCase();
      const idx = Array.from(parent.children).indexOf(el) + 1;
      return el.tagName.toLowerCase() + ":nth-child(" + idx + ")";
    };
    const interactive = Array.from(document.querySelectorAll("a[href],button,input,textarea,select,[role=button]"))
      .slice(0, 40)
      .map((el) => ({
        tag: el.tagName.toLowerCase(),
        text: clean(el.innerText || el.value || el.getAttribute("placeholder") || el.getAttribute("aria-label") || "").slice(0, 80),
        selector: sel(el),
        href: el.getAttribute("href") || undefined,
      }));
    return {
      url: location.href,
      title: document.title || "",
      text: clean(document.body ? document.body.innerText : "").slice(0, 6000),
      interactive,
    };
  })()` + "`" + `;

  await send("Page.enable");
  await send("Runtime.enable");
  await send("Emulation.setDeviceMetricsOverride", {
    width: vpWidth,
    height: vpHeight,
    deviceScaleFactor: 2,
    mobile: false,
  });

  const captureFrame = async () => {
    const meta = await evalJS("({ url: location.href, title: document.title || '' })");
    const shot = await send("Page.captureScreenshot", { format: "png" });
    return {
      image_base64: shot.data,
      url: (meta && meta.url) || "",
      title: (meta && meta.title) || "",
      width: vpWidth,
      height: vpHeight,
    };
  };

  if (action === "open") {
    await send("Page.navigate", { url: targetUrl });
    await sleep(1500);
    const snap = await evalJS(snapshotJS);
    console.log(JSON.stringify(snap));
  } else if (action === "open_frame") {
    await send("Page.navigate", { url: targetUrl });
    await sleep(1500);
    console.log(JSON.stringify(await captureFrame()));
  } else if (action === "screenshot") {
    console.log(JSON.stringify(await captureFrame()));
  } else if (action === "mouse_click") {
    await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: mouseX, y: mouseY });
    await send("Input.dispatchMouseEvent", { type: "mousePressed", x: mouseX, y: mouseY, button: "left", clickCount: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", x: mouseX, y: mouseY, button: "left", clickCount: 1 });
    await sleep(450);
    console.log(JSON.stringify(await captureFrame()));
  } else if (action === "key_input") {
    if (textVal) {
      await send("Input.insertText", { text: textVal });
    }
    if (keyName) {
      await send("Input.dispatchKeyEvent", { type: "keyDown", key: keyName });
      await send("Input.dispatchKeyEvent", { type: "keyUp", key: keyName });
    }
    await sleep(350);
    console.log(JSON.stringify(await captureFrame()));
  } else if (action === "scroll") {
    await send("Input.dispatchMouseEvent", { type: "mouseWheel", x: Math.round(vpWidth / 2), y: Math.round(vpHeight / 2), deltaX: 0, deltaY });
    await sleep(250);
    console.log(JSON.stringify(await captureFrame()));
  } else if (action === "click") {
    await evalJS("(() => { const el = document.querySelector(" + JSON.stringify(selector) + "); if (!el) throw new Error('element not found: ' + " + JSON.stringify(selector) + "); el.click(); return true; })()");
    await sleep(800);
    const snap = await evalJS(snapshotJS);
    console.log(JSON.stringify(snap));
  } else if (action === "type") {
    await evalJS("(() => { const el = document.querySelector(" + JSON.stringify(selector) + "); if (!el) throw new Error('element not found: ' + " + JSON.stringify(selector) + "); el.focus(); el.value = " + JSON.stringify(textVal) + "; el.dispatchEvent(new Event('input', { bubbles: true })); el.dispatchEvent(new Event('change', { bubbles: true })); if (" + (submit ? "true" : "false") + ") { if (el.form) el.form.requestSubmit ? el.form.requestSubmit() : el.form.submit(); else el.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })); } return true; })()");
    await sleep(800);
    const snap = await evalJS(snapshotJS);
    console.log(JSON.stringify(snap));
  } else if (action === "eval") {
    const val = await evalJS(expr);
    console.log(typeof val === "string" ? val : JSON.stringify(val));
  } else {
    const snap = await evalJS(snapshotJS);
    console.log(JSON.stringify(snap));
  }
  ws.close();
  process.exit(0);
}

run().catch((err) => {
  console.error(err && err.message ? err.message : String(err));
  process.exit(1);
});
`

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func (b *SandboxBrowser) ensureBrowser(ctx context.Context, botID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	check, err := b.Sandbox.Exec(ctx, botID, "", "curl -sf http://127.0.0.1:9222/json/version >/dev/null 2>&1 && echo READY || echo DOWN", 10*time.Second)
	if err != nil {
		return err
	}
	if strings.Contains(check.Stdout, "READY") {
		return nil
	}
	hasChrome, err := b.Sandbox.Exec(ctx, botID, "", "command -v chromium || command -v google-chrome || [ -x /usr/lib/chromium/chromium ] && echo OK || echo MISSING", 10*time.Second)
	if err != nil {
		return err
	}
	if strings.Contains(hasChrome.Stdout, "MISSING") {
		inst, err := b.Sandbox.Exec(ctx, botID, "", "DEBIAN_FRONTEND=noninteractive apt-get update -qq && apt-get install -y -qq --no-install-recommends chromium", 120*time.Second)
		if err != nil {
			return fmt.Errorf("install chromium: %w", err)
		}
		if inst.ExitCode != 0 {
			return fmt.Errorf("install chromium failed (%d): %s", inst.ExitCode, strings.TrimSpace(inst.Stderr))
		}
	}
	launchCmd := "CHROME=$(command -v chromium || command -v google-chrome || echo /usr/lib/chromium/chromium); exec \"$CHROME\" --headless=new --no-sandbox --disable-gpu --disable-dev-shm-usage --remote-debugging-port=9222 --user-data-dir=/tmp/clankr-chrome about:blank"
	if d, ok := b.Sandbox.(sandbox.Detacher); ok {
		if _, err := d.ExecDetached(ctx, botID, launchCmd); err != nil {
			return fmt.Errorf("launch headless browser: %w", err)
		}
	} else {
		_, err := b.Sandbox.Exec(ctx, botID, "", "nohup sh -lc "+shellQuote(launchCmd)+" >/tmp/clankr-chrome.log 2>&1 </dev/null &", 10*time.Second)
		if err != nil {
			return fmt.Errorf("launch headless browser: %w", err)
		}
	}
	waitRes, err := b.Sandbox.Exec(ctx, botID, "", "for i in $(seq 1 20); do curl -sf http://127.0.0.1:9222/json/version >/dev/null 2>&1 && echo READY && exit 0; sleep 0.3; done; echo TIMEOUT", 15*time.Second)
	if err != nil {
		return err
	}
	if !strings.Contains(waitRes.Stdout, "READY") {
		return fmt.Errorf("headless browser did not start on port 9222")
	}
	return nil
}

func (b *SandboxBrowser) runAction(ctx context.Context, botID string, env map[string]string) (string, error) {
	for attempt := 0; attempt < 2; attempt++ {
		if err := b.ensureBrowser(ctx, botID); err != nil {
			return "", err
		}
		if err := b.Sandbox.WriteFile(botID, "", ".clankr-cdp.mjs", cdpRunnerJS); err != nil {
			return "", err
		}
		var parts []string
		for k, v := range env {
			parts = append(parts, fmt.Sprintf("%s=%s", k, shellQuote(v)))
		}
		cmd := strings.Join(parts, " ") + " node /root/.clankr-cdp.mjs"
		res, err := b.Sandbox.Exec(ctx, botID, "", cmd, 30*time.Second)
		if err != nil {
			return "", err
		}
		if res.ExitCode == 0 {
			return strings.TrimSpace(res.Stdout), nil
		}
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		if attempt == 0 && (strings.Contains(msg, "timeout") || strings.Contains(msg, "ECONNREFUSED") || strings.Contains(msg, "CDP timeout")) {
			_, _ = b.Sandbox.Exec(ctx, botID, "", "pkill -f chromium || true", 5*time.Second)
			continue
		}
		return "", fmt.Errorf("browser action failed: %s", msg)
	}
	return "", fmt.Errorf("browser action failed after retry")
}

func (b *SandboxBrowser) Open(ctx context.Context, botID, targetURL string) (PageSummary, error) {
	raw, err := b.runAction(ctx, botID, map[string]string{"CLANKR_ACTION": "open", "CLANKR_URL": targetURL})
	if err != nil {
		return PageSummary{}, err
	}
	var out PageSummary
	return out, json.Unmarshal([]byte(raw), &out)
}

func (b *SandboxBrowser) Snapshot(ctx context.Context, botID string) (PageSummary, error) {
	raw, err := b.runAction(ctx, botID, map[string]string{"CLANKR_ACTION": "snapshot"})
	if err != nil {
		return PageSummary{}, err
	}
	var out PageSummary
	return out, json.Unmarshal([]byte(raw), &out)
}

func (b *SandboxBrowser) Click(ctx context.Context, botID, selector string) (PageSummary, error) {
	raw, err := b.runAction(ctx, botID, map[string]string{"CLANKR_ACTION": "click", "CLANKR_SELECTOR": selector})
	if err != nil {
		return PageSummary{}, err
	}
	var out PageSummary
	return out, json.Unmarshal([]byte(raw), &out)
}

func (b *SandboxBrowser) Type(ctx context.Context, botID, selector, text string, submit bool) (PageSummary, error) {
	sub := "0"
	if submit {
		sub = "1"
	}
	raw, err := b.runAction(ctx, botID, map[string]string{
		"CLANKR_ACTION":   "type",
		"CLANKR_SELECTOR": selector,
		"CLANKR_TEXT":     text,
		"CLANKR_SUBMIT":   sub,
	})
	if err != nil {
		return PageSummary{}, err
	}
	var out PageSummary
	return out, json.Unmarshal([]byte(raw), &out)
}

func (b *SandboxBrowser) Eval(ctx context.Context, botID, expression string) (string, error) {
	return b.runAction(ctx, botID, map[string]string{"CLANKR_ACTION": "eval", "CLANKR_EXPR": expression})
}

func clampVP(w, h int) (int, int) {
	if w < 320 {
		w = 1280
	}
	if h < 320 {
		h = 800
	}
	if w > 2560 {
		w = 2560
	}
	if h > 2000 {
		h = 2000
	}
	return w, h
}

func (b *SandboxBrowser) Screenshot(ctx context.Context, botID string, width, height int) (Frame, error) {
	w, h := clampVP(width, height)
	raw, err := b.runAction(ctx, botID, map[string]string{
		"CLANKR_ACTION": "screenshot",
		"CLANKR_W":      fmt.Sprintf("%d", w),
		"CLANKR_H":      fmt.Sprintf("%d", h),
	})
	if err != nil {
		return Frame{}, err
	}
	var out Frame
	return out, json.Unmarshal([]byte(raw), &out)
}

func (b *SandboxBrowser) MouseClick(ctx context.Context, botID string, x, y, width, height int) (Frame, error) {
	w, h := clampVP(width, height)
	raw, err := b.runAction(ctx, botID, map[string]string{
		"CLANKR_ACTION": "mouse_click",
		"CLANKR_X":      fmt.Sprintf("%d", x),
		"CLANKR_Y":      fmt.Sprintf("%d", y),
		"CLANKR_W":      fmt.Sprintf("%d", w),
		"CLANKR_H":      fmt.Sprintf("%d", h),
	})
	if err != nil {
		return Frame{}, err
	}
	var out Frame
	return out, json.Unmarshal([]byte(raw), &out)
}

func (b *SandboxBrowser) KeyInput(ctx context.Context, botID, text, key string, width, height int) (Frame, error) {
	w, h := clampVP(width, height)
	raw, err := b.runAction(ctx, botID, map[string]string{
		"CLANKR_ACTION": "key_input",
		"CLANKR_TEXT":   text,
		"CLANKR_KEY":    key,
		"CLANKR_W":      fmt.Sprintf("%d", w),
		"CLANKR_H":      fmt.Sprintf("%d", h),
	})
	if err != nil {
		return Frame{}, err
	}
	var out Frame
	return out, json.Unmarshal([]byte(raw), &out)
}

func (b *SandboxBrowser) Scroll(ctx context.Context, botID string, deltaY, width, height int) (Frame, error) {
	w, h := clampVP(width, height)
	raw, err := b.runAction(ctx, botID, map[string]string{
		"CLANKR_ACTION":  "scroll",
		"CLANKR_DELTA_Y": fmt.Sprintf("%d", deltaY),
		"CLANKR_W":       fmt.Sprintf("%d", w),
		"CLANKR_H":       fmt.Sprintf("%d", h),
	})
	if err != nil {
		return Frame{}, err
	}
	var out Frame
	return out, json.Unmarshal([]byte(raw), &out)
}

type RemoteCDPBrowser struct {
	BaseURL string
	HTTP    *http.Client
}

func NewRemoteCDP(baseURL string) *RemoteCDPBrowser {
	return &RemoteCDPBrowser{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		HTTP:    &http.Client{Timeout: 20 * time.Second},
	}
}

func (r *RemoteCDPBrowser) resolveWS(ctx context.Context) (string, error) {
	if strings.HasPrefix(r.BaseURL, "ws://") || strings.HasPrefix(r.BaseURL, "wss://") {
		return r.BaseURL, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.BaseURL+"/json/list", nil)
	if err != nil {
		return "", err
	}
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var targets []struct {
		Type                 string `json:"type"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&targets); err != nil {
		return "", err
	}
	for _, t := range targets {
		if t.Type == "page" && t.WebSocketDebuggerURL != "" {
			return t.WebSocketDebuggerURL, nil
		}
	}
	return "", fmt.Errorf("no open CDP page target at %s", r.BaseURL)
}

func (r *RemoteCDPBrowser) callCDP(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	wsURL, err := r.resolveWS(ctx)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(wsURL)
	if err != nil {
		return nil, err
	}
	addr := u.Host
	if !strings.Contains(addr, ":") {
		if u.Scheme == "wss" {
			addr += ":443"
		} else {
			addr += ":80"
		}
	}
	var conn net.Conn
	if u.Scheme == "wss" {
		conn, err = tls.Dial("tcp", addr, &tls.Config{ServerName: u.Hostname()})
	} else {
		conn, err = net.DialTimeout("tcp", addr, 10*time.Second)
	}
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	}

	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)
	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	handshake := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", path, u.Host, wsKey)
	if _, err := conn.Write([]byte(handshake)); err != nil {
		return nil, err
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		return nil, fmt.Errorf("cdp websocket upgrade failed: %s %v", strings.TrimSpace(statusLine), err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if line == "\r\n" {
			break
		}
	}

	payload, _ := json.Marshal(map[string]any{"id": 1, "method": method, "params": params})
	if err := writeWSFrame(conn, payload); err != nil {
		return nil, err
	}
	for {
		msg, err := readWSFrame(br)
		if err != nil {
			return nil, err
		}
		var env struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(msg, &env); err == nil && env.ID == 1 {
			if env.Error != nil {
				return nil, fmt.Errorf("cdp error: %s", env.Error.Message)
			}
			return env.Result, nil
		}
	}
}

func writeWSFrame(w io.Writer, payload []byte) error {
	var header []byte
	header = append(header, 0x81)
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, byte(0x80|n))
	case n < 65536:
		header = append(header, 0x80|126, byte(n>>8), byte(n))
	default:
		header = append(header, 0x80|127)
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(n))
		header = append(header, b[:]...)
	}
	mask := make([]byte, 4)
	_, _ = rand.Read(mask)
	header = append(header, mask...)
	masked := make([]byte, n)
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := w.Write(header); err != nil {
		return err
	}
	_, err := w.Write(masked)
	return err
}

func readWSFrame(r *bufio.Reader) ([]byte, error) {
	b0, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	_ = b0
	b1, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	masked := (b1 & 0x80) != 0
	length := uint64(b1 & 0x7f)
	if length == 126 {
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	} else if length == 127 {
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(r, mask[:]); err != nil {
			return nil, err
		}
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	if masked {
		for i := range buf {
			buf[i] ^= mask[i%4]
		}
	}
	return buf, nil
}

func (r *RemoteCDPBrowser) evalValue(ctx context.Context, expr string) (any, error) {
	raw, err := r.callCDP(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return nil, err
	}
	var out struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Result.Value, nil
}

func (r *RemoteCDPBrowser) Open(ctx context.Context, _, targetURL string) (PageSummary, error) {
	if _, err := r.callCDP(ctx, "Page.navigate", map[string]any{"url": targetURL}); err != nil {
		return PageSummary{}, err
	}
	time.Sleep(1200 * time.Millisecond)
	return r.Snapshot(ctx, "")
}

func (r *RemoteCDPBrowser) Snapshot(ctx context.Context, _ string) (PageSummary, error) {
	val, err := r.evalValue(ctx, `({url:location.href,title:document.title||"",text:(document.body?document.body.innerText:"").replace(/\s+/g," ").trim().slice(0,6000)})`)
	if err != nil {
		return PageSummary{}, err
	}
	b, _ := json.Marshal(val)
	var out PageSummary
	return out, json.Unmarshal(b, &out)
}

func (r *RemoteCDPBrowser) Click(ctx context.Context, _, selector string) (PageSummary, error) {
	selJSON, _ := json.Marshal(selector)
	if _, err := r.evalValue(ctx, fmt.Sprintf(`(()=>{const el=document.querySelector(%s);if(!el)throw new Error("not found");el.click();return true})()`, string(selJSON))); err != nil {
		return PageSummary{}, err
	}
	time.Sleep(600 * time.Millisecond)
	return r.Snapshot(ctx, "")
}

func (r *RemoteCDPBrowser) Type(ctx context.Context, _, selector, text string, _ bool) (PageSummary, error) {
	selJSON, _ := json.Marshal(selector)
	txtJSON, _ := json.Marshal(text)
	if _, err := r.evalValue(ctx, fmt.Sprintf(`(()=>{const el=document.querySelector(%s);if(!el)throw new Error("not found");el.focus();el.value=%s;el.dispatchEvent(new Event("input",{bubbles:true}));return true})()`, string(selJSON), string(txtJSON))); err != nil {
		return PageSummary{}, err
	}
	return r.Snapshot(ctx, "")
}

func (r *RemoteCDPBrowser) Eval(ctx context.Context, _, expression string) (string, error) {
	val, err := r.evalValue(ctx, expression)
	if err != nil {
		return "", err
	}
	if s, ok := val.(string); ok {
		return s, nil
	}
	b, _ := json.Marshal(val)
	return string(b), nil
}

func (r *RemoteCDPBrowser) Screenshot(ctx context.Context, _ string, width, height int) (Frame, error) {
	w, h := clampVP(width, height)
	_, _ = r.callCDP(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{"width": w, "height": h, "deviceScaleFactor": 2, "mobile": false})
	meta, _ := r.Snapshot(ctx, "")
	raw, err := r.callCDP(ctx, "Page.captureScreenshot", map[string]any{"format": "png"})
	if err != nil {
		return Frame{}, err
	}
	var shot struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &shot); err != nil {
		return Frame{}, err
	}
	return Frame{ImageBase64: shot.Data, URL: meta.URL, Title: meta.Title, Width: w, Height: h}, nil
}

func (r *RemoteCDPBrowser) MouseClick(ctx context.Context, botID string, x, y, width, height int) (Frame, error) {
	_, _ = r.callCDP(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mousePressed", "x": x, "y": y, "button": "left", "clickCount": 1})
	_, _ = r.callCDP(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mouseReleased", "x": x, "y": y, "button": "left", "clickCount": 1})
	time.Sleep(400 * time.Millisecond)
	return r.Screenshot(ctx, botID, width, height)
}

func (r *RemoteCDPBrowser) KeyInput(ctx context.Context, botID, text, key string, width, height int) (Frame, error) {
	if text != "" {
		_, _ = r.callCDP(ctx, "Input.insertText", map[string]any{"text": text})
	}
	if key != "" {
		_, _ = r.callCDP(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": key})
		_, _ = r.callCDP(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": key})
	}
	time.Sleep(300 * time.Millisecond)
	return r.Screenshot(ctx, botID, width, height)
}

func (r *RemoteCDPBrowser) Scroll(ctx context.Context, botID string, deltaY, width, height int) (Frame, error) {
	w, h := clampVP(width, height)
	_, _ = r.callCDP(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": w / 2, "y": h / 2, "deltaX": 0, "deltaY": deltaY})
	time.Sleep(200 * time.Millisecond)
	return r.Screenshot(ctx, botID, w, h)
}
