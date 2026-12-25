package auth

import (
	"bufio"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

type ProviderStatus struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
}

type LoginSession struct {
	Provider string `json:"provider"`
	URL      string `json:"url,omitempty"`
	Status   string `json:"status"`
	Message  string `json:"message,omitempty"`
}

type Manager struct {
	PiBin string

	mu     sync.Mutex
	active map[string]*exec.Cmd
}

var knownProviders = []struct {
	id    string
	label string
}{
	{id: "google-ai-ultra", label: "Google AI Ultra"},
	{id: "openai-codex", label: "OpenAI / Codex"},
	{id: "anthropic", label: "Anthropic / Claude"},
	{id: "github-copilot", label: "GitHub Copilot"},
}

var urlPattern = regexp.MustCompile(`https://[^\s]+`)

func NewManager(piBin string) *Manager {
	if piBin == "" {
		piBin = "pi"
	}
	return &Manager{
		PiBin:  piBin,
		active: make(map[string]*exec.Cmd),
	}
}

func (m *Manager) ListProviders(ctx context.Context) []ProviderStatus {
	out := make([]ProviderStatus, len(knownProviders))
	var wg sync.WaitGroup
	for i, p := range knownProviders {
		wg.Add(1)
		go func(idx int, id, label string) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(cctx, m.PiBin, "auth", "check", "--provider", id)
			raw, _ := cmd.CombinedOutput()
			status := strings.TrimSpace(string(raw))
			if status != "ready" && status != "invalid" && status != "not_ready" {
				status = "not_ready"
			}
			out[idx] = ProviderStatus{ID: id, Label: label, Status: status}
		}(i, p.id, p.label)
	}
	wg.Wait()
	return out
}

func (m *Manager) StartLogin(provider string) (LoginSession, error) {
	allowed := false
	for _, p := range knownProviders {
		if p.id == provider {
			allowed = true
			break
		}
	}
	if !allowed {
		return LoginSession{}, fmt.Errorf("unsupported provider: %s", provider)
	}

	m.mu.Lock()
	if prev, ok := m.active[provider]; ok && prev.Process != nil {
		_ = prev.Process.Kill()
	}
	cmd := exec.Command(m.PiBin, "auth", "login", provider)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.mu.Unlock()
		return LoginSession{}, err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		m.mu.Unlock()
		return LoginSession{}, fmt.Errorf("start pi auth login: %w", err)
	}
	m.active[provider] = cmd
	m.mu.Unlock()

	urlCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			line := sc.Text()
			if match := urlPattern.FindString(line); match != "" {
				select {
				case urlCh <- match:
				default:
				}
			}
		}
		_ = cmd.Wait()
		m.mu.Lock()
		if m.active[provider] == cmd {
			delete(m.active, provider)
		}
		m.mu.Unlock()
	}()

	select {
	case url := <-urlCh:
		return LoginSession{Provider: provider, URL: url, Status: "pending", Message: "Open the link to complete sign-in"}, nil
	case <-time.After(4 * time.Second):
		return LoginSession{Provider: provider, Status: "pending", Message: "Browser login started"}, nil
	}
}

func (m *Manager) Logout(ctx context.Context, provider string) error {
	cmd := exec.CommandContext(ctx, m.PiBin, "auth", "logout", provider)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("logout failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
