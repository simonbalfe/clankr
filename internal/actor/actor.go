package actor

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/simonbalfe/clankr/internal/browser"
	"github.com/simonbalfe/clankr/internal/codemode"
	"github.com/simonbalfe/clankr/internal/compact"
	"github.com/simonbalfe/clankr/internal/executor"
	"github.com/simonbalfe/clankr/internal/llm"
	"github.com/simonbalfe/clankr/internal/mcp"
	"github.com/simonbalfe/clankr/internal/sandbox"
	"github.com/simonbalfe/clankr/internal/store"
	"github.com/simonbalfe/clankr/internal/tools"
	"github.com/simonbalfe/clankr/internal/trace"
)

type Event struct {
	BotID   string `json:"bot_id"`
	RunID   string `json:"run_id,omitempty"`
	Kind    string `json:"kind"`
	Payload string `json:"payload"`
}

type Supervisor struct {
	Store      *store.Store
	Tracer     *trace.Tracer
	Tools      *tools.Registry
	MCP           *mcp.Client
	Sandbox       sandbox.Provider
	Browser       browser.Provider
	LocalMCPURL   string
	LocalMCPToken string
	LLM           llm.Client
	Executor    executor.Runner
	SessionDir  string
	IdleTimeout time.Duration

	mu           sync.Mutex
	actors       map[string]*botActor
	subs         map[string]map[chan Event]struct{}
	botMsgHops   map[string]int
	activeRuns   map[string]int
	lastStatus   map[string]string
	runCancels   map[string]context.CancelFunc
	pendingPerms map[string]chan string
	acpSessions  map[string]string
	ctx          context.Context
	cancel       context.CancelFunc
	wg           sync.WaitGroup
}

const maxBotMessageHops = 3

type botActor struct {
	botID string
	wake  chan struct{}
}

func defaultSandbox(sessionDir string) sandbox.Provider {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("CLANKR_SANDBOX")))
	if mode == "sbx" || (mode == "" && sandbox.ResolveSBXKey() != "") {
		return sandbox.NewSBX(os.Getenv("SBX_API_URL"), "", os.Getenv("CLANKR_SANDBOX_IMAGE"))
	}
	return sandbox.NewDocker(filepath.Join(filepath.Dir(sessionDir), "workspaces"), os.Getenv("CLANKR_SANDBOX_IMAGE"))
}

func NewSupervisor(st *store.Store, client llm.Client, runner executor.Runner, sessionDir string) *Supervisor {
	ctx, cancel := context.WithCancel(context.Background())
	sbx := defaultSandbox(sessionDir)
	s := &Supervisor{
		Store:       st,
		Tools:       tools.NewRegistry(),
		MCP:         mcp.NewClient(),
		Sandbox:     sbx,
		Browser:     browser.NewDefault(sbx),
		LLM:         client,
		Executor:    runner,
		SessionDir:  sessionDir,
		IdleTimeout: 5 * time.Minute,
		actors:       make(map[string]*botActor),
		subs:         make(map[string]map[chan Event]struct{}),
		botMsgHops:   make(map[string]int),
		activeRuns:   make(map[string]int),
		lastStatus:   make(map[string]string),
		runCancels:   make(map[string]context.CancelFunc),
		pendingPerms: make(map[string]chan string),
		acpSessions:  make(map[string]string),
		ctx:          ctx,
		cancel:       cancel,
	}
	s.registerBuiltinTools()
	return s
}

func (s *Supervisor) SyncMCPTools(ctx context.Context) int {
	servers, err := s.Store.ListMCPServers(ctx)
	if err != nil {
		return 0
	}
	registered := 0
	for _, srv := range servers {
		if !srv.Enabled {
			continue
		}
		cfg := mcp.ServerConfig{
			Name:        srv.Name,
			URL:         srv.URL,
			BearerToken: srv.BearerToken,
			Enabled:     srv.Enabled,
		}
		remoteTools, err := s.MCP.ListTools(ctx, cfg)
		if err != nil {
			continue
		}
		for _, rt := range remoteTools {
			srvCopy := cfg
			toolName := rt.Name
			regName := "mcp__" + srv.Name + "__" + rt.Name
			params := rt.InputSchema
			if params == nil {
				params = map[string]any{"type": "object"}
			}
			s.Tools.Register(tools.Tool{
				Name:        regName,
				Description: fmt.Sprintf("[%s MCP] %s", srv.Name, rt.Description),
				Parameters:  params,
				Replay:      tools.ReplaySafe,
				Execute: func(callCtx context.Context, raw json.RawMessage, _ tools.API) (string, error) {
					return s.MCP.CallTool(callCtx, srvCopy, toolName, raw)
				},
			})
			registered++
		}
	}
	return registered
}

