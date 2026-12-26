package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type Previewer interface {
	Preview(ctx context.Context, botID string, port int) (string, error)
}

type Detacher interface {
	ExecDetached(ctx context.Context, botID, command string) (string, error)
}

type SBXProvider struct {
	BaseURL    string
	APIKey     string
	Image      string
	TimeoutSec int
	HTTP       *http.Client

	mu        sync.Mutex
	sandboxes map[string]string
}

func ResolveSBXKey() string {
	if k := strings.TrimSpace(os.Getenv("SBX_API_KEY")); k != "" {
		return k
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	candidates := []string{
		filepath.Join(home, ".config", "sbx", "key"),
	}
	if runtime.GOOS == "darwin" {
		candidates = append([]string{filepath.Join(home, "Library", "Application Support", "sbx", "key")}, candidates...)
	}
	for _, p := range candidates {
		if raw, err := os.ReadFile(p); err == nil {
			if k := strings.TrimSpace(string(raw)); k != "" {
				return k
			}
		}
	}
	return ""
}

func NewSBX(baseURL, apiKey, image string) *SBXProvider {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = strings.TrimSpace(os.Getenv("SBX_API_URL"))
	}
	if baseURL == "" {
		baseURL = "https://sbx.stannaz.uk/api"
	}
	baseURL = strings.TrimRight(baseURL, "/")
	if strings.TrimSpace(apiKey) == "" {
		apiKey = ResolveSBXKey()
	}
	return &SBXProvider{
		BaseURL:    baseURL,
		APIKey:     apiKey,
		Image:      strings.TrimSpace(image),
		TimeoutSec: 600,
		HTTP:       &http.Client{Timeout: 3 * time.Minute},
		sandboxes:  make(map[string]string),
	}
}

func (s *SBXProvider) sandboxName(botID string) string {
	return "clankr-" + safeID(botID)
}

func (s *SBXProvider) EnsureSandboxName(ctx context.Context, botID string) (string, error) {
	if _, err := s.ensureSandbox(ctx, botID); err != nil {
		return "", err
	}
	return s.sandboxName(botID), nil
}

