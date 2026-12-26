package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/simonbalfe/clankr/internal/actor"
	"github.com/simonbalfe/clankr/internal/auth"
	"github.com/simonbalfe/clankr/internal/compact"
	"github.com/simonbalfe/clankr/internal/store"
	"github.com/simonbalfe/clankr/internal/trace"
)

type Server struct {
	Store     *store.Store
	Tracer    *trace.Tracer
	Sup       *actor.Supervisor
	Auth      *auth.Manager
	StaticDir string
}

func (s *Server) Handler() http.Handler {
	s.initLocalMCP()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mcp/bots/{id}", s.handleBotMCP)
	mux.HandleFunc("POST /api/bots", s.handleCreateBot)
	mux.HandleFunc("GET /api/bots", s.handleListBots)
	mux.HandleFunc("PATCH /api/bots/{id}", s.handleUpdateBot)
	mux.HandleFunc("GET /api/providers", s.handleListProviders)
	mux.HandleFunc("GET /api/models", s.handleListModels)
	mux.HandleFunc("POST /api/providers/{name}/login", s.handleProviderLogin)
	mux.HandleFunc("POST /api/providers/{name}/logout", s.handleProviderLogout)
	mux.HandleFunc("GET /api/settings/keys", s.handleGetKeyStatus)
	mux.HandleFunc("PUT /api/settings/keys", s.handleSaveKeys)
	mux.HandleFunc("GET /api/credentials", s.handleListCredentials)
	mux.HandleFunc("PUT /api/credentials/{provider}", s.handleUpsertCredential)
	mux.HandleFunc("GET /api/mcp-servers", s.handleListMCPServers)
	mux.HandleFunc("PUT /api/mcp-servers/{name}", s.handleUpsertMCPServer)
	mux.HandleFunc("DELETE /api/mcp-servers/{name}", s.handleDeleteMCPServer)
	mux.HandleFunc("GET /api/skills", s.handleListSkills)
	mux.HandleFunc("PUT /api/skills/{name}", s.handleUpsertSkill)
	mux.HandleFunc("DELETE /api/skills/{name}", s.handleDeleteSkill)
	mux.HandleFunc("GET /api/telemetry", s.handleTelemetry)
	mux.HandleFunc("GET /api/traces", s.handleListTraces)
	mux.HandleFunc("GET /api/traces/{id}", s.handleGetTrace)
	mux.HandleFunc("GET /api/bots/{id}/threads", s.handleListThreads)
	mux.HandleFunc("GET /api/bots/{id}/runs", s.handleListBotRuns)
	mux.HandleFunc("POST /api/bots/{id}/runs", s.handleSubmitRun)
	mux.HandleFunc("GET /api/runs/{id}", s.handleGetRun)
	mux.HandleFunc("POST /api/tasks/{id}/approve", s.handleApproveTask)
	mux.HandleFunc("GET /api/bots/{id}/threads/{tid}/messages", s.handleListMessages)
	mux.HandleFunc("POST /api/bots/{id}/threads/{tid}/compact", s.handleCompact)
	mux.HandleFunc("GET /api/bots/{id}/events", s.handleEvents)
	mux.HandleFunc("GET /api/bots/{id}/webhooks", s.handleListWebhooks)
	mux.HandleFunc("POST /api/bots/{id}/webhooks", s.handleCreateWebhook)
	mux.HandleFunc("PATCH /api/webhooks/{id}", s.handleUpdateWebhook)
	mux.HandleFunc("DELETE /api/webhooks/{id}", s.handleDeleteWebhook)
	mux.HandleFunc("POST /api/webhooks/{id}", s.handleFireWebhook)
	mux.HandleFunc("POST /api/webhooks/{id}/test", s.handleTestWebhook)
	mux.HandleFunc("GET /api/bots/{id}/crons", s.handleListCrons)
	mux.HandleFunc("POST /api/bots/{id}/crons", s.handleCreateCron)
	mux.HandleFunc("PATCH /api/crons/{id}", s.handleUpdateCron)
	mux.HandleFunc("DELETE /api/crons/{id}", s.handleDeleteCron)
	mux.HandleFunc("POST /api/crons/{id}/run", s.handleRunCronNow)
	mux.HandleFunc("GET /api/rooms", s.handleListRooms)
	mux.HandleFunc("POST /api/rooms", s.handleCreateRoom)
	mux.HandleFunc("DELETE /api/rooms/{id}", s.handleDeleteRoom)
	mux.HandleFunc("POST /api/rooms/{id}/members", s.handleAddRoomMember)
	mux.HandleFunc("DELETE /api/rooms/{id}/members/{botId}", s.handleRemoveRoomMember)
	mux.HandleFunc("GET /api/rooms/{id}/messages", s.handleListRoomMessages)
	mux.HandleFunc("POST /api/rooms/{id}/messages", s.handlePostRoomMessage)
	mux.HandleFunc("GET /api/repos/namespaces", s.handleListNamespaces)
	mux.HandleFunc("GET /api/repos", s.handleListRepos)
	mux.HandleFunc("POST /api/repos", s.handleCreateRepo)
	mux.HandleFunc("GET /api/bots/{id}/browser/frame", s.handleBrowserFrame)
	mux.HandleFunc("POST /api/bots/{id}/browser/navigate", s.handleBrowserNavigate)
	mux.HandleFunc("POST /api/bots/{id}/browser/click", s.handleBrowserClick)
	mux.HandleFunc("POST /api/bots/{id}/browser/input", s.handleBrowserInput)
	mux.HandleFunc("POST /api/bots/{id}/browser/scroll", s.handleBrowserScroll)
	mux.HandleFunc("POST /api/bots/{id}/sandbox/exec", s.handleSandboxExec)
	mux.HandleFunc("GET /api/bots/{id}/pty", s.handleBotPTY)
	mux.HandleFunc("GET /api/sessions", s.handleListSessions)
	mux.HandleFunc("DELETE /api/sessions/stale", s.handleClearStaleSessions)
	mux.HandleFunc("GET /api/sessions/{id}", s.handleGetSession)
	mux.HandleFunc("POST /api/sessions/{id}/cancel", s.handleCancelSession)
	mux.HandleFunc("POST /api/sessions/{id}/steer", s.handleSteerSession)
	mux.HandleFunc("POST /api/sessions/{id}/permission", s.handleSessionPermission)

	if s.StaticDir != "" {
		fs := http.FileServer(http.Dir(s.StaticDir))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			p := filepath.Join(s.StaticDir, filepath.Clean(r.URL.Path))
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				fs.ServeHTTP(w, r)
				return
			}
			http.ServeFile(w, r, filepath.Join(s.StaticDir, "index.html"))
		})
	}
	return cors(mux)
}