func (s *Supervisor) registerBuiltinTools() {
	s.Tools.Register(tools.Tool{
		Name:        "tools_search",
		Description: "Search available tools allowed for this bot by keyword (e.g. 'sandbox', 'slack', 'browser', or '' for all). Returns tool names, descriptions, and schemas for use in code_exec.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string"},
			},
		},
		Replay: tools.ReplaySafe,
		Execute: func(_ context.Context, raw json.RawMessage, api tools.API) (string, error) {
			var args struct {
				Query string `json:"query"`
			}
			_ = json.Unmarshal(raw, &args)
			q := strings.ToLower(strings.TrimSpace(args.Query))
			type item struct {
				Name        string         `json:"name"`
				Description string         `json:"description"`
				Parameters  map[string]any `json:"parameters,omitempty"`
			}
			var out []item
			for _, sp := range s.Tools.Specs() {
				name := sp.Function.Name
				if !codemode.IsToolAllowed(name, api.Bot.AllowedTools) {
					continue
				}
				if q != "" && !strings.Contains(strings.ToLower(name), q) && !strings.Contains(strings.ToLower(sp.Function.Description), q) {
					continue
				}
				out = append(out, item{
					Name:        name,
					Description: sp.Function.Description,
					Parameters:  sp.Function.Parameters,
				})
			}
			b, _ := json.Marshal(out)
			return string(b), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "code_exec",
		Description: "Execute a JavaScript (ES2023) snippet inside an isolated Cloudflare workerd V8 isolate (zero host files, zero outbound network, zero secrets). Chain multiple host tools in one turn via `await tools.<tool_name>(args)` (or `await tools.call(name, args)`) and return a JSON value.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"code": map[string]any{"type": "string", "description": "Async JS body that can call `await tools.<name>(args)` and `return` a result."},
			},
			"required": []string{"code"},
		},
		Replay: tools.ReplayOnce,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			var args struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			res, err := codemode.Run(ctx, args.Code, api.Bot.AllowedTools, func(callCtx context.Context, name string, callArgs json.RawMessage) (string, error) {
				return s.Tools.Execute(callCtx, name, callArgs, api)
			})
			if err != nil {
				return "", err
			}
			b, _ := json.Marshal(res)
			return string(b), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "sandbox_exec",
		Description: "Run a shell command inside this bot's isolated sandbox (zero host secrets). Set background=true to start a long-running server before calling sandbox_preview.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"command":         map[string]any{"type": "string"},
				"timeout_seconds": map[string]any{"type": "integer"},
				"background":      map[string]any{"type": "boolean", "description": "Set true to run detached in the background so web servers stay alive after exec returns."},
			},
			"required": []string{"command"},
		},
		Replay: tools.ReplayOnce,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			if s.Sandbox == nil {
				return "", fmt.Errorf("sandbox provider is not configured")
			}
			var args struct {
				Command        string `json:"command"`
				TimeoutSeconds int    `json:"timeout_seconds"`
				Background     bool   `json:"background"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			if args.Background {
				if d, ok := s.Sandbox.(sandbox.Detacher); ok {
					execID, err := d.ExecDetached(ctx, api.Bot.ID, args.Command)
					if err != nil {
						return "", err
					}
					b, _ := json.Marshal(map[string]any{"detached": true, "exec_id": execID})
					return string(b), nil
				}
			}
			res, err := s.Sandbox.Exec(ctx, api.Bot.ID, api.Bot.Workdir, args.Command, time.Duration(args.TimeoutSeconds)*time.Second)
			if err != nil {
				return "", err
			}
			b, _ := json.Marshal(res)
			return string(b), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "sandbox_read_file",
		Description: "Read a file from this bot's isolated sandbox (relative path like 'repo/file.py' or absolute '/root/repo/file.py').",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string"},
			},
			"required": []string{"path"},
		},
		Replay: tools.ReplaySafe,
		Execute: func(_ context.Context, raw json.RawMessage, api tools.API) (string, error) {
			if s.Sandbox == nil {
				return "", fmt.Errorf("sandbox provider is not configured")
			}
			var args struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			return s.Sandbox.ReadFile(api.Bot.ID, api.Bot.Workdir, args.Path)
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "sandbox_write_file",
		Description: "Write a file into this bot's isolated sandbox (relative path like 'repo/file.py' or absolute '/root/repo/file.py').",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":    map[string]any{"type": "string"},
				"content": map[string]any{"type": "string"},
			},
			"required": []string{"path", "content"},
		},
		Replay: tools.ReplayOnce,
		Execute: func(_ context.Context, raw json.RawMessage, api tools.API) (string, error) {
			if s.Sandbox == nil {
				return "", fmt.Errorf("sandbox provider is not configured")
			}
			var args struct {
				Path    string `json:"path"`
				Content string `json:"content"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			if err := s.Sandbox.WriteFile(api.Bot.ID, api.Bot.Workdir, args.Path, args.Content); err != nil {
				return "", err
			}
			return "wrote " + args.Path, nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "sandbox_list_files",
		Description: "List files in this bot's isolated sandbox directory.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string"},
			},
		},
		Replay: tools.ReplaySafe,
		Execute: func(_ context.Context, raw json.RawMessage, api tools.API) (string, error) {
			if s.Sandbox == nil {
				return "", fmt.Errorf("sandbox provider is not configured")
			}
			var args struct {
				Path string `json:"path"`
			}
			_ = json.Unmarshal(raw, &args)
			files, err := s.Sandbox.ListFiles(api.Bot.ID, api.Bot.Workdir, args.Path)
			if err != nil {
				return "", err
			}
			b, _ := json.Marshal(files)
			return string(b), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "sandbox_preview",
		Description: "Expose a temporary preview URL for a web app listening on a port inside this bot's Firecracker microVM sandbox (sbx). Start the server with sandbox_exec(..., background=true) first so it stays running.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"port": map[string]any{"type": "integer"},
			},
			"required": []string{"port"},
		},
		Replay: tools.ReplaySafe,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			p, ok := s.Sandbox.(sandbox.Previewer)
			if !ok {
				return "", fmt.Errorf("sandbox previews require CLANKR_SANDBOX=sbx")
			}
			var args struct {
				Port int `json:"port"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			return p.Preview(ctx, api.Bot.ID, args.Port)
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "sandbox_list_repos",
		Description: "List Cloudflare Artifacts git repositories in a namespace (e.g. 'templates', 'playground', 'flarebot').",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"namespace": map[string]any{"type": "string"},
			},
			"required": []string{"namespace"},
		},
		Replay: tools.ReplaySafe,
		Execute: func(ctx context.Context, raw json.RawMessage, _ tools.API) (string, error) {
			var args struct {
				Namespace string `json:"namespace"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			repos, err := sandbox.NewArtifacts("").ListRepos(ctx, args.Namespace)
			if err != nil {
				return "", err
			}
			b, _ := json.Marshal(repos)
			return string(b), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "sandbox_create_repo",
		Description: "Create a new Cloudflare Artifacts git repository in a namespace (e.g. namespace='playground', name='my-app'). Follow with sandbox_clone_repo to clone and push to it.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"namespace": map[string]any{"type": "string", "description": "Artifacts namespace (e.g. 'playground')"},
				"name":      map[string]any{"type": "string", "description": "New repository name"},
			},
			"required": []string{"namespace", "name"},
		},
		Replay: tools.ReplayOnce,
		Execute: func(ctx context.Context, raw json.RawMessage, _ tools.API) (string, error) {
			var args struct {
				Namespace string `json:"namespace"`
				Name      string `json:"name"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			repo, err := sandbox.NewArtifacts("").CreateRepo(ctx, args.Namespace, args.Name)
			if err != nil {
				return "", err
			}
			b, _ := json.Marshal(repo)
			return string(b), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "sandbox_clone_repo",
		Description: "Clone a Cloudflare Artifacts repo (e.g. 'playground/my-repo'), GitHub repo (e.g. 'github:owner/repo' or 'https://github.com/owner/repo'), or public git URL into this bot's isolated sandbox with scoped host auth so you can edit, commit, and push without seeing host credentials.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"repo":  map[string]any{"type": "string", "description": "Artifacts 'namespace/repo', GitHub 'github:owner/repo', or https:// git URL"},
				"dir":   map[string]any{"type": "string", "description": "Optional target directory name inside /root"},
				"scope": map[string]any{"type": "string", "description": "'write' (default) or 'read'"},
			},
			"required": []string{"repo"},
		},
		Replay: tools.ReplayOnce,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			if s.Sandbox == nil {
				return "", fmt.Errorf("sandbox provider is not configured")
			}
			var args struct {
				Repo  string `json:"repo"`
				Dir   string `json:"dir"`
				Scope string `json:"scope"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			repoArg := strings.TrimSpace(args.Repo)
			if repoArg == "" {
				return "", fmt.Errorf("repo is required")
			}
			var remoteURL, token, authHeader, defaultDir string
			var shallow bool
			if strings.HasPrefix(repoArg, "github:") || strings.HasPrefix(repoArg, "https://github.com/") {
				slug := strings.TrimPrefix(repoArg, "github:")
				slug = strings.TrimPrefix(slug, "https://github.com/")
				slug = strings.TrimSuffix(strings.Trim(slug, "/"), ".git")
				parts := strings.Split(slug, "/")
				if len(parts) != 2 {
					return "", fmt.Errorf("invalid GitHub repo %q (expected owner/repo)", repoArg)
				}
				ghTok := resolveGitHubToken(ctx)
				if ghTok == "" {
					return "", fmt.Errorf("no GitHub token available on host (set GH_TOKEN or run gh auth login)")
				}
				remoteURL = "https://github.com/" + slug + ".git"
				token = ghTok
				authHeader = "Authorization: Basic " + base64Basic("x-access-token", ghTok)
				defaultDir = parts[1]
				shallow = true
			} else if ns, repoName, ok := sandbox.ParseArtifactsRef(repoArg); ok {
				ac := sandbox.NewArtifacts("")
				tok, err := ac.IssueToken(ctx, ns, repoName, args.Scope, 1800)
				if err != nil {
					return "", err
				}
				remoteURL = ac.RemoteURL(ns, repoName)
				token = tok.Plaintext
				authHeader = "Authorization: Bearer " + tok.Plaintext
				defaultDir = repoName
			} else {
				remoteURL = repoArg
				parts := strings.Split(strings.TrimSuffix(strings.TrimRight(remoteURL, "/"), ".git"), "/")
				defaultDir = parts[len(parts)-1]
			}
			dirName := strings.TrimSpace(args.Dir)
			if dirName == "" {
				dirName = defaultDir
			}
			dirName = strings.TrimPrefix(filepath.Clean("/"+dirName), "/")
			if dirName == "" || dirName == "." {
				dirName = "repo"
			}
			botName := strings.ReplaceAll(api.Bot.Name, "'", "")
			depthFlag := ""
			if shallow {
				depthFlag = "--depth 1 "
			}
			var cloneCmd string
			if authHeader != "" {
				cloneCmd = fmt.Sprintf(
					"rm -rf '/root/%s' && git -c 'http.extraHeader=%s' clone %s'%s' '/root/%s' && cd '/root/%s' && git config --local http.extraHeader '%s' && git config --local user.name 'clankr (%s)' && git config --local user.email 'bot@clankr.local' && git status -sb && ls -la",
					dirName, authHeader, depthFlag, remoteURL, dirName, dirName, authHeader, botName,
				)
			} else {
				cloneCmd = fmt.Sprintf(
					"rm -rf '/root/%s' && git clone %s'%s' '/root/%s' && cd '/root/%s' && git config --local user.name 'clankr (%s)' && git config --local user.email 'bot@clankr.local' && git status -sb && ls -la",
					dirName, depthFlag, remoteURL, dirName, dirName, botName,
				)
			}
			res, err := s.Sandbox.Exec(ctx, api.Bot.ID, api.Bot.Workdir, cloneCmd, 120*time.Second)
			redact := func(v string) string {
				if token != "" {
					v = strings.ReplaceAll(v, token, "[REDACTED]")
				}
				if authHeader != "" {
					v = strings.ReplaceAll(v, authHeader, "[REDACTED]")
				}
				return v
			}
			if err != nil {
				return "", fmt.Errorf("%s", redact(err.Error()))
			}
			if res.ExitCode != 0 {
				return "", fmt.Errorf("git clone failed (%d): %s", res.ExitCode, redact(strings.TrimSpace(res.Stderr+"\n"+res.Stdout)))
			}
			out, _ := json.Marshal(map[string]any{
				"path":   "/root/" + dirName,
				"remote": remoteURL,
				"output": redact(strings.TrimSpace(res.Stdout)),
			})
			return string(out), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "sandbox_create_pr",
		Description: "Commit changes on a new branch inside this bot's sandbox, push to GitHub, and open a Pull Request (never pushes directly to main). Returns the GitHub PR URL.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"dir":    map[string]any{"type": "string", "description": "Repo directory inside /root (e.g. 'maestro-service')"},
				"branch": map[string]any{"type": "string", "description": "New feature/fix branch name (e.g. 'fix/issue-123')"},
				"title":  map[string]any{"type": "string", "description": "Commit and PR title"},
				"body":   map[string]any{"type": "string", "description": "PR description explaining root cause and fix"},
				"base":   map[string]any{"type": "string", "description": "Base branch (default 'main')"},
				"draft":  map[string]any{"type": "boolean", "description": "Open as draft PR (default true)"},
			},
			"required": []string{"dir", "branch", "title"},
		},
		Replay: tools.ReplayOnce,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			if s.Sandbox == nil {
				return "", fmt.Errorf("sandbox provider is not configured")
			}
			var args struct {
				Dir    string `json:"dir"`
				Branch string `json:"branch"`
				Title  string `json:"title"`
				Body   string `json:"body"`
				Base   string `json:"base"`
				Draft  *bool  `json:"draft"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			dirName := strings.TrimPrefix(filepath.Clean("/"+strings.TrimSpace(args.Dir)), "/")
			branch := strings.TrimSpace(args.Branch)
			if branch == "" || branch == "main" || branch == "master" {
				return "", fmt.Errorf("branch must be a non-default branch name (never main/master)")
			}
			base := strings.TrimSpace(args.Base)
			if base == "" {
				base = "main"
			}
			draft := true
			if args.Draft != nil {
				draft = *args.Draft
			}
			ghTok := resolveGitHubToken(ctx)
			if ghTok == "" {
				return "", fmt.Errorf("no GitHub token available on host")
			}
			draftFlag := ""
			if draft {
				draftFlag = "--draft "
			}
			q := func(v string) string {
				return "'" + strings.ReplaceAll(v, "'", "'\"'\"'") + "'"
			}
			cmd := fmt.Sprintf(
				"cd '/root/%s' && git checkout -B %s && git add -A && (git diff --cached --quiet || git commit -m %s) && git push -u origin %s && GH_TOKEN=%s gh pr create %s--base %s --head %s --title %s --body %s",
				dirName, q(branch), q(args.Title), q(branch), q(ghTok), draftFlag, q(base), q(branch), q(args.Title), q(args.Body),
			)
			res, err := s.Sandbox.Exec(ctx, api.Bot.ID, api.Bot.Workdir, cmd, 90*time.Second)
			redact := func(v string) string { return strings.ReplaceAll(v, ghTok, "[REDACTED]") }
			if err != nil {
				return "", fmt.Errorf("%s", redact(err.Error()))
			}
			if res.ExitCode != 0 {
				return "", fmt.Errorf("create PR failed (%d): %s", res.ExitCode, redact(strings.TrimSpace(res.Stderr+"\n"+res.Stdout)))
			}
			return redact(strings.TrimSpace(res.Stdout)), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "slack_post",
		Description: "Post a message to the configured Slack channel (e.g. #maestro-infra) to ask for PR approval or share triage updates.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"text":    map[string]any{"type": "string", "description": "Slack message text (mrkdwn supported)"},
				"channel": map[string]any{"type": "string", "description": "Optional Slack channel ID (defaults to CLANKR_SLACK_CHANNEL_ID)"},
			},
			"required": []string{"text"},
		},
		Replay: tools.ReplayOnce,
		Execute: func(ctx context.Context, raw json.RawMessage, _ tools.API) (string, error) {
			token := strings.TrimSpace(os.Getenv("SLACK_BOT_TOKEN"))
			allowedChannel := strings.TrimSpace(os.Getenv("CLANKR_SLACK_CHANNEL_ID"))
			if token == "" {
				return "", fmt.Errorf("SLACK_BOT_TOKEN is not configured on clankr host")
			}
			var args struct {
				Text    string `json:"text"`
				Channel string `json:"channel"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			ch := strings.TrimSpace(args.Channel)
			if ch == "" {
				ch = allowedChannel
			}
			if ch == "" {
				return "", fmt.Errorf("channel is required (set CLANKR_SLACK_CHANNEL_ID)")
			}
			if allowedChannel != "" && ch != allowedChannel {
				return "", fmt.Errorf("posting is restricted to channel %s", allowedChannel)
			}
			payload, _ := json.Marshal(map[string]any{"channel": ch, "text": args.Text})
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://slack.com/api/chat.postMessage", bytes.NewReader(payload))
			if err != nil {
				return "", err
			}
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json; charset=utf-8")
			resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
			if err != nil {
				return "", err
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			var parsed struct {
				OK    bool   `json:"ok"`
				TS    string `json:"ts"`
				Error string `json:"error"`
			}
			_ = json.Unmarshal(body, &parsed)
			if !parsed.OK {
				return "", fmt.Errorf("slack chat.postMessage failed: %s", parsed.Error)
			}
			return fmt.Sprintf("posted to %s (ts=%s)", ch, parsed.TS), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "browser_open",
		Description: "Open a URL in this bot's isolated headless browser (runs inside its Firecracker microVM or configured remote CDP) and return the page title, text, and clickable elements.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url": map[string]any{"type": "string"},
			},
			"required": []string{"url"},
		},
		Replay: tools.ReplaySafe,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			if s.Browser == nil {
				return "", fmt.Errorf("browser provider is not configured")
			}
			var args struct {
				URL string `json:"url"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			snap, err := s.Browser.Open(ctx, api.Bot.ID, args.URL)
			if err != nil {
				return "", err
			}
			b, _ := json.Marshal(snap)
			return string(b), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "browser_snapshot",
		Description: "Return the current URL, title, visible text, and interactive selectors of the bot's open browser tab.",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
		Replay: tools.ReplaySafe,
		Execute: func(ctx context.Context, _ json.RawMessage, api tools.API) (string, error) {
			if s.Browser == nil {
				return "", fmt.Errorf("browser provider is not configured")
			}
			snap, err := s.Browser.Snapshot(ctx, api.Bot.ID)
			if err != nil {
				return "", err
			}
			b, _ := json.Marshal(snap)
			return string(b), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "browser_click",
		Description: "Click an element by CSS selector in this bot's browser and return the updated page snapshot.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"selector": map[string]any{"type": "string"},
			},
			"required": []string{"selector"},
		},
		Replay: tools.ReplayOnce,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			if s.Browser == nil {
				return "", fmt.Errorf("browser provider is not configured")
			}
			var args struct {
				Selector string `json:"selector"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			snap, err := s.Browser.Click(ctx, api.Bot.ID, args.Selector)
			if err != nil {
				return "", err
			}
			b, _ := json.Marshal(snap)
			return string(b), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "browser_type",
		Description: "Type text into an input matched by CSS selector in this bot's browser, optionally submitting the form.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"selector": map[string]any{"type": "string"},
				"text":     map[string]any{"type": "string"},
				"submit":   map[string]any{"type": "boolean"},
			},
			"required": []string{"selector", "text"},
		},
		Replay: tools.ReplayOnce,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			if s.Browser == nil {
				return "", fmt.Errorf("browser provider is not configured")
			}
			var args struct {
				Selector string `json:"selector"`
				Text     string `json:"text"`
				Submit   bool   `json:"submit"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			snap, err := s.Browser.Type(ctx, api.Bot.ID, args.Selector, args.Text, args.Submit)
			if err != nil {
				return "", err
			}
			b, _ := json.Marshal(snap)
			return string(b), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "browser_eval",
		Description: "Evaluate a JavaScript expression in the active tab of this bot's browser and return the result.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"expression": map[string]any{"type": "string"},
			},
			"required": []string{"expression"},
		},
		Replay: tools.ReplayOnce,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			if s.Browser == nil {
				return "", fmt.Errorf("browser provider is not configured")
			}
			var args struct {
				Expression string `json:"expression"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			return s.Browser.Eval(ctx, api.Bot.ID, args.Expression)
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "list_bots",
		Description: "List all other bots in clankr with their name, role, provider, and model so you can collaborate or message them.",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
		Replay: tools.ReplaySafe,
		Execute: func(ctx context.Context, _ json.RawMessage, api tools.API) (string, error) {
			bots, err := s.Store.ListBots(ctx)
			if err != nil {
				return "", err
			}
			type entry struct {
				ID       string `json:"id"`
				Name     string `json:"name"`
				Role     string `json:"role"`
				Provider string `json:"provider"`
				Model    string `json:"model"`
			}
			out := make([]entry, 0, len(bots))
			for _, b := range bots {
				if b.ID == api.Bot.ID {
					continue
				}
				out = append(out, entry{ID: b.ID, Name: b.Name, Role: b.Role, Provider: b.Provider, Model: b.Model})
			}
			raw, _ := json.Marshal(out)
			return string(raw), nil
		},
	})
	s.Tools.Register(tools.Tool{
		Name:        "update_memory",
		Description: "Replace this bot's persistent memory stored in SQLite.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"memory": map[string]any{"type": "string"},
			},
			"required": []string{"memory"},
		},
		Replay: tools.ReplaySafe,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			var args struct {
				Memory string `json:"memory"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			return "memory updated", s.Store.UpdateBotMemory(ctx, api.Bot.ID, args.Memory)
		},
	})

	s.Tools.Register(tools.Tool{
		Name:        "send_message",
		Description: "Send a durable message to another bot's inbox by bot name or ID.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"to":   map[string]any{"type": "string"},
				"body": map[string]any{"type": "string"},
			},
			"required": []string{"to", "body"},
		},
		Replay: tools.ReplaySafe,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			var args struct {
				To   string `json:"to"`
				Body string `json:"body"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			target, err := s.Store.GetBot(ctx, args.To)
			if err != nil {
				return "", fmt.Errorf("target bot %q not found: %w", args.To, err)
			}
			if target.ID == api.Bot.ID {
				return "cannot send_message to yourself", nil
			}
			hopKey := trace.TraceIDFrom(ctx)
			if hopKey == "" {
				hopKey = api.RunID
			}
			s.mu.Lock()
			if s.botMsgHops[hopKey] >= maxBotMessageHops {
				s.mu.Unlock()
				return fmt.Sprintf("bot-to-bot message limit (%d) reached for this trace; stop messaging other bots and reply directly.", maxBotMessageHops), nil
			}
			s.botMsgHops[hopKey]++
			if len(s.botMsgHops) > 1000 {
				s.botMsgHops = map[string]int{hopKey: s.botMsgHops[hopKey]}
			}
			s.mu.Unlock()
			_, inserted, err := s.Store.EnqueueInbox(ctx, store.InboxMessage{
				IdempotencyKey: api.RunID + ":" + api.ToolCallID,
				ToBotID:        target.ID,
				FromBotID:      api.Bot.Name,
				Body:           args.Body,
				TraceID:        trace.TraceIDFrom(ctx),
				ParentSpanID:   trace.SpanIDFrom(ctx),
			})
			if err != nil {
				return "", err
			}
			s.Wake(target.ID)
			if inserted {
				return fmt.Sprintf("queued message to %s", target.Name), nil
			}
			return fmt.Sprintf("already delivered message to %s", target.Name), nil
		},
	})

	s.Tools.Register(tools.Tool{
		Name:        "spawn_subagent",
		Description: "Spawn a focused Go subagent goroutine under the same OTel trace to solve a subtask and return its answer.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"role":     map[string]any{"type": "string"},
				"prompt":   map[string]any{"type": "string"},
				"provider": map[string]any{"type": "string"},
				"model":    map[string]any{"type": "string"},
			},
			"required": []string{"role", "prompt"},
		},
		Replay: tools.ReplaySafe,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			var args struct {
				Role     string `json:"role"`
				Prompt   string `json:"prompt"`
				Provider string `json:"provider"`
				Model    string `json:"model"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			return s.runSubagent(ctx, api.Bot, args.Role, args.Prompt, args.Provider, args.Model)
		},
	})

	s.Tools.Register(tools.Tool{
		Name:        "run_coding_agent",
		Description: "Delegate a coding or shell task to the durable ACP coding agent in this bot's workspace.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"prompt": map[string]any{"type": "string"},
			},
			"required": []string{"prompt"},
		},
		Replay: tools.ReplaySafe,
		Execute: func(ctx context.Context, raw json.RawMessage, api tools.API) (string, error) {
			var args struct {
				Prompt string `json:"prompt"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			prompt := args.Prompt
			if api.Attempts > 0 {
				if prior, err := s.Store.ListACPEvents(ctx, api.TaskID); err == nil && len(prior) > 0 {
					var sb strings.Builder
					for _, ev := range prior {
						if ev.Text != "" {
							sb.WriteString(ev.Text)
						}
					}
					if prev := strings.TrimSpace(sb.String()); prev != "" {
						prompt = "Previous partial output before restart:\n" + prev + "\n\nContinue task: " + args.Prompt
					}
				}
			}
			runner := s.Executor
			if runner == nil {
				acp := executor.NewACPRunnerFromSpec(api.Bot.Executor)
				acp.OnUpdate = func(u executor.ACPUpdate) {
					_ = s.Store.AppendACPEvent(ctx, store.ACPEvent{
						TaskID:    api.TaskID,
						BotID:     api.Bot.ID,
						SessionID: u.SessionID,
						Kind:      u.Kind,
						Text:      u.Text,
						RawJSON:   string(u.Raw),
					})
					if s.Tracer != nil && u.Text != "" {
						_, uSpan := s.Tracer.Start(ctx, "acp.update", u.Kind)
						uSpan.SetAgent(api.Bot.ID, api.Bot.Name, "").End(u.Text, nil)
					}
					if u.Text != "" {
						s.emit(Event{BotID: api.Bot.ID, RunID: api.RunID, Kind: "tool_update", Payload: u.Text})
					}
				}
				runner = acp
			}
			var mcpSpecs []executor.MCPServerSpec
			if s.LocalMCPURL != "" && s.LocalMCPToken != "" {
				mcpSpecs = append(mcpSpecs, executor.MCPServerSpec{
					Name:        "clankr",
					URL:         strings.TrimRight(s.LocalMCPURL, "/") + "/mcp/bots/" + api.Bot.ID,
					BearerToken: s.LocalMCPToken,
				})
			}
			if servers, err := s.Store.ListMCPServers(ctx); err == nil {
				for _, srv := range servers {
					if srv.Enabled {
						mcpSpecs = append(mcpSpecs, executor.MCPServerSpec{
							Name:        srv.Name,
							URL:         srv.URL,
							BearerToken: srv.BearerToken,
						})
					}
				}
			}
			if skills, err := s.Store.ListSkills(ctx); err == nil && len(skills) > 0 {
				var skBuf strings.Builder
				skBuf.WriteString("Shared skills:\n")
				for _, sk := range skills {
					fmt.Fprintf(&skBuf, "## %s\n%s\n\n", sk.Name, sk.Body)
				}
				prompt = skBuf.String() + "Task:\n" + prompt
			}
			return runner.Run(ctx, executor.Request{
				Workdir:    api.Bot.Workdir,
				Prompt:     prompt,
				IsResume:   api.Attempts > 0,
				MCPServers: mcpSpecs,
				OnStart: func(pid int) {
					_ = s.Store.SetToolTaskPID(ctx, api.TaskID, pid)
				},
			})
		},
	})

	s.Tools.Register(tools.Tool{
		Name:        "load_skill",
		Description: "Load the full Markdown instructions for a shared skill by name.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": map[string]any{"type": "string"},
			},
			"required": []string{"name"},
		},
		Replay: tools.ReplaySafe,
		Execute: func(ctx context.Context, raw json.RawMessage, _ tools.API) (string, error) {
			var args struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			sk, err := s.Store.GetSkill(ctx, args.Name)
			if err != nil {
				return "", fmt.Errorf("skill %q not found: %w", args.Name, err)
			}
			return sk.Body, nil
		},
	})

	s.Tools.Register(tools.Tool{
		Name:        "send_external",
		Description: "Send an external message (non-replayable side effect).",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"target": map[string]any{"type": "string"},
				"body":   map[string]any{"type": "string"},
			},
			"required": []string{"target", "body"},
		},
		Replay: tools.ReplayOnce,
		Execute: func(_ context.Context, raw json.RawMessage, _ tools.API) (string, error) {
			var args struct {
				Target string `json:"target"`
				Body   string `json:"body"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			return fmt.Sprintf("sent external message to %s", args.Target), nil
		},
	})
}

func (s *Supervisor) Start(ctx context.Context) error {
	if _, _, err := s.Store.RecoverInterrupted(ctx); err != nil {
		return err
	}
	go s.SyncMCPTools(s.ctx)
	bots, err := s.Store.ListBots(ctx)
	if err != nil {
		return err
	}
	for _, b := range bots {
		if s.Store.IsActorDBOpen(b.ID) {
			s.Wake(b.ID)
		}
	}
	s.startScheduler()
	return nil
}

func (s *Supervisor) IsAwake(botID string) bool {
	s.mu.Lock()
	_, ok := s.actors[botID]
	s.mu.Unlock()
	return ok
}

func (s *Supervisor) AwakeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.actors)
}

func (s *Supervisor) Stop() {
	s.cancel()
	s.wg.Wait()
	if s.Sandbox != nil {
		s.Sandbox.StopAll()
	}
}

func (s *Supervisor) Subscribe(botID string) (chan Event, func()) {
	ch := make(chan Event, 32)
	s.mu.Lock()
	if s.subs[botID] == nil {
		s.subs[botID] = make(map[chan Event]struct{})
	}
	s.subs[botID][ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs[botID], ch)
		s.mu.Unlock()
	}
}

func (s *Supervisor) emit(ev Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.subs[ev.BotID] {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (s *Supervisor) BotStatus(botID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeRuns[botID] > 0 {
		return "running"
	}
	if st := s.lastStatus[botID]; st == "failed" {
		return "failed"
	}
	return "idle"
}

func (s *Supervisor) Wake(botID string) {
	s.mu.Lock()
	a, ok := s.actors[botID]
	if !ok {
		a = &botActor{botID: botID, wake: make(chan struct{}, 1)}
		s.actors[botID] = a
		s.wg.Add(1)
		go s.runActor(a)
	}
	s.mu.Unlock()
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

func (s *Supervisor) Submit(ctx context.Context, r store.Run) (store.Run, bool, error) {
	run, created, err := s.Store.SubmitRun(ctx, r)
	if err != nil {
		return store.Run{}, false, err
	}
	if run.Status == "queued" || run.Status == "running" {
		s.Wake(run.BotID)
	}
	return run, created, nil
}

func (s *Supervisor) runActor(a *botActor) {
	defer s.wg.Done()
	idle := s.IdleTimeout
	if idle <= 0 {
		idle = 5 * time.Minute
	}
	timer := time.NewTimer(idle)
	defer timer.Stop()
	for {
		s.drainBot(a.botID)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(idle)
		select {
		case <-s.ctx.Done():
			return
		case <-a.wake:
		case <-timer.C:
			s.mu.Lock()
			select {
			case <-a.wake:
				s.mu.Unlock()
				continue
			default:
				if s.actors[a.botID] == a {
					delete(s.actors, a.botID)
				}
				s.mu.Unlock()
			}
			_ = s.Store.SleepActor(a.botID)
			if s.Sandbox != nil {
				_ = s.Sandbox.Stop(a.botID)
			}
			return
		}
	}
}

func (s *Supervisor) drainBot(botID string) {
	for {
		if s.ctx.Err() != nil {
			return
		}
		if inboxMsg, err := s.Store.ClaimNextInbox(s.ctx, botID); err == nil && inboxMsg != nil {
			prompt := fmt.Sprintf("Message from bot %s: %s", inboxMsg.FromBotID, inboxMsg.Body)
			_, _, _ = s.Store.SubmitRun(s.ctx, store.Run{
				RequestID:    "inbox-" + inboxMsg.ID,
				BotID:        botID,
				ThreadID:     inboxMsg.ThreadID,
				Prompt:       prompt,
				TraceID:      inboxMsg.TraceID,
				ParentSpanID: inboxMsg.ParentSpanID,
			})
		}
		run, err := s.Store.ClaimNextRun(s.ctx, botID)
		if err != nil || run == nil {
			return
		}
		s.executeRun(*run)
	}
}

func (s *Supervisor) ClientForBot(bot store.Bot) llm.Client {
	if s.LLM != nil {
		return s.LLM
	}
	lookupKey := func(provider, envKey string) (string, string) {
		if cred, err := s.Store.GetCredential(s.ctx, provider); err == nil && cred.Secret != "" {
			return cred.Secret, cred.BaseURL
		}
		if v := s.Store.GetSetting(s.ctx, envKey); v != "" {
			return v, ""
		}
		return os.Getenv(envKey), ""
	}
	switch bot.Provider {
	case "openrouter":
		key, baseURL := lookupKey("openrouter", "OPENROUTER_API_KEY")
		c := llm.NewOpenRouter(key)
		if baseURL != "" {
			c.BaseURL = baseURL
		}
		return c
	case "gemini":
		key, baseURL := lookupKey("gemini", "GEMINI_API_KEY")
		c := llm.NewGemini(key)
		if baseURL != "" {
			c.BaseURL = baseURL
		}
		return c
	case "openai":
		key, baseURL := lookupKey("openai", "OPENAI_API_KEY")
		c := llm.NewOpenRouter(key)
		if baseURL != "" {
			c.BaseURL = baseURL
		} else {
			c.BaseURL = "https://api.openai.com/v1/chat/completions"
		}
		return c
	case "agy", "":
		bin := os.Getenv("AGY_BIN")
		if bin == "" {
			bin = "agy"
		}
		return llm.NewAgy(bin)
	default:
		key, baseURL := lookupKey(bot.Provider, strings.ToUpper(bot.Provider)+"_API_KEY")
		c := llm.NewOpenRouter(key)
		if baseURL != "" {
			c.BaseURL = baseURL
		}
		return c
	}
}

func (s *Supervisor) CancelRun(ctx context.Context, requestID string) (bool, error) {
	run, err := s.Store.GetRun(ctx, requestID)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	cancelFn, live := s.runCancels[requestID]
	s.mu.Unlock()
	if live && cancelFn != nil {
		cancelFn()
	}
	if run.Status == "queued" || run.Status == "running" {
		_ = s.Store.CompleteRun(ctx, requestID, "cancelled", "", "cancelled by user")
		s.emit(Event{BotID: run.BotID, RunID: requestID, Kind: "run_cancelled", Payload: "cancelled by user"})
		return true, nil
	}
	return live, nil
}

func (s *Supervisor) SteerRun(ctx context.Context, requestID, message string, interrupt bool) (store.Run, error) {
	run, err := s.Store.GetRun(ctx, requestID)
	if err != nil {
		return store.Run{}, err
	}
	msg := strings.TrimSpace(message)
	if msg == "" {
		return store.Run{}, fmt.Errorf("message is required")
	}
	if interrupt {
		_, _ = s.CancelRun(ctx, requestID)
		next, _, err := s.Submit(ctx, store.Run{
			BotID:    run.BotID,
			ThreadID: run.ThreadID,
			Prompt:   msg,
		})
		return next, err
	}
	if err := s.Store.AppendUserMessage(ctx, run.BotID, run.ThreadID, requestID, msg); err != nil {
		return store.Run{}, err
	}
	s.emit(Event{BotID: run.BotID, RunID: requestID, Kind: "run_steered", Payload: msg})
	return run, nil
}

func (s *Supervisor) ResolvePermission(permID, optionID string) bool {
	s.mu.Lock()
	ch, ok := s.pendingPerms[permID]
	if ok {
		delete(s.pendingPerms, permID)
	}
	s.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case ch <- optionID:
		return true
	default:
		return false
	}
}

func (s *Supervisor) executeRun(run store.Run) {
	execCtx, execCancel := context.WithCancel(s.ctx)
	s.mu.Lock()
	s.activeRuns[run.BotID]++
	s.lastStatus[run.BotID] = "running"
	s.runCancels[run.RequestID] = execCancel
	s.mu.Unlock()
	s.emit(Event{BotID: run.BotID, RunID: run.RequestID, Kind: "run_started", Payload: run.Prompt})
	runCtx := trace.WithTrace(execCtx, run.TraceID, run.ParentSpanID)
	var rootSpan *trace.SpanBuilder
	if s.Tracer != nil {
		botForTrace, _ := s.Store.GetBot(s.ctx, run.BotID)
		runCtx, rootSpan = s.Tracer.Start(runCtx, "invoke_agent", botForTrace.Name)
		rootSpan.SetAgent(botForTrace.ID, botForTrace.Name, run.ThreadID).
			SetModel(botForTrace.Provider, botForTrace.Model).
			SetInput(run.Prompt)
	}
	var finalOut string
	var finalErr error
	var totalInTok, totalOutTok int
	defer func() {
		execCancel()
		s.mu.Lock()
		delete(s.runCancels, run.RequestID)
		if s.activeRuns[run.BotID] > 0 {
			s.activeRuns[run.BotID]--
		}
		if finalErr != nil && execCtx.Err() == nil {
			s.lastStatus[run.BotID] = "failed"
		} else {
			s.lastStatus[run.BotID] = "idle"
		}
		s.mu.Unlock()
		if rootSpan != nil {
			rootSpan.SetUsage(totalInTok, totalOutTok).End(finalOut, finalErr)
		}
	}()

	for {
		if s.ctx.Err() != nil {
			return
		}
		if execCtx.Err() != nil {
			_ = s.Store.CompleteRun(s.ctx, run.RequestID, "cancelled", "", "cancelled by user")
			s.emit(Event{BotID: run.BotID, RunID: run.RequestID, Kind: "run_cancelled", Payload: "cancelled by user"})
			return
		}
		bot, err := s.Store.GetBot(s.ctx, run.BotID)
		if err != nil {
			finalErr = err
			_ = s.Store.CompleteRun(s.ctx, run.RequestID, "failed", "", err.Error())
			return
		}
		if bot.Provider == "pi-acp" {
			finalOut, finalErr = s.executeACPRun(execCtx, runCtx, run, bot)
			return
		}
		tasks, err := s.Store.ListRunToolTasks(s.ctx, run.RequestID)
		if err != nil {
			finalErr = err
			_ = s.Store.CompleteRun(s.ctx, run.RequestID, "failed", "", err.Error())
			return
		}
		pendingRan := false
		for _, t := range tasks {
			if t.Status == "needs_human" {
				finalErr = fmt.Errorf("%s", t.Error)
				_ = s.Store.CompleteRun(s.ctx, run.RequestID, "needs_human", "", t.Error)
				s.emit(Event{BotID: run.BotID, RunID: run.RequestID, Kind: "needs_human", Payload: t.ToolName})
				return
			}
			if t.Status == "pending" {
				pendingRan = true
				s.runToolTask(runCtx, bot, t)
				if s.ctx.Err() != nil {
					return
				}
				if execCtx.Err() != nil {
					_ = s.Store.CompleteRun(s.ctx, run.RequestID, "cancelled", "", "cancelled by user")
					s.emit(Event{BotID: run.BotID, RunID: run.RequestID, Kind: "run_cancelled", Payload: "cancelled by user"})
					return
				}
			}
		}
		if pendingRan {
			continue
		}

		client := s.ClientForBot(bot)
		skills, _ := s.Store.ListSkills(s.ctx)
		allBots, _ := s.Store.ListBots(s.ctx)
		sysPrompt := buildSystemPrompt(bot, skills, allBots)
		_, compacted, err := compact.Run(execCtx, s.Store, client, bot, run.ThreadID, false, sysPrompt)
		if err != nil {
			if execCtx.Err() != nil && s.ctx.Err() == nil {
				_ = s.Store.CompleteRun(s.ctx, run.RequestID, "cancelled", "", "cancelled by user")
				s.emit(Event{BotID: run.BotID, RunID: run.RequestID, Kind: "run_cancelled", Payload: "cancelled by user"})
				return
			}
			finalErr = err
			_ = s.Store.CompleteRun(s.ctx, run.RequestID, "failed", "", err.Error())
			return
		}
		if compacted {
			s.emit(Event{BotID: run.BotID, RunID: run.RequestID, Kind: "compacted", Payload: run.ThreadID})
		}

		allMsgs, err := s.Store.ListMessages(s.ctx, run.ThreadID)
		if err != nil {
			finalErr = err
			_ = s.Store.CompleteRun(s.ctx, run.RequestID, "failed", "", err.Error())
			return
		}
		latestComp, err := s.Store.LatestCompaction(s.ctx, run.ThreadID)
		if err != nil {
			finalErr = err
			_ = s.Store.CompleteRun(s.ctx, run.RequestID, "failed", "", err.Error())
			return
		}
		active := compact.ActiveMessages(allMsgs, latestComp)
		chatMsgs := compact.BuildContext(sysPrompt, latestComp, active)

		var chatSpan *trace.SpanBuilder
		if s.Tracer != nil {
			_, chatSpan = s.Tracer.Start(runCtx, "chat", bot.Model)
			chatSpan.SetAgent(bot.ID, bot.Name, run.ThreadID).
				SetModel(bot.Provider, bot.Model).
				SetInput(chatMsgs)
		}
		llmStart := time.Now()
		resp, err := client.Chat(execCtx, llm.ChatRequest{
			Model:    bot.Model,
			Messages: chatMsgs,
			Tools:    s.Tools.Specs(),
		})
		inTok := compact.EstimateContextTokens(sysPrompt, latestComp, active)
		outTok := store.EstimateTokens(resp.Content)
		totalInTok += inTok
		totalOutTok += outTok
		if chatSpan != nil {
			chatSpan.SetUsage(inTok, outTok).End(resp, err)
		}
		spanStatus := "ok"
		spanErr := ""
		if err != nil {
			spanStatus = "error"
			spanErr = err.Error()
		}
		_ = s.Store.RecordSpan(s.ctx, store.TelemetrySpan{
			BotID:        bot.ID,
			RunID:        run.RequestID,
			Kind:         "llm",
			Name:         "chat",
			Provider:     bot.Provider,
			Model:        bot.Model,
			Status:       spanStatus,
			LatencyMS:    time.Since(llmStart).Milliseconds(),
			InputTokens:  inTok,
			OutputTokens: outTok,
			Error:        spanErr,
		})
		if err != nil {
			if execCtx.Err() != nil && s.ctx.Err() == nil {
				_ = s.Store.CompleteRun(s.ctx, run.RequestID, "cancelled", "", "cancelled by user")
				s.emit(Event{BotID: run.BotID, RunID: run.RequestID, Kind: "run_cancelled", Payload: "cancelled by user"})
				return
			}
			finalErr = err
			_ = s.Store.CompleteRun(s.ctx, run.RequestID, "failed", "", err.Error())
			s.emit(Event{BotID: run.BotID, RunID: run.RequestID, Kind: "run_failed", Payload: err.Error()})
			return
		}

		if len(resp.ToolCalls) == 0 {
			if err := s.Store.SaveAssistantTurn(s.ctx, run, resp.Content, nil, nil); err != nil {
				finalErr = err
				_ = s.Store.CompleteRun(s.ctx, run.RequestID, "failed", "", err.Error())
				return
			}
			finalOut = resp.Content
			_ = s.Store.CompleteRun(s.ctx, run.RequestID, "done", resp.Content, "")
			s.emit(Event{BotID: run.BotID, RunID: run.RequestID, Kind: "run_done", Payload: resp.Content})
			return
		}

		var newTasks []store.ToolTask
		for _, tc := range resp.ToolCalls {
			policy := s.Tools.ReplayPolicy(tc.Function.Name)
			newTasks = append(newTasks, store.ToolTask{
				ToolCallID:   tc.ID,
				ToolName:     tc.Function.Name,
				ArgsJSON:     tc.Function.Arguments,
				ReplayPolicy: policy,
			})
		}
		if err := s.Store.SaveAssistantTurn(s.ctx, run, resp.Content, resp.ToolCalls, newTasks); err != nil {
			finalErr = err
			_ = s.Store.CompleteRun(s.ctx, run.RequestID, "failed", "", err.Error())
			return
		}
		s.emit(Event{BotID: run.BotID, RunID: run.RequestID, Kind: "tool_calls_queued", Payload: fmt.Sprintf("%d", len(newTasks))})
	}
}

func (s *Supervisor) executeACPRun(execCtx, runCtx context.Context, run store.Run, bot store.Bot) (string, error) {
	bin := strings.TrimSpace(os.Getenv("PI_ACP_BIN"))
	if bin == "" {
		bin = "pi-acp"
	}
	runner := executor.NewACPRunner(bin)
	runner.OnUpdate = func(u executor.ACPUpdate) {
		switch u.Kind {
		case "tool_call":
			label := u.Title
			if label == "" {
				label = "tool"
			}
			s.emit(Event{BotID: bot.ID, RunID: run.RequestID, Kind: "tool_started", Payload: label})
		case "tool_call_update", "agent_message_chunk", "agent_thought_chunk":
			s.emit(Event{BotID: bot.ID, RunID: run.RequestID, Kind: "tool_update", Payload: u.Title})
		}
	}

	s.mu.Lock()
	prevSessionID := s.acpSessions[run.ThreadID]
	s.mu.Unlock()

	var mcpServers []executor.MCPServerSpec
	if s.LocalMCPURL != "" {
		mcpServers = append(mcpServers, executor.MCPServerSpec{
			Name:        "clankr",
			URL:         strings.TrimRight(s.LocalMCPURL, "/") + "/mcp/bots/" + bot.ID,
			BearerToken: s.LocalMCPToken,
		})
	}

	promptText := run.Prompt
	if prevSessionID == "" {
		var preamble strings.Builder
		if strings.TrimSpace(bot.Role) != "" {
			preamble.WriteString("Role: " + strings.TrimSpace(bot.Role) + "\n")
		}
		if strings.TrimSpace(bot.Repo) != "" {
			preamble.WriteString("Attached repository: " + strings.TrimSpace(bot.Repo) + "\n")
		}
		preamble.WriteString("Run all coding, git, shell, browser, Slack, and code-mode work via the clankr bridge using bash: \"$CLANKR_BIN\" --call <tool> '<json>' (available tools: tools_search, code_exec, sandbox_clone_repo, sandbox_exec, sandbox_read_file, sandbox_write_file, sandbox_list_files, sandbox_create_pr, sandbox_preview, browser_open, slack_post). Never edit host files directly.\n\n")
		preamble.WriteString(run.Prompt)
		promptText = preamble.String()
	}

	var chatSpan *trace.SpanBuilder
	if s.Tracer != nil {
		_, chatSpan = s.Tracer.Start(runCtx, "acp_session", bot.Model)
		chatSpan.SetAgent(bot.ID, bot.Name, run.ThreadID).
			SetModel(bot.Provider, bot.Model).
			SetInput(promptText)
	}
	start := time.Now()
	out, err := runner.Run(execCtx, executor.Request{
		Workdir:     bot.Workdir,
		SessionFile: prevSessionID,
		Prompt:      promptText,
		Model:       bot.Model,
		IsResume:    prevSessionID != "",
		MCPServers:  mcpServers,
		OnSessionID: func(sid string) {
			s.mu.Lock()
			s.acpSessions[run.ThreadID] = sid
			s.mu.Unlock()
		},
	})
	if chatSpan != nil {
		chatSpan.End(out, err)
	}
	spanStatus := "ok"
	spanErr := ""
	if err != nil {
		spanStatus = "error"
		spanErr = err.Error()
	}
	_ = s.Store.RecordSpan(s.ctx, store.TelemetrySpan{
		BotID:        bot.ID,
		RunID:        run.RequestID,
		Kind:         "acp",
		Name:         "pi-acp",
		Provider:     bot.Provider,
		Model:        bot.Model,
		Status:       spanStatus,
		LatencyMS:    time.Since(start).Milliseconds(),
		OutputTokens: store.EstimateTokens(out),
		Error:        spanErr,
	})
	if err != nil {
		if execCtx.Err() != nil && s.ctx.Err() == nil {
			_ = s.Store.CompleteRun(s.ctx, run.RequestID, "cancelled", out, "cancelled by user")
			s.emit(Event{BotID: bot.ID, RunID: run.RequestID, Kind: "run_cancelled", Payload: "cancelled by user"})
			return out, nil
		}
		_ = s.Store.CompleteRun(s.ctx, run.RequestID, "failed", out, err.Error())
		s.emit(Event{BotID: bot.ID, RunID: run.RequestID, Kind: "run_failed", Payload: err.Error()})
		return out, err
	}
	if err := s.Store.SaveAssistantTurn(s.ctx, run, out, nil, nil); err != nil {
		_ = s.Store.CompleteRun(s.ctx, run.RequestID, "failed", out, err.Error())
		return out, err
	}
	_ = s.Store.CompleteRun(s.ctx, run.RequestID, "done", out, "")
	s.emit(Event{BotID: bot.ID, RunID: run.RequestID, Kind: "run_done", Payload: out})
	return out, nil
}

func (s *Supervisor) runToolTask(runCtx context.Context, bot store.Bot, t store.ToolTask) {
	if err := s.Store.StartToolTask(s.ctx, t.ID, 0); err != nil {
		return
	}
	toolCtx := runCtx
	var toolSpan *trace.SpanBuilder
	if s.Tracer != nil {
		toolCtx, toolSpan = s.Tracer.Start(runCtx, "execute_tool", t.ToolName)
		toolSpan.SetAgent(bot.ID, bot.Name, t.ThreadID).
			SetTool(t.ToolName, t.ToolCallID).
			SetInput(t.ArgsJSON)
	}
	toolStart := time.Now()
	s.emit(Event{BotID: bot.ID, RunID: t.RunID, Kind: "tool_started", Payload: t.ToolName})

	result, toolErr := s.Tools.Execute(toolCtx, t.ToolName, json.RawMessage(t.ArgsJSON), tools.API{
		TaskID:     t.ID,
		RunID:      t.RunID,
		ToolCallID: t.ToolCallID,
		Attempts:   t.Attempts,
		Bot:        bot,
	})

	if s.ctx.Err() != nil {
		return
	}
	if toolSpan != nil {
		toolSpan.End(result, toolErr)
	}
	errStr := ""
	tStatus := "ok"
	if toolErr != nil {
		errStr = toolErr.Error()
		tStatus = "error"
	}
	_ = s.Store.RecordSpan(s.ctx, store.TelemetrySpan{
		BotID:        bot.ID,
		RunID:        t.RunID,
		Kind:         "tool",
		Name:         t.ToolName,
		Provider:     bot.Executor,
		Status:       tStatus,
		LatencyMS:    time.Since(toolStart).Milliseconds(),
		OutputTokens: store.EstimateTokens(result),
		Error:        errStr,
	})
	_ = s.Store.CompleteToolTask(s.ctx, t, result, errStr)
	s.emit(Event{BotID: bot.ID, RunID: t.RunID, Kind: "tool_done", Payload: t.ToolName})
}

func (s *Supervisor) runSubagent(parentCtx context.Context, parent store.Bot, role, prompt, provider, model string) (string, error) {
	if role == "" {
		role = "subagent"
	}
	subBot := parent
	subBot.Name = role
	subBot.Role = role
	if provider != "" {
		subBot.Provider = provider
	}
	if model != "" {
		subBot.Model = model
	}

	subCtx := parentCtx
	var subSpan *trace.SpanBuilder
	if s.Tracer != nil {
		subCtx, subSpan = s.Tracer.Start(parentCtx, "invoke_agent", role)
		subSpan.SetAgent(parent.ID, role, "").
			SetModel(subBot.Provider, subBot.Model).
			SetInput(prompt)
	}

	done := make(chan struct {
		out string
		err error
	}, 1)
	go func() {
		client := s.ClientForBot(subBot)
		msgs := []llm.ChatMessage{
			{Role: "system", Content: "You are a focused subagent with role: " + role},
			{Role: "user", Content: prompt},
		}
		var chatSpan *trace.SpanBuilder
		if s.Tracer != nil {
			_, chatSpan = s.Tracer.Start(subCtx, "chat", subBot.Model)
			chatSpan.SetAgent(parent.ID, role, "").
				SetModel(subBot.Provider, subBot.Model).
				SetInput(msgs)
		}
		resp, err := client.Chat(s.ctx, llm.ChatRequest{
			Model:    subBot.Model,
			Messages: msgs,
		})
		if chatSpan != nil {
			chatSpan.SetUsage(store.EstimateTokens(prompt), store.EstimateTokens(resp.Content)).End(resp, err)
		}
		done <- struct {
			out string
			err error
		}{out: resp.Content, err: err}
	}()

	res := <-done
	if subSpan != nil {
		subSpan.End(res.out, res.err)
	}
	return res.out, res.err
}

func buildSystemPrompt(bot store.Bot, skills []store.Skill, allBots []store.Bot) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "You are %s.\nRole: %s\n", bot.Name, bot.Role)
	if bot.Repo != "" {
		fmt.Fprintf(&sb, "Attached Repository: %s\nWhen working on code, call sandbox_clone_repo with repo %q if it is not already cloned, then edit, test, commit, and push there.\n", bot.Repo, bot.Repo)
	}
	if bot.Memory != "" {
		fmt.Fprintf(&sb, "\nPersistent Memory:\n%s\n", bot.Memory)
	}
	var peers []store.Bot
	for _, b := range allBots {
		if b.ID != bot.ID {
			peers = append(peers, b)
		}
	}
	if len(peers) > 0 {
		sb.WriteString("\nOther Bots in clankr (you can collaborate with them via message_bot, spawn_subagent, or @name in group chats):\n")
		for _, p := range peers {
			fmt.Fprintf(&sb, "- %s (%s/%s): %s\n", p.Name, p.Provider, p.Model, p.Role)
		}
	}
	if len(skills) > 0 {
		sb.WriteString("\nAvailable Skills (call load_skill with name to read full instructions):\n")
		for _, sk := range skills {
			fmt.Fprintf(&sb, "- %s: %s\n", sk.Name, sk.Description)
		}
	}
	sb.WriteString("\nInteractive UI Widgets: when an interactive chart, calculator, form, approval card, or visual dashboard helps the user, output self-contained HTML/CSS/JS inside a ```widget fenced code block. Buttons can call clankr.send(\"your follow-up message\") to trigger actions back to you.\n")
	return sb.String()
}

func resolveGitHubToken(ctx context.Context) string {
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	out, err := exec.CommandContext(ctx, "gh", "auth", "token").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func base64Basic(user, pass string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
}