func (s *SBXProvider) doJSON(ctx context.Context, method, path string, body any) (*http.Response, error) {
	if s.APIKey == "" {
		return nil, fmt.Errorf("SBX_API_KEY is not set and no saved sbx login key was found")
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.BaseURL+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return s.HTTP.Do(req)
}

func (s *SBXProvider) ensureSandbox(ctx context.Context, botID string) (string, error) {
	s.mu.Lock()
	if id, ok := s.sandboxes[botID]; ok && id != "" {
		s.mu.Unlock()
		return id, nil
	}
	s.mu.Unlock()

	payload := map[string]any{
		"name":        s.sandboxName(botID),
		"timeout_sec": s.TimeoutSec,
	}
	if s.Image != "" {
		payload["image"] = s.Image
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		resp, err := s.doJSON(ctx, http.MethodPost, "/v1/sandboxes", payload)
		if err != nil {
			return "", err
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated {
			var created struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(raw, &created); err != nil {
				return "", err
			}
			s.mu.Lock()
			s.sandboxes[botID] = created.ID
			s.mu.Unlock()
			return created.ID, nil
		}
		if resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusServiceUnavailable {
			lastErr = fmt.Errorf("sbx %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
			time.Sleep(1500 * time.Millisecond)
			continue
		}
		return "", fmt.Errorf("sbx create failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return "", lastErr
}

func (s *SBXProvider) Exec(ctx context.Context, botID, _ string, command string, timeout time.Duration) (ExecResult, error) {
	if strings.TrimSpace(command) == "" {
		return ExecResult{}, fmt.Errorf("command is required")
	}
	timeoutSec := int(timeout.Seconds())
	if timeoutSec <= 0 || timeoutSec > 120 {
		timeoutSec = 30
	}

	id, err := s.ensureSandbox(ctx, botID)
	if err != nil {
		return ExecResult{}, err
	}

	res, status, err := s.execOnce(ctx, id, command, timeoutSec)
	if err == nil {
		return res, nil
	}
	if status == http.StatusNotFound || status == http.StatusBadGateway {
		s.mu.Lock()
		delete(s.sandboxes, botID)
		s.mu.Unlock()
		id, err = s.ensureSandbox(ctx, botID)
		if err != nil {
			return ExecResult{}, err
		}
		res, _, err = s.execOnce(ctx, id, command, timeoutSec)
		return res, err
	}
	return ExecResult{}, err
}

func (s *SBXProvider) execOnce(ctx context.Context, sandboxID, command string, timeoutSec int) (ExecResult, int, error) {
	resp, err := s.doJSON(ctx, http.MethodPost, "/v1/sandboxes/"+sandboxID+"/exec", map[string]any{
		"cmd":         []string{"sh", "-lc", command},
		"cwd":         "/root",
		"timeout_sec": timeoutSec,
	})
	if err != nil {
		return ExecResult{}, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(resp.Body)
		return ExecResult{}, resp.StatusCode, fmt.Errorf("sbx exec failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var stdout, stderr strings.Builder
	exitCode := 0
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev struct {
			Type   string `json:"type"`
			Data   string `json:"data"`
			Base64 bool   `json:"base64"`
			Code   int    `json:"code"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		chunk := ev.Data
		if ev.Base64 {
			if dec, err := base64.StdEncoding.DecodeString(ev.Data); err == nil {
				chunk = string(dec)
			}
		}
		switch ev.Type {
		case "stdout":
			stdout.WriteString(chunk)
		case "stderr":
			stderr.WriteString(chunk)
		case "error":
			stderr.WriteString(chunk)
			if exitCode == 0 {
				exitCode = 1
			}
		case "exit":
			exitCode = ev.Code
		}
	}
	return ExecResult{
		Stdout:   truncateBytes(stdout.String(), maxOutputBytes),
		Stderr:   truncateBytes(stderr.String(), maxOutputBytes),
		ExitCode: exitCode,
	}, resp.StatusCode, scanner.Err()
}

func quotePOSIX(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func sbxPath(relPath string) string {
	clean := strings.TrimPrefix(filepath.Clean("/"+strings.TrimSpace(relPath)), "/")
	clean = strings.TrimPrefix(clean, "root/")
	if clean == "root" || clean == "." || clean == "" {
		return "/root"
	}
	return "/root/" + clean
}

func (s *SBXProvider) ReadFile(botID, workdir, relPath string) (string, error) {
	res, err := s.Exec(context.Background(), botID, workdir, "cat "+quotePOSIX(sbxPath(relPath)), 15*time.Second)
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", fmt.Errorf("read %s: %s", relPath, strings.TrimSpace(res.Stderr))
	}
	return res.Stdout, nil
}

func (s *SBXProvider) WriteFile(botID, workdir, relPath, content string) error {
	full := sbxPath(relPath)
	dir := filepath.Dir(full)
	enc := base64.StdEncoding.EncodeToString([]byte(content))
	cmd := fmt.Sprintf("mkdir -p %s && printf %%s %s | base64 -d > %s", quotePOSIX(dir), quotePOSIX(enc), quotePOSIX(full))
	res, err := s.Exec(context.Background(), botID, workdir, cmd, 15*time.Second)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("write %s: %s", relPath, strings.TrimSpace(res.Stderr))
	}
	return nil
}

func (s *SBXProvider) ListFiles(botID, workdir, relPath string) ([]string, error) {
	target := sbxPath(relPath)
	res, err := s.Exec(context.Background(), botID, workdir, "find "+quotePOSIX(target)+" -maxdepth 3 -mindepth 1 | head -n 200", 15*time.Second)
	if err != nil {
		return nil, err
	}
	lines := []string{}
	for _, ln := range strings.Split(strings.TrimSpace(res.Stdout), "\n") {
		ln = strings.TrimSpace(ln)
		if ln != "" {
			lines = append(lines, strings.TrimPrefix(ln, "/root/"))
		}
	}
	return lines, nil
}

func (s *SBXProvider) ExecDetached(ctx context.Context, botID, command string) (string, error) {
	if strings.TrimSpace(command) == "" {
		return "", fmt.Errorf("command is required")
	}
	id, err := s.ensureSandbox(ctx, botID)
	if err != nil {
		return "", err
	}
	resp, err := s.doJSON(ctx, http.MethodPost, "/v1/sandboxes/"+id+"/exec", map[string]any{
		"cmd":    []string{"sh", "-lc", command},
		"cwd":    "/root",
		"detach": true,
	})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("sbx detached exec failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &out); err == nil && out.ID != "" {
		return out.ID, nil
	}
	return strings.TrimSpace(string(raw)), nil
}

func (s *SBXProvider) Preview(ctx context.Context, botID string, port int) (string, error) {
	id, err := s.ensureSandbox(ctx, botID)
	if err != nil {
		return "", err
	}
	resp, err := s.doJSON(ctx, http.MethodPost, "/v1/sandboxes/"+id+"/preview", map[string]any{"port": port})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("sbx preview failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	return out.URL, nil
}

func (s *SBXProvider) Stop(botID string) error {
	s.mu.Lock()
	id, ok := s.sandboxes[botID]
	delete(s.sandboxes, botID)
	s.mu.Unlock()
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := s.doJSON(ctx, http.MethodPost, "/v1/sandboxes/"+id+"/stop", nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func (s *SBXProvider) Delete(ctx context.Context, botID string) error {
	s.mu.Lock()
	delete(s.sandboxes, botID)
	s.mu.Unlock()
	resp, err := s.doJSON(ctx, http.MethodDelete, "/v1/sandboxes/"+s.sandboxName(botID), nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func (s *SBXProvider) StopAll() {
	s.mu.Lock()
	ids := make([]string, 0, len(s.sandboxes))
	for k, id := range s.sandboxes {
		ids = append(ids, id)
		delete(s.sandboxes, k)
	}
	s.mu.Unlock()
	for _, id := range ids {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		resp, err := s.doJSON(ctx, http.MethodPost, "/v1/sandboxes/"+id+"/stop", nil)
		if err == nil {
			resp.Body.Close()
		}
		cancel()
	}
}
