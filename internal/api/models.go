package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
)

type ModelOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type modelCacheEntry struct {
	models  []ModelOption
	expires time.Time
}

var (
	modelCacheMu sync.Mutex
	modelCache   = make(map[string]modelCacheEntry)
)

func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	provider := strings.TrimSpace(r.URL.Query().Get("provider"))
	if provider == "" {
		provider = "openrouter"
	}

	modelCacheMu.Lock()
	if entry, ok := modelCache[provider]; ok && time.Now().Before(entry.expires) {
		modelCacheMu.Unlock()
		writeJSON(w, http.StatusOK, entry.models)
		return
	}
	modelCacheMu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var models []ModelOption
	switch provider {
	case "pi-acp":
		models = fetchPiModels(ctx)
	case "openrouter":
		models = fetchOpenRouterModels(ctx)
	case "gemini":
		key := ""
		if c, err := s.Store.GetCredential(ctx, "gemini"); err == nil && c.Secret != "" {
			key = c.Secret
		}
		if key == "" {
			key = os.Getenv("GEMINI_API_KEY")
		}
		models = fetchGeminiModels(ctx, key)
	case "openai":
		key := ""
		if c, err := s.Store.GetCredential(ctx, "openai"); err == nil && c.Secret != "" {
			key = c.Secret
		}
		if key == "" {
			key = os.Getenv("OPENAI_API_KEY")
		}
		models = fetchOpenAIModels(ctx, key)
	default:
		models = fetchAgyModels(ctx)
	}

	if len(models) > 0 {
		modelCacheMu.Lock()
		modelCache[provider] = modelCacheEntry{models: models, expires: time.Now().Add(10 * time.Minute)}
		modelCacheMu.Unlock()
	}
	writeJSON(w, http.StatusOK, models)
}

