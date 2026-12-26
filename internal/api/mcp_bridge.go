package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/simonbalfe/clankr/internal/codemode"
	"github.com/simonbalfe/clankr/internal/tools"
)

func (s *Server) initLocalMCP() {
	if s.Sup == nil {
		return
	}
	if s.Sup.LocalMCPToken == "" {
		buf := make([]byte, 24)
		_, _ = rand.Read(buf)
		s.Sup.LocalMCPToken = hex.EncodeToString(buf)
	}
	if s.Sup.LocalMCPURL == "" {
		port := strings.TrimSpace(os.Getenv("PORT"))
		if port == "" {
			port = "8787"
		}
		s.Sup.LocalMCPURL = "http://127.0.0.1:" + port
	}
}

func (s *Server) handleBotMCP(w http.ResponseWriter, r *http.Request) {
	if s.Sup == nil || s.Sup.LocalMCPToken == "" {
		writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("mcp bridge unavailable"))
		return
	}
	authz := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(authz), []byte(s.Sup.LocalMCPToken)) != 1 {
		writeErr(w, http.StatusUnauthorized, fmt.Errorf("invalid mcp bearer token"))
		return
	}
	bot, err := s.Store.GetBot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("unknown bot"))
		return
	}

	var req struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"jsonrpc": "2.0",
			"id":      nil,
			"error":   map[string]any{"code": -32700, "message": err.Error()},
		})
		return
	}
	if strings.HasPrefix(req.Method, "notifications/") {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	reply := func(result any) {
		writeJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  result,
		})
	}
	fail := func(code int, msg string) {
		writeJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"error":   map[string]any{"code": code, "message": msg},
		})
	}

	switch req.Method {
	case "initialize":
		reply(map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "clankr", "version": "1.0.0"},
		})
	case "ping":
		reply(map[string]any{})
	case "tools/list":
		specs := s.Sup.Tools.Specs()
		mcpTools := make([]map[string]any, 0, len(specs))
		for _, sp := range specs {
			name := sp.Function.Name
			if name == "run_coding_task" {
				continue
			}
			if name != "code_exec" && name != "tools_search" && !codemode.IsToolAllowed(name, bot.AllowedTools) {
				continue
			}
			schema := sp.Function.Parameters
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			mcpTools = append(mcpTools, map[string]any{
				"name":        name,
				"description": sp.Function.Description,
				"inputSchema": schema,
			})
		}
		reply(map[string]any{"tools": mcpTools})
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			fail(-32602, err.Error())
			return
		}
		if len(params.Arguments) == 0 {
			params.Arguments = json.RawMessage(`{}`)
		}
		if params.Name != "code_exec" && params.Name != "tools_search" && !codemode.IsToolAllowed(params.Name, bot.AllowedTools) {
			reply(map[string]any{
				"content": []map[string]any{{"type": "text", "text": fmt.Sprintf("tool %q is not in this bot's allowed_tools", params.Name)}},
				"isError": true,
			})
			return
		}
		out, err := s.Sup.Tools.Execute(r.Context(), params.Name, params.Arguments, tools.API{Bot: bot})
		if err != nil {
			reply(map[string]any{
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
				"isError": true,
			})
			return
		}
		reply(map[string]any{
			"content": []map[string]any{{"type": "text", "text": out}},
		})
	default:
		fail(-32601, "method not found: "+req.Method)
	}
}
