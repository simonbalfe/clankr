package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSBXProviderProtocol(t *testing.T) {
	stopped := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sbx_test_key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "sbx-n1-abc123", "state": "running"})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes/sbx-n1-abc123/exec":
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = w.Write([]byte(`{"type":"stdout","data":"42\n"}` + "\n" + `{"type":"exit","code":0}` + "\n"))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes/sbx-n1-abc123/preview":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"url": "https://preview.sbx.stannaz.uk/abc"})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandboxes/sbx-n1-abc123/stop":
			stopped = true
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "saving"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	sbx := NewSBX(srv.URL, "sbx_test_key", "")
	res, err := sbx.Exec(context.Background(), "bot-1", "", "python3 -c 'print(6*7)'", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 0 || strings.TrimSpace(res.Stdout) != "42" {
		t.Fatalf("expected 42, got %+v", res)
	}
	previewURL, err := sbx.Preview(context.Background(), "bot-1", 3000)
	if err != nil || !strings.Contains(previewURL, "preview.sbx.stannaz.uk") {
		t.Fatalf("unexpected preview: %q err=%v", previewURL, err)
	}
	if err := sbx.Stop("bot-1"); err != nil || !stopped {
		t.Fatalf("expected stop call, stopped=%v err=%v", stopped, err)
	}
}

func TestSBXLiveIntegration(t *testing.T) {
	if os.Getenv("CLANKR_TEST_SBX_LIVE") != "1" {
		t.Skip("set CLANKR_TEST_SBX_LIVE=1 to run live sbx microVM test")
	}
	sbx := NewSBX("", "", "")
	if sbx.APIKey == "" {
		t.Fatal("no SBX_API_KEY or saved sbx key found")
	}
	botID := fmt.Sprintf("livecheck-%d", time.Now().Unix())
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := sbx.Delete(ctx, botID); err != nil {
			t.Errorf("cleanup delete failed: %v", err)
		}
	}()

	start := time.Now()
	if err := sbx.WriteFile(botID, "", "hello.py", "print(6 * 7)\n"); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	bootAndWrite := time.Since(start)

	got, err := sbx.ReadFile(botID, "", "hello.py")
	if err != nil || strings.TrimSpace(got) != "print(6 * 7)" {
		t.Fatalf("read mismatch: %q err=%v", got, err)
	}

	execStart := time.Now()
	res, err := sbx.Exec(context.Background(), botID, "", "python3 /root/hello.py && uname -a && env", 30*time.Second)
	if err != nil {
		t.Fatalf("exec failed: %v", err)
	}
	execDur := time.Since(execStart)
	if res.ExitCode != 0 {
		t.Fatalf("non-zero exit %d: stderr=%s", res.ExitCode, res.Stderr)
	}
	lines := strings.Split(strings.TrimSpace(res.Stdout), "\n")
	if len(lines) < 2 || strings.TrimSpace(lines[0]) != "42" {
		t.Fatalf("expected first line 42, got %q", res.Stdout)
	}
	if strings.Contains(res.Stdout, "OPENROUTER_API_KEY") || strings.Contains(res.Stdout, "S3_SECRET_ACCESS_KEY") || strings.Contains(res.Stdout, "SBX_API_KEY") {
		t.Fatalf("host secret leaked into sandbox env")
	}
	t.Logf("sbx live ok: boot+write=%s exec=%s kernel=%s", bootAndWrite.Round(time.Millisecond), execDur.Round(time.Millisecond), lines[1])
}