func fetchOpenRouterModels(ctx context.Context) []ModelOption {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://openrouter.ai/api/v1/models", nil)
	if err != nil {
		return fallbackOpenRouter()
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode >= 300 {
		return fallbackOpenRouter()
	}
	defer resp.Body.Close()
	var parsed struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || len(parsed.Data) == 0 {
		return fallbackOpenRouter()
	}
	out := make([]ModelOption, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		name := m.Name
		if name == "" {
			name = m.ID
		}
		out = append(out, ModelOption{ID: m.ID, Name: name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func fetchGeminiModels(ctx context.Context, apiKey string) []ModelOption {
	if apiKey == "" {
		return fallbackGemini()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://generativelanguage.googleapis.com/v1beta/models?pageSize=200", nil)
	if err != nil {
		return fallbackGemini()
	}
	req.Header.Set("x-goog-api-key", apiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode >= 300 {
		return fallbackGemini()
	}
	defer resp.Body.Close()
	var parsed struct {
		Models []struct {
			Name                       string   `json:"name"`
			DisplayName                string   `json:"displayName"`
			SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || len(parsed.Models) == 0 {
		return fallbackGemini()
	}
	var out []ModelOption
	for _, m := range parsed.Models {
		supportsChat := false
		for _, meth := range m.SupportedGenerationMethods {
			if meth == "generateContent" {
				supportsChat = true
				break
			}
		}
		if !supportsChat {
			continue
		}
		id := strings.TrimPrefix(m.Name, "models/")
		name := m.DisplayName
		if name == "" {
			name = id
		}
		out = append(out, ModelOption{ID: id, Name: name})
	}
	if len(out) == 0 {
		return fallbackGemini()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func fetchOpenAIModels(ctx context.Context, apiKey string) []ModelOption {
	fallback := []ModelOption{
		{ID: "gpt-4.1", Name: "GPT-4.1"},
		{ID: "gpt-4.1-mini", Name: "GPT-4.1 Mini"},
		{ID: "gpt-4.1-nano", Name: "GPT-4.1 Nano"},
		{ID: "o4-mini", Name: "o4-mini"},
		{ID: "o3", Name: "o3"},
		{ID: "gpt-4o", Name: "GPT-4o"},
	}
	if apiKey == "" {
		return fallback
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.openai.com/v1/models", nil)
	if err != nil {
		return fallback
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode >= 300 {
		return fallback
	}
	defer resp.Body.Close()
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || len(parsed.Data) == 0 {
		return fallback
	}
	var out []ModelOption
	for _, m := range parsed.Data {
		if strings.HasPrefix(m.ID, "gpt-") || strings.HasPrefix(m.ID, "o1") || strings.HasPrefix(m.ID, "o3") || strings.HasPrefix(m.ID, "o4") {
			out = append(out, ModelOption{ID: m.ID, Name: m.ID})
		}
	}
	if len(out) == 0 {
		return fallback
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func fetchPiModels(ctx context.Context) []ModelOption {
	fallback := []ModelOption{
		{ID: "google-ai-ultra/gemini-4-neon", Name: "google-ai-ultra/gemini-4-neon"},
		{ID: "google-ai-ultra/gemini-4-carbon", Name: "google-ai-ultra/gemini-4-carbon"},
		{ID: "google-ai-ultra/gemini-4-hydrogen", Name: "google-ai-ultra/gemini-4-hydrogen"},
		{ID: "claude-bridge/claude-opus-5-5", Name: "claude-bridge/claude-opus-5-5"},
		{ID: "claude-bridge/claude-sonnet-5-5", Name: "claude-bridge/claude-sonnet-5-5"},
	}
	bin := os.Getenv("PI_BIN")
	if bin == "" {
		bin = "pi"
	}
	out, err := exec.CommandContext(ctx, bin, "--list-models").Output()
	if err != nil {
		return fallback
	}
	var models []ModelOption
	for i, line := range strings.Split(string(out), "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		id := fields[0] + "/" + fields[1]
		models = append(models, ModelOption{ID: id, Name: id})
	}
	if len(models) == 0 {
		return fallback
	}
	return models
}

func fetchAgyModels(ctx context.Context) []ModelOption {
	fallback := []ModelOption{
		{ID: "gemini-4-neon-medium", Name: "Gemini 4 Neon Medium"},
		{ID: "gemini-4-neon-high", Name: "Gemini 4 Neon High"},
		{ID: "gemini-4-carbon-high", Name: "Gemini 4 Carbon High"},
		{ID: "gemini-4-hydrogen-medium", Name: "Gemini 4 Hydrogen Medium"},
	}
	bin := os.Getenv("AGY_BIN")
	if bin == "" {
		bin = "agy"
	}
	out, err := exec.CommandContext(ctx, bin, "models").Output()
	if err != nil {
		return fallback
	}
	var models []ModelOption
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.Split(line, "\t")
		id := strings.TrimSpace(parts[0])
		if id == "" || strings.HasPrefix(id, "Fetching") || strings.Contains(id, " ") {
			continue
		}
		name := id
		if len(parts) > 1 && strings.TrimSpace(parts[1]) != "" {
			name = strings.TrimSpace(parts[1])
		}
		models = append(models, ModelOption{ID: id, Name: name})
	}
	if len(models) == 0 {
		return fallback
	}
	return models
}

func fallbackOpenRouter() []ModelOption {
	return []ModelOption{
		{ID: "anthropic/claude-sonnet-4", Name: "Claude Sonnet 4"},
		{ID: "openai/gpt-4.1", Name: "GPT-4.1"},
		{ID: "google/gemini-2.5-pro", Name: "Gemini 2.5 Pro"},
		{ID: "x-ai/grok-3", Name: "Grok 3"},
		{ID: "deepseek/deepseek-r1", Name: "DeepSeek R1"},
	}
}

func fallbackGemini() []ModelOption {
	return []ModelOption{
		{ID: "gemini-2.5-flash", Name: "Gemini 2.5 Flash"},
		{ID: "gemini-2.5-pro", Name: "Gemini 2.5 Pro"},
		{ID: "gemini-2.0-flash", Name: "Gemini 2.0 Flash"},
	}
}