func (s *Server) WebhookOnlyHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/webhooks/{id}", s.handleFireWebhook)
	return cors(mux)
}

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Webhook-Secret")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleCreateBot(w http.ResponseWriter, r *http.Request) {
	var in store.Bot
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if in.Name == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("name is required"))
		return
	}
	bot, err := s.Store.CreateBot(r.Context(), in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.Sup.Wake(bot.ID)
	writeJSON(w, http.StatusCreated, bot)
}

func (s *Server) handleListBots(w http.ResponseWriter, r *http.Request) {
	bots, err := s.Store.ListBots(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	type botView struct {
		store.Bot
		Status string `json:"status"`
	}
	out := make([]botView, 0, len(bots))
	for _, b := range bots {
		st := "idle"
		if s.Sup != nil {
			st = s.Sup.BotStatus(b.ID)
		}
		out = append(out, botView{Bot: b, Status: st})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpdateBot(w http.ResponseWriter, r *http.Request) {
	var in store.BotPatch
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	bot, err := s.Store.PatchBot(r.Context(), r.PathValue("id"), in)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, bot)
}

func (s *Server) handleGetKeyStatus(w http.ResponseWriter, r *http.Request) {
	check := func(provider, settingKey string) bool {
		if c, err := s.Store.GetCredential(r.Context(), provider); err == nil && c.Configured {
			return true
		}
		return s.Store.GetSetting(r.Context(), settingKey) != "" || os.Getenv(settingKey) != ""
	}
	writeJSON(w, http.StatusOK, map[string]bool{
		"openrouter": check("openrouter", "OPENROUTER_API_KEY"),
		"gemini":     check("gemini", "GEMINI_API_KEY"),
		"openai":     check("openai", "OPENAI_API_KEY"),
	})
}

func (s *Server) handleSaveKeys(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OpenRouterAPIKey string `json:"openrouter_api_key"`
		GeminiAPIKey     string `json:"gemini_api_key"`
		OpenAIAPIKey     string `json:"openai_api_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if in.OpenRouterAPIKey != "" {
		_ = s.Store.UpsertCredential(r.Context(), store.Credential{Provider: "openrouter", Secret: in.OpenRouterAPIKey})
	}
	if in.GeminiAPIKey != "" {
		_ = s.Store.UpsertCredential(r.Context(), store.Credential{Provider: "gemini", Secret: in.GeminiAPIKey})
	}
	if in.OpenAIAPIKey != "" {
		_ = s.Store.UpsertCredential(r.Context(), store.Credential{Provider: "openai", Secret: in.OpenAIAPIKey})
	}
	s.handleGetKeyStatus(w, r)
}

func (s *Server) handleListCredentials(w http.ResponseWriter, r *http.Request) {
	creds, err := s.Store.ListCredentials(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if creds == nil {
		creds = []store.Credential{}
	}
	writeJSON(w, http.StatusOK, creds)
}

func (s *Server) handleUpsertCredential(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind    string `json:"kind"`
		BaseURL string `json:"base_url"`
		Secret  string `json:"secret"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	prov := r.PathValue("provider")
	if err := s.Store.UpsertCredential(r.Context(), store.Credential{
		Provider: prov,
		Kind:     in.Kind,
		BaseURL:  in.BaseURL,
		Secret:   in.Secret,
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	cred, _ := s.Store.GetCredential(r.Context(), prov)
	writeJSON(w, http.StatusOK, cred)
}

func (s *Server) handleListProviders(w http.ResponseWriter, r *http.Request) {
	if s.Auth == nil {
		writeJSON(w, http.StatusOK, []auth.ProviderStatus{})
		return
	}
	writeJSON(w, http.StatusOK, s.Auth.ListProviders(r.Context()))
}

func (s *Server) handleProviderLogin(w http.ResponseWriter, r *http.Request) {
	if s.Auth == nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("auth manager not configured"))
		return
	}
	sess, err := s.Auth.StartLogin(r.PathValue("name"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleProviderLogout(w http.ResponseWriter, r *http.Request) {
	if s.Auth == nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("auth manager not configured"))
		return
	}
	if err := s.Auth.Logout(r.Context(), r.PathValue("name")); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (s *Server) handleListMCPServers(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListMCPServers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if list == nil {
		list = []store.MCPServer{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleUpsertMCPServer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL         string `json:"url"`
		BearerToken string `json:"bearer_token"`
		Enabled     *bool  `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	name := r.PathValue("name")
	if err := s.Store.UpsertMCPServer(r.Context(), store.MCPServer{
		Name:        name,
		URL:         in.URL,
		BearerToken: in.BearerToken,
		Enabled:     enabled,
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	synced := s.Sup.SyncMCPTools(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "synced_tools": synced})
}

func (s *Server) handleDeleteMCPServer(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteMCPServer(r.Context(), r.PathValue("name")); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleListSkills(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListSkills(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if list == nil {
		list = []store.Skill{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleUpsertSkill(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Description string `json:"description"`
		Body        string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	name := r.PathValue("name")
	if err := s.Store.UpsertSkill(r.Context(), store.Skill{
		Name:        name,
		Description: in.Description,
		Body:        in.Body,
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": name, "status": "saved"})
}

func (s *Server) handleDeleteSkill(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteSkill(r.Context(), r.PathValue("name")); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleTelemetry(w http.ResponseWriter, r *http.Request) {
	botID := r.URL.Query().Get("bot_id")
	spans, err := s.Store.ListSpans(r.Context(), botID, 50)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if spans == nil {
		spans = []store.TelemetrySpan{}
	}
	var totalIn, totalOut int
	var totalMS int64
	var errorsCount int
	for _, sp := range spans {
		totalIn += sp.InputTokens
		totalOut += sp.OutputTokens
		totalMS += sp.LatencyMS
		if sp.Status == "error" {
			errorsCount++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary": map[string]any{
			"spans":         len(spans),
			"errors":        errorsCount,
			"input_tokens":  totalIn,
			"output_tokens": totalOut,
			"total_ms":      totalMS,
		},
		"spans": spans,
	})
}

func (s *Server) handleListTraces(w http.ResponseWriter, r *http.Request) {
	if s.Tracer == nil {
		writeJSON(w, http.StatusOK, []trace.TraceSummary{})
		return
	}
	list, err := s.Tracer.ListTraces(r.Context(), 30)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if list == nil {
		list = []trace.TraceSummary{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleGetTrace(w http.ResponseWriter, r *http.Request) {
	if s.Tracer == nil {
		writeJSON(w, http.StatusOK, []trace.Span{})
		return
	}
	spans, err := s.Tracer.GetTrace(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if spans == nil {
		spans = []trace.Span{}
	}
	writeJSON(w, http.StatusOK, spans)
}

func (s *Server) handleListThreads(w http.ResponseWriter, r *http.Request) {
	bot, err := s.Store.GetBot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	threads, err := s.Store.ListThreads(r.Context(), bot.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if threads == nil {
		threads = []store.Thread{}
	}
	writeJSON(w, http.StatusOK, threads)
}

func (s *Server) handleListBotRuns(w http.ResponseWriter, r *http.Request) {
	bot, err := s.Store.GetBot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	runs, err := s.Store.ListBotRuns(r.Context(), bot.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if runs == nil {
		runs = []store.Run{}
	}
	writeJSON(w, http.StatusOK, runs)
}

func (s *Server) handleSubmitRun(w http.ResponseWriter, r *http.Request) {
	bot, err := s.Store.GetBot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	var in struct {
		RequestID string `json:"request_id"`
		ThreadID  string `json:"thread_id"`
		Prompt    string `json:"prompt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	run, _, err := s.Sup.Submit(r.Context(), store.Run{
		RequestID: in.RequestID,
		BotID:     bot.ID,
		ThreadID:  in.ThreadID,
		Prompt:    in.Prompt,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	run, err := s.Store.GetRun(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	tasks, _ := s.Store.ListRunToolTasks(r.Context(), run.RequestID)
	if tasks == nil {
		tasks = []store.ToolTask{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run, "tool_tasks": tasks})
}

func (s *Server) handleApproveTask(w http.ResponseWriter, r *http.Request) {
	botID, err := s.Store.ApproveToolTask(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	s.Sup.Wake(botID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "resumed"})
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	tid := r.PathValue("tid")
	msgs, err := s.Store.ListMessages(r.Context(), tid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if msgs == nil {
		msgs = []store.Message{}
	}
	comp, _ := s.Store.LatestCompaction(r.Context(), tid)
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs, "latest_compaction": comp})
}

func (s *Server) handleCompact(w http.ResponseWriter, r *http.Request) {
	bot, err := s.Store.GetBot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	comp, did, err := compact.Run(r.Context(), s.Store, s.Sup.ClientForBot(bot), bot, r.PathValue("tid"), true, bot.Role)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"compacted": did, "compaction": comp})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	bot, err := s.Store.GetBot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, fmt.Errorf("streaming unsupported"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ch, unsub := s.Sup.Subscribe(bot.ID)
	defer unsub()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			b, _ := json.Marshal(ev)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Kind, string(b))
			flusher.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}
