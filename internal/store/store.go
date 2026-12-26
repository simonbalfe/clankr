package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	_ "github.com/ncruces/go-sqlite3/driver"
)

type Bot struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Role             string `json:"role"`
	Provider         string `json:"provider"`
	Model            string `json:"model"`
	Executor         string `json:"executor"`
	Memory           string `json:"memory"`
	Workdir          string `json:"workdir"`
	Repo             string   `json:"repo"`
	AllowedTools     []string `json:"allowed_tools,omitempty"`
	ContextWindow    int      `json:"context_window"`
	ReserveTokens    int    `json:"reserve_tokens"`
	KeepRecentTokens int    `json:"keep_recent_tokens"`
	CreatedAt        int64  `json:"created_at"`
}

type Thread struct {
	ID        string `json:"id"`
	BotID     string `json:"bot_id"`
	Title     string `json:"title"`
	CreatedAt int64  `json:"created_at"`
}

type Run struct {
	RequestID    string `json:"request_id"`
	BotID        string `json:"bot_id"`
	ThreadID     string `json:"thread_id"`
	Prompt       string `json:"prompt"`
	Status       string `json:"status"`
	FinalAnswer  string `json:"final_answer"`
	Error        string `json:"error,omitempty"`
	TraceID      string `json:"trace_id,omitempty"`
	ParentSpanID string `json:"parent_span_id,omitempty"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

type ToolFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type Message struct {
	ID         int64      `json:"id"`
	ThreadID   string     `json:"thread_id"`
	RunID      string     `json:"run_id"`
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Tokens     int        `json:"tokens"`
	CreatedAt  int64      `json:"created_at"`
}

type ToolTask struct {
	ID           string `json:"id"`
	RunID        string `json:"run_id"`
	ThreadID     string `json:"thread_id"`
	BotID        string `json:"bot_id"`
	ToolCallID   string `json:"tool_call_id"`
	ToolName     string `json:"tool_name"`
	ArgsJSON     string `json:"args_json"`
	ReplayPolicy string `json:"replay_policy"`
	Status       string `json:"status"`
	Result       string `json:"result"`
	Error        string `json:"error,omitempty"`
	SessionFile  string `json:"session_file,omitempty"`
	PID          int    `json:"pid,omitempty"`
	Attempts     int    `json:"attempts"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

type Compaction struct {
	ID                 int64  `json:"id"`
	ThreadID           string `json:"thread_id"`
	Summary            string `json:"summary"`
	FirstKeptMessageID int64  `json:"first_kept_message_id"`
	CreatedAt          int64  `json:"created_at"`
}

type InboxMessage struct {
	ID             string `json:"id"`
	IdempotencyKey string `json:"idempotency_key"`
	ToBotID        string `json:"to_bot_id"`
	FromBotID      string `json:"from_bot_id"`
	ThreadID       string `json:"thread_id"`
	Body           string `json:"body"`
	TraceID        string `json:"trace_id,omitempty"`
	ParentSpanID   string `json:"parent_span_id,omitempty"`
	Status         string `json:"status"`
	CreatedAt      int64  `json:"created_at"`
}

type Store struct {
	db        *sql.DB
	basePath  string
	isVFS     bool
	memPrefix string
	actorsMu  sync.Mutex
	actors    map[string]*actorHandle
}

func Open(path string) (*Store, error) {
	isVFS := strings.Contains(path, "vfs=")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if isVFS {
		if _, err := db.Exec(`PRAGMA journal_mode=MEMORY; PRAGMA foreign_keys=ON;`); err != nil {
			_ = db.Close()
			return nil, err
		}
	} else {
		if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON;`); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	s := &Store{
		db:        db,
		basePath:  path,
		isVFS:     isVFS,
		memPrefix: strings.ReplaceAll(uuid.NewString(), "-", ""),
		actors:    make(map[string]*actorHandle),
	}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	s.actorsMu.Lock()
	handles := make([]*actorHandle, 0, len(s.actors))
	for id, h := range s.actors {
		handles = append(handles, h)
		delete(s.actors, id)
	}
	s.actorsMu.Unlock()
	for _, h := range handles {
		_ = h.db.Close()
	}
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS bots (
		id TEXT PRIMARY KEY,
		name TEXT UNIQUE NOT NULL,
		role TEXT NOT NULL,
		provider TEXT NOT NULL DEFAULT 'agy',
		model TEXT NOT NULL,
		executor TEXT NOT NULL DEFAULT 'pi-acp',
		memory TEXT NOT NULL DEFAULT '',
		workdir TEXT NOT NULL DEFAULT '',
		context_window INTEGER NOT NULL DEFAULT 128000,
		reserve_tokens INTEGER NOT NULL DEFAULT 16384,
		keep_recent_tokens INTEGER NOT NULL DEFAULT 20000,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS credentials (
		provider TEXT PRIMARY KEY,
		kind TEXT NOT NULL DEFAULT 'api_key',
		base_url TEXT NOT NULL DEFAULT '',
		secret TEXT NOT NULL DEFAULT '',
		updated_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS mcp_servers (
		name TEXT PRIMARY KEY,
		url TEXT NOT NULL,
		bearer_token TEXT NOT NULL DEFAULT '',
		enabled INTEGER NOT NULL DEFAULT 1,
		updated_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS skills (
		name TEXT PRIMARY KEY,
		description TEXT NOT NULL DEFAULT '',
		body TEXT NOT NULL,
		updated_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS threads (
		id TEXT PRIMARY KEY,
		bot_id TEXT NOT NULL REFERENCES bots(id),
		title TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS runs (
		request_id TEXT PRIMARY KEY,
		bot_id TEXT NOT NULL REFERENCES bots(id),
		thread_id TEXT NOT NULL REFERENCES threads(id),
		prompt TEXT NOT NULL,
		status TEXT NOT NULL,
		final_answer TEXT NOT NULL DEFAULT '',
		error TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS messages (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		thread_id TEXT NOT NULL REFERENCES threads(id),
		run_id TEXT NOT NULL,
		role TEXT NOT NULL,
		content TEXT NOT NULL DEFAULT '',
		tool_calls_json TEXT NOT NULL DEFAULT '[]',
		tool_call_id TEXT NOT NULL DEFAULT '',
		tokens INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS tool_tasks (
		id TEXT PRIMARY KEY,
		run_id TEXT NOT NULL REFERENCES runs(request_id),
		thread_id TEXT NOT NULL REFERENCES threads(id),
		bot_id TEXT NOT NULL REFERENCES bots(id),
		tool_call_id TEXT NOT NULL,
		tool_name TEXT NOT NULL,
		args_json TEXT NOT NULL,
		replay_policy TEXT NOT NULL,
		status TEXT NOT NULL,
		result TEXT NOT NULL DEFAULT '',
		error TEXT NOT NULL DEFAULT '',
		session_file TEXT NOT NULL DEFAULT '',
		pid INTEGER NOT NULL DEFAULT 0,
		attempts INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		UNIQUE(run_id, tool_call_id)
	);
	CREATE TABLE IF NOT EXISTS compactions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		thread_id TEXT NOT NULL REFERENCES threads(id),
		summary TEXT NOT NULL,
		first_kept_message_id INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS inbox (
		id TEXT PRIMARY KEY,
		idempotency_key TEXT UNIQUE NOT NULL,
		to_bot_id TEXT NOT NULL REFERENCES bots(id),
		from_bot_id TEXT NOT NULL,
		thread_id TEXT NOT NULL,
		body TEXT NOT NULL,
		status TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS acp_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		task_id TEXT NOT NULL,
		bot_id TEXT NOT NULL,
		session_id TEXT NOT NULL DEFAULT '',
		kind TEXT NOT NULL,
		text TEXT NOT NULL DEFAULT '',
		raw_json TEXT NOT NULL DEFAULT '{}',
		created_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS webhooks (
		id TEXT PRIMARY KEY,
		bot_id TEXT NOT NULL REFERENCES bots(id),
		name TEXT NOT NULL,
		secret TEXT NOT NULL,
		prompt_template TEXT NOT NULL,
		new_thread INTEGER NOT NULL DEFAULT 1,
		thread_id TEXT NOT NULL DEFAULT '',
		enabled INTEGER NOT NULL DEFAULT 1,
		last_fired_at INTEGER NOT NULL DEFAULT 0,
		fire_count INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS cron_jobs (
		id TEXT PRIMARY KEY,
		bot_id TEXT NOT NULL REFERENCES bots(id),
		name TEXT NOT NULL,
		schedule TEXT NOT NULL,
		prompt TEXT NOT NULL,
		new_thread INTEGER NOT NULL DEFAULT 1,
		thread_id TEXT NOT NULL DEFAULT '',
		enabled INTEGER NOT NULL DEFAULT 1,
		last_run_at INTEGER NOT NULL DEFAULT 0,
		next_run_at INTEGER NOT NULL DEFAULT 0,
		run_count INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS thread_index (
		thread_id TEXT PRIMARY KEY,
		bot_id TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS run_index (
		request_id TEXT PRIMARY KEY,
		bot_id TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS task_index (
		task_id TEXT PRIMARY KEY,
		bot_id TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS rooms (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS room_members (
		room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
		bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
		added_at INTEGER NOT NULL,
		PRIMARY KEY (room_id, bot_id)
	);
	CREATE TABLE IF NOT EXISTS room_messages (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
		sender_kind TEXT NOT NULL,
		sender_id TEXT NOT NULL,
		sender_name TEXT NOT NULL,
		content TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS telemetry_spans (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		bot_id TEXT NOT NULL,
		run_id TEXT NOT NULL DEFAULT '',
		kind TEXT NOT NULL,
		name TEXT NOT NULL,
		provider TEXT NOT NULL DEFAULT '',
		model TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		latency_ms INTEGER NOT NULL DEFAULT 0,
		input_tokens INTEGER NOT NULL DEFAULT 0,
		output_tokens INTEGER NOT NULL DEFAULT 0,
		error TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_messages_thread ON messages(thread_id, id);
	CREATE INDEX IF NOT EXISTS idx_runs_bot_status ON runs(bot_id, status, created_at);
	CREATE INDEX IF NOT EXISTS idx_tasks_run_status ON tool_tasks(run_id, status);
	CREATE INDEX IF NOT EXISTS idx_inbox_bot_status ON inbox(to_bot_id, status, created_at);
	CREATE INDEX IF NOT EXISTS idx_acp_events_task ON acp_events(task_id, id);
	CREATE INDEX IF NOT EXISTS idx_telemetry_created ON telemetry_spans(created_at DESC);
	`
	_, err := s.db.Exec(schema)
	if err != nil {
		return err
	}
	_, _ = s.db.Exec(`ALTER TABLE bots ADD COLUMN executor TEXT NOT NULL DEFAULT 'pi-acp'`)
	_, _ = s.db.Exec(`ALTER TABLE bots ADD COLUMN provider TEXT NOT NULL DEFAULT 'agy'`)
	_, _ = s.db.Exec(`ALTER TABLE bots ADD COLUMN repo TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE runs ADD COLUMN trace_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE runs ADD COLUMN parent_span_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE inbox ADD COLUMN trace_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE inbox ADD COLUMN parent_span_id TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE bots ADD COLUMN allowed_tools_json TEXT NOT NULL DEFAULT '[]'`)
	return nil
}

func (s *Store) CreateBot(ctx context.Context, b Bot) (Bot, error) {
	if b.ID == "" {
		b.ID = uuid.NewString()
	}
	if b.Provider == "" {
		b.Provider = "pi-acp"
	}
	if b.Model == "" {
		b.Model = "google-ai-ultra/gemini-4-neon"
	}
	if b.Executor == "" {
		b.Executor = "pi-acp"
	}
	if b.ContextWindow == 0 {
		b.ContextWindow = 128000
	}
	if b.ReserveTokens == 0 {
		b.ReserveTokens = 16384
	}
	if b.KeepRecentTokens == 0 {
		b.KeepRecentTokens = 20000
	}
	allowedJSON := "[]"
	if len(b.AllowedTools) > 0 {
		if raw, err := json.Marshal(b.AllowedTools); err == nil {
			allowedJSON = string(raw)
		}
	}
	b.CreatedAt = time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO bots (id, name, role, provider, model, executor, memory, workdir, repo, allowed_tools_json, context_window, reserve_tokens, keep_recent_tokens, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.Name, b.Role, b.Provider, b.Model, b.Executor, b.Memory, b.Workdir, b.Repo, allowedJSON, b.ContextWindow, b.ReserveTokens, b.KeepRecentTokens, b.CreatedAt,
	)
	return b, err
}

func (s *Store) GetBot(ctx context.Context, idOrName string) (Bot, error) {
	var b Bot
	var allowedJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, role, provider, model, executor, memory, workdir, repo, allowed_tools_json, context_window, reserve_tokens, keep_recent_tokens, created_at
		FROM bots WHERE id = ? OR name = ?`, idOrName, idOrName,
	).Scan(&b.ID, &b.Name, &b.Role, &b.Provider, &b.Model, &b.Executor, &b.Memory, &b.Workdir, &b.Repo, &allowedJSON, &b.ContextWindow, &b.ReserveTokens, &b.KeepRecentTokens, &b.CreatedAt)
	if err == nil && allowedJSON != "" {
		_ = json.Unmarshal([]byte(allowedJSON), &b.AllowedTools)
	}
	return b, err
}

func (s *Store) ListBots(ctx context.Context) ([]Bot, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, role, provider, model, executor, memory, workdir, repo, allowed_tools_json, context_window, reserve_tokens, keep_recent_tokens, created_at
		FROM bots ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Bot
	for rows.Next() {
		var b Bot
		var allowedJSON string
		if err := rows.Scan(&b.ID, &b.Name, &b.Role, &b.Provider, &b.Model, &b.Executor, &b.Memory, &b.Workdir, &b.Repo, &allowedJSON, &b.ContextWindow, &b.ReserveTokens, &b.KeepRecentTokens, &b.CreatedAt); err != nil {
			return nil, err
		}
		if allowedJSON != "" {
			_ = json.Unmarshal([]byte(allowedJSON), &b.AllowedTools)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

type BotPatch struct {
	Name             *string   `json:"name"`
	Role             *string   `json:"role"`
	Provider         *string   `json:"provider"`
	Model            *string   `json:"model"`
	Executor         *string   `json:"executor"`
	Memory           *string   `json:"memory"`
	Workdir          *string   `json:"workdir"`
	Repo             *string   `json:"repo"`
	AllowedTools     *[]string `json:"allowed_tools"`
	ContextWindow    *int      `json:"context_window"`
	ReserveTokens    *int      `json:"reserve_tokens"`
	KeepRecentTokens *int      `json:"keep_recent_tokens"`
}

func (s *Store) PatchBot(ctx context.Context, botID string, p BotPatch) (Bot, error) {
	b, err := s.GetBot(ctx, botID)
	if err != nil {
		return Bot{}, err
	}
	if p.Name != nil && strings.TrimSpace(*p.Name) != "" {
		b.Name = strings.TrimSpace(*p.Name)
	}
	if p.Role != nil {
		b.Role = strings.TrimSpace(*p.Role)
	}
	if p.Provider != nil && strings.TrimSpace(*p.Provider) != "" {
		b.Provider = strings.TrimSpace(*p.Provider)
	}
	if p.Model != nil && strings.TrimSpace(*p.Model) != "" {
		b.Model = strings.TrimSpace(*p.Model)
	}
	if p.Executor != nil {
		b.Executor = strings.TrimSpace(*p.Executor)
	}
	if p.Memory != nil {
		b.Memory = *p.Memory
	}
	if p.Workdir != nil {
		b.Workdir = strings.TrimSpace(*p.Workdir)
	}
	if p.Repo != nil {
		b.Repo = strings.TrimSpace(*p.Repo)
	}
	if p.AllowedTools != nil {
		b.AllowedTools = *p.AllowedTools
	}
	if p.ContextWindow != nil && *p.ContextWindow > 0 {
		b.ContextWindow = *p.ContextWindow
	}
	if p.ReserveTokens != nil && *p.ReserveTokens > 0 {
		b.ReserveTokens = *p.ReserveTokens
	}
	if p.KeepRecentTokens != nil && *p.KeepRecentTokens > 0 {
		b.KeepRecentTokens = *p.KeepRecentTokens
	}
	allowedJSON := "[]"
	if len(b.AllowedTools) > 0 {
		if raw, err := json.Marshal(b.AllowedTools); err == nil {
			allowedJSON = string(raw)
		}
	}
	_, err = s.db.ExecContext(ctx, `
		UPDATE bots
		SET name = ?, role = ?, provider = ?, model = ?, executor = ?, memory = ?, workdir = ?, repo = ?, allowed_tools_json = ?, context_window = ?, reserve_tokens = ?, keep_recent_tokens = ?
		WHERE id = ?`,
		b.Name, b.Role, b.Provider, b.Model, b.Executor, b.Memory, b.Workdir, b.Repo, allowedJSON, b.ContextWindow, b.ReserveTokens, b.KeepRecentTokens, b.ID,
	)
	return b, err
}

type Credential struct {
	Provider   string `json:"provider"`
	Kind       string `json:"kind"`
	BaseURL    string `json:"base_url,omitempty"`
	Secret     string `json:"-"`
	Configured bool   `json:"configured"`
	UpdatedAt  int64  `json:"updated_at"`
}

func (s *Store) UpsertCredential(ctx context.Context, c Credential) error {
	if c.Kind == "" {
		c.Kind = "api_key"
	}
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO credentials (provider, kind, base_url, secret, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(provider) DO UPDATE SET
			kind = excluded.kind,
			base_url = CASE WHEN excluded.base_url != '' THEN excluded.base_url ELSE credentials.base_url END,
			secret = CASE WHEN excluded.secret != '' THEN excluded.secret ELSE credentials.secret END,
			updated_at = excluded.updated_at`,
		c.Provider, c.Kind, c.BaseURL, c.Secret, now)
	return err
}

func (s *Store) GetCredential(ctx context.Context, provider string) (Credential, error) {
	var c Credential
	err := s.db.QueryRowContext(ctx, `SELECT provider, kind, base_url, secret, updated_at FROM credentials WHERE provider = ?`, provider).
		Scan(&c.Provider, &c.Kind, &c.BaseURL, &c.Secret, &c.UpdatedAt)
	c.Configured = c.Secret != ""
	return c, err
}

func (s *Store) ListCredentials(ctx context.Context) ([]Credential, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT provider, kind, base_url, secret, updated_at FROM credentials ORDER BY provider ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Credential
	for rows.Next() {
		var c Credential
		if err := rows.Scan(&c.Provider, &c.Kind, &c.BaseURL, &c.Secret, &c.UpdatedAt); err != nil {
			return nil, err
		}
		c.Configured = c.Secret != ""
		out = append(out, c)
	}
	return out, rows.Err()
}

type MCPServer struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	BearerToken string `json:"-"`
	HasToken    bool   `json:"has_token"`
	Enabled     bool   `json:"enabled"`
	UpdatedAt   int64  `json:"updated_at"`
}

type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Body        string `json:"body"`
	UpdatedAt   int64  `json:"updated_at"`
}

func (s *Store) UpsertMCPServer(ctx context.Context, m MCPServer) error {
	now := time.Now().UnixMilli()
	enabled := 0
	if m.Enabled {
		enabled = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO mcp_servers (name, url, bearer_token, enabled, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			url = excluded.url,
			bearer_token = CASE WHEN excluded.bearer_token != '' THEN excluded.bearer_token ELSE mcp_servers.bearer_token END,
			enabled = excluded.enabled,
			updated_at = excluded.updated_at`,
		m.Name, m.URL, m.BearerToken, enabled, now)
	return err
}

func (s *Store) ListMCPServers(ctx context.Context) ([]MCPServer, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, url, bearer_token, enabled, updated_at FROM mcp_servers ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MCPServer
	for rows.Next() {
		var m MCPServer
		var en int
		if err := rows.Scan(&m.Name, &m.URL, &m.BearerToken, &en, &m.UpdatedAt); err != nil {
			return nil, err
		}
		m.Enabled = en != 0
		m.HasToken = m.BearerToken != ""
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) DeleteMCPServer(ctx context.Context, name string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM mcp_servers WHERE name = ?`, name)
	return err
}

func (s *Store) UpsertSkill(ctx context.Context, sk Skill) error {
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO skills (name, description, body, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			description = excluded.description,
			body = excluded.body,
			updated_at = excluded.updated_at`,
		sk.Name, sk.Description, sk.Body, now)
	return err
}

func (s *Store) ListSkills(ctx context.Context) ([]Skill, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, description, body, updated_at FROM skills ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Skill
	for rows.Next() {
		var sk Skill
		if err := rows.Scan(&sk.Name, &sk.Description, &sk.Body, &sk.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, sk)
	}
	return out, rows.Err()
}

func (s *Store) GetSkill(ctx context.Context, name string) (Skill, error) {
	var sk Skill
	err := s.db.QueryRowContext(ctx, `SELECT name, description, body, updated_at FROM skills WHERE name = ?`, name).
		Scan(&sk.Name, &sk.Description, &sk.Body, &sk.UpdatedAt)
	return sk, err
}

func (s *Store) DeleteSkill(ctx context.Context, name string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM skills WHERE name = ?`, name)
	return err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Store) GetSetting(ctx context.Context, key string) string {
	var val string
	_ = s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	return val
}

func (s *Store) UpdateBotMemory(ctx context.Context, botID, memory string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE bots SET memory = ? WHERE id = ?`, memory, botID)
	return err
}

func (s *Store) EnsureThread(ctx context.Context, botID, threadID, title string) (Thread, error) {
	adb, err := s.actorDB(botID)
	if err != nil {
		return Thread{}, err
	}
	if threadID != "" {
		var t Thread
		err := adb.QueryRowContext(ctx, `SELECT id, bot_id, title, created_at FROM threads WHERE id = ?`, threadID).
			Scan(&t.ID, &t.BotID, &t.Title, &t.CreatedAt)
		if err == nil {
			s.indexThread(ctx, t.ID, botID)
			return t, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return t, err
		}
	} else {
		threadID = uuid.NewString()
	}
	t := Thread{ID: threadID, BotID: botID, Title: title, CreatedAt: time.Now().UnixMilli()}
	_, err = adb.ExecContext(ctx, `INSERT INTO threads (id, bot_id, title, created_at) VALUES (?, ?, ?, ?)`,
		t.ID, t.BotID, t.Title, t.CreatedAt)
	if err == nil {
		s.indexThread(ctx, t.ID, botID)
	}
	return t, err
}

func (s *Store) SubmitRun(ctx context.Context, r Run) (Run, bool, error) {
	if r.RequestID == "" {
		r.RequestID = uuid.NewString()
	}
	existing, err := s.GetRun(ctx, r.RequestID)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Run{}, false, err
	}
	t, err := s.EnsureThread(ctx, r.BotID, r.ThreadID, "")
	if err != nil {
		return Run{}, false, err
	}
	adb, err := s.actorDB(r.BotID)
	if err != nil {
		return Run{}, false, err
	}
	now := time.Now().UnixMilli()
	r.ThreadID = t.ID
	r.Status = "queued"
	r.CreatedAt = now
	r.UpdatedAt = now
	tx, err := adb.BeginTx(ctx, nil)
	if err != nil {
		return Run{}, false, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO runs (request_id, bot_id, thread_id, prompt, status, final_answer, error, trace_id, parent_span_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, '', '', ?, ?, ?, ?)`,
		r.RequestID, r.BotID, r.ThreadID, r.Prompt, r.Status, r.TraceID, r.ParentSpanID, r.CreatedAt, r.UpdatedAt,
	); err != nil {
		return Run{}, false, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO messages (thread_id, run_id, role, content, tool_calls_json, tool_call_id, tokens, created_at)
		VALUES (?, ?, 'user', ?, '[]', '', ?, ?)`,
		r.ThreadID, r.RequestID, r.Prompt, EstimateTokens(r.Prompt), now,
	); err != nil {
		return Run{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Run{}, false, err
	}
	s.indexRun(ctx, r.RequestID, r.BotID)
	return r, true, nil
}

func (s *Store) AppendUserMessage(ctx context.Context, botID, threadID, runID, content string) error {
	adb, err := s.actorDB(botID)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	_, err = adb.ExecContext(ctx, `
		INSERT INTO messages (thread_id, run_id, role, content, tool_calls_json, tool_call_id, tokens, created_at)
		VALUES (?, ?, 'user', ?, '[]', '', ?, ?)`,
		threadID, runID, content, EstimateTokens(content), now,
	)
	return err
}

func (s *Store) GetRun(ctx context.Context, requestID string) (Run, error) {
	botID, err := s.botForRun(ctx, requestID)
	if err != nil {
		return Run{}, err
	}
	adb, err := s.actorDB(botID)
	if err != nil {
		return Run{}, err
	}
	var r Run
	err = adb.QueryRowContext(ctx, `
		SELECT request_id, bot_id, thread_id, prompt, status, final_answer, error, trace_id, parent_span_id, created_at, updated_at
		FROM runs WHERE request_id = ?`, requestID,
	).Scan(&r.RequestID, &r.BotID, &r.ThreadID, &r.Prompt, &r.Status, &r.FinalAnswer, &r.Error, &r.TraceID, &r.ParentSpanID, &r.CreatedAt, &r.UpdatedAt)
	return r, err
}

func (s *Store) ClaimNextRun(ctx context.Context, botID string) (*Run, error) {
	adb, err := s.actorDB(botID)
	if err != nil {
		return nil, err
	}
	tx, err := adb.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var r Run
	err = tx.QueryRowContext(ctx, `
		SELECT request_id, bot_id, thread_id, prompt, status, final_answer, error, trace_id, parent_span_id, created_at, updated_at
		FROM runs WHERE bot_id = ? AND status IN ('queued', 'running')
		ORDER BY created_at ASC LIMIT 1`, botID,
	).Scan(&r.RequestID, &r.BotID, &r.ThreadID, &r.Prompt, &r.Status, &r.FinalAnswer, &r.Error, &r.TraceID, &r.ParentSpanID, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx, `UPDATE runs SET status = 'running', updated_at = ? WHERE request_id = ?`, now, r.RequestID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	r.Status = "running"
	r.UpdatedAt = now
	return &r, nil
}

func (s *Store) CompleteRun(ctx context.Context, requestID, status, finalAnswer, errMsg string) error {
	botID, err := s.botForRun(ctx, requestID)
	if err != nil {
		return err
	}
	adb, err := s.actorDB(botID)
	if err != nil {
		return err
	}
	_, err = adb.ExecContext(ctx, `
		UPDATE runs SET status = ?, final_answer = ?, error = ?, updated_at = ?
		WHERE request_id = ?`,
		status, finalAnswer, errMsg, time.Now().UnixMilli(), requestID,
	)
	return err
}

func (s *Store) SaveAssistantTurn(ctx context.Context, run Run, content string, calls []ToolCall, tasks []ToolTask) error {
	adb, err := s.actorDB(run.BotID)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	rawCalls, err := json.Marshal(calls)
	if err != nil {
		return err
	}
	tokens := EstimateTokens(content) + EstimateTokens(string(rawCalls))
	tx, err := adb.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO messages (thread_id, run_id, role, content, tool_calls_json, tool_call_id, tokens, created_at)
		VALUES (?, ?, 'assistant', ?, ?, '', ?, ?)`,
		run.ThreadID, run.RequestID, content, string(rawCalls), tokens, now,
	); err != nil {
		return err
	}
	var taskIDs []string
	for _, t := range tasks {
		if t.ID == "" {
			t.ID = uuid.NewString()
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO tool_tasks
			(id, run_id, thread_id, bot_id, tool_call_id, tool_name, args_json, replay_policy, status, session_file, pid, attempts, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, 0, 0, ?, ?)`,
			t.ID, run.RequestID, run.ThreadID, run.BotID, t.ToolCallID, t.ToolName, t.ArgsJSON, t.ReplayPolicy, t.SessionFile, now, now,
		); err != nil {
			return err
		}
		taskIDs = append(taskIDs, t.ID)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, tid := range taskIDs {
		s.indexTask(ctx, tid, run.BotID)
	}
	return nil
}

func (s *Store) ListRunToolTasks(ctx context.Context, runID string) ([]ToolTask, error) {
	botID, err := s.botForRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	adb, err := s.actorDB(botID)
	if err != nil {
		return nil, err
	}
	rows, err := adb.QueryContext(ctx, `
		SELECT id, run_id, thread_id, bot_id, tool_call_id, tool_name, args_json, replay_policy, status, result, error, session_file, pid, attempts, created_at, updated_at
		FROM tool_tasks WHERE run_id = ? ORDER BY created_at ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ToolTask
	for rows.Next() {
		var t ToolTask
		if err := rows.Scan(&t.ID, &t.RunID, &t.ThreadID, &t.BotID, &t.ToolCallID, &t.ToolName, &t.ArgsJSON, &t.ReplayPolicy, &t.Status, &t.Result, &t.Error, &t.SessionFile, &t.PID, &t.Attempts, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) StartToolTask(ctx context.Context, taskID string, pid int) error {
	botID, err := s.botForTask(ctx, taskID)
	if err != nil {
		return err
	}
	adb, err := s.actorDB(botID)
	if err != nil {
		return err
	}
	_, err = adb.ExecContext(ctx, `
		UPDATE tool_tasks SET status = 'running', pid = ?, attempts = attempts + 1, updated_at = ?
		WHERE id = ?`, pid, time.Now().UnixMilli(), taskID)
	return err
}

func (s *Store) SetToolTaskPID(ctx context.Context, taskID string, pid int) error {
	botID, err := s.botForTask(ctx, taskID)
	if err != nil {
		return err
	}
	adb, err := s.actorDB(botID)
	if err != nil {
		return err
	}
	_, err = adb.ExecContext(ctx, `UPDATE tool_tasks SET pid = ?, updated_at = ? WHERE id = ?`, pid, time.Now().UnixMilli(), taskID)
	return err
}

func (s *Store) CompleteToolTask(ctx context.Context, t ToolTask, result, errMsg string) error {
	adb, err := s.actorDB(t.BotID)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	status := "done"
	msgContent := result
	if errMsg != "" {
		status = "failed"
		msgContent = "error: " + errMsg
	}
	tx, err := adb.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		UPDATE tool_tasks SET status = ?, result = ?, error = ?, pid = 0, updated_at = ?
		WHERE id = ?`, status, result, errMsg, now, t.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO messages (thread_id, run_id, role, content, tool_calls_json, tool_call_id, tokens, created_at)
		VALUES (?, ?, 'tool', ?, '[]', ?, ?, ?)`,
		t.ThreadID, t.RunID, msgContent, t.ToolCallID, EstimateTokens(msgContent), now,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RecoverInterrupted(ctx context.Context) (replayed int64, paused int64, err error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT bot_id FROM run_index`)
	if err != nil {
		return 0, 0, err
	}
	var botIDs []string
	for rows.Next() {
		var bid string
		if err := rows.Scan(&bid); err == nil && bid != "" {
			botIDs = append(botIDs, bid)
		}
	}
	rows.Close()
	now := time.Now().UnixMilli()
	for _, botID := range botIDs {
		adb, err := s.actorDB(botID)
		if err != nil {
			continue
		}
		tx, err := adb.BeginTx(ctx, nil)
		if err != nil {
			continue
		}
		res1, err := tx.ExecContext(ctx, `
			UPDATE tool_tasks SET status = 'pending', pid = 0, updated_at = ?
			WHERE status = 'running' AND replay_policy = 'safe'`, now)
		if err != nil {
			_ = tx.Rollback()
			continue
		}
		n1, _ := res1.RowsAffected()
		replayed += n1

		res2, err := tx.ExecContext(ctx, `
			UPDATE tool_tasks SET status = 'needs_human', pid = 0, error = 'interrupted non-replayable tool call', updated_at = ?
			WHERE status = 'running' AND replay_policy != 'safe'`, now)
		if err != nil {
			_ = tx.Rollback()
			continue
		}
		n2, _ := res2.RowsAffected()
		paused += n2

		_, _ = tx.ExecContext(ctx, `
			UPDATE runs SET status = 'needs_human', updated_at = ?
			WHERE request_id IN (SELECT run_id FROM tool_tasks WHERE status = 'needs_human')`, now)
		_, _ = tx.ExecContext(ctx, `
			UPDATE runs SET status = 'queued', updated_at = ?
			WHERE status = 'running'`, now)
		_ = tx.Commit()
		var activeRuns int
		_ = adb.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs WHERE status IN ('queued', 'running')`).Scan(&activeRuns)
		if activeRuns == 0 {
			_ = s.SleepActor(botID)
		}
	}
	return replayed, paused, nil
}

func (s *Store) ListMessages(ctx context.Context, threadID string) ([]Message, error) {
	botID, err := s.botForThread(ctx, threadID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	adb, err := s.actorDB(botID)
	if err != nil {
		return nil, err
	}
	rows, err := adb.QueryContext(ctx, `
		SELECT id, thread_id, run_id, role, content, tool_calls_json, tool_call_id, tokens, created_at
		FROM messages WHERE thread_id = ? ORDER BY id ASC`, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		var rawCalls string
		if err := rows.Scan(&m.ID, &m.ThreadID, &m.RunID, &m.Role, &m.Content, &rawCalls, &m.ToolCallID, &m.Tokens, &m.CreatedAt); err != nil {
			return nil, err
		}
		if rawCalls != "" && rawCalls != "[]" {
			_ = json.Unmarshal([]byte(rawCalls), &m.ToolCalls)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) LatestCompaction(ctx context.Context, threadID string) (*Compaction, error) {
	botID, err := s.botForThread(ctx, threadID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	adb, err := s.actorDB(botID)
	if err != nil {
		return nil, err
	}
	var c Compaction
	err = adb.QueryRowContext(ctx, `
		SELECT id, thread_id, summary, first_kept_message_id, created_at
		FROM compactions WHERE thread_id = ? ORDER BY id DESC LIMIT 1`, threadID,
	).Scan(&c.ID, &c.ThreadID, &c.Summary, &c.FirstKeptMessageID, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Store) SaveCompaction(ctx context.Context, threadID, summary string, firstKeptID int64) (Compaction, error) {
	botID, err := s.botForThread(ctx, threadID)
	if err != nil {
		return Compaction{}, err
	}
	adb, err := s.actorDB(botID)
	if err != nil {
		return Compaction{}, err
	}
	now := time.Now().UnixMilli()
	res, err := adb.ExecContext(ctx, `
		INSERT INTO compactions (thread_id, summary, first_kept_message_id, created_at)
		VALUES (?, ?, ?, ?)`, threadID, summary, firstKeptID, now)
	if err != nil {
		return Compaction{}, err
	}
	id, _ := res.LastInsertId()
	return Compaction{ID: id, ThreadID: threadID, Summary: summary, FirstKeptMessageID: firstKeptID, CreatedAt: now}, nil
}

func (s *Store) EnqueueInbox(ctx context.Context, m InboxMessage) (InboxMessage, bool, error) {
	adb, err := s.actorDB(m.ToBotID)
	if err != nil {
		return InboxMessage{}, false, err
	}
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	if m.IdempotencyKey == "" {
		m.IdempotencyKey = m.ID
	}
	m.Status = "pending"
	m.CreatedAt = time.Now().UnixMilli()
	res, err := adb.ExecContext(ctx, `
		INSERT OR IGNORE INTO inbox (id, idempotency_key, to_bot_id, from_bot_id, thread_id, body, trace_id, parent_span_id, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?)`,
		m.ID, m.IdempotencyKey, m.ToBotID, m.FromBotID, m.ThreadID, m.Body, m.TraceID, m.ParentSpanID, m.CreatedAt)
	if err != nil {
		return InboxMessage{}, false, err
	}
	n, _ := res.RowsAffected()
	return m, n > 0, nil
}

func (s *Store) ClaimNextInbox(ctx context.Context, botID string) (*InboxMessage, error) {
	adb, err := s.actorDB(botID)
	if err != nil {
		return nil, err
	}
	tx, err := adb.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var m InboxMessage
	err = tx.QueryRowContext(ctx, `
		SELECT id, idempotency_key, to_bot_id, from_bot_id, thread_id, body, trace_id, parent_span_id, status, created_at
		FROM inbox WHERE to_bot_id = ? AND status = 'pending'
		ORDER BY created_at ASC LIMIT 1`, botID,
	).Scan(&m.ID, &m.IdempotencyKey, &m.ToBotID, &m.FromBotID, &m.ThreadID, &m.Body, &m.TraceID, &m.ParentSpanID, &m.Status, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE inbox SET status = 'done' WHERE id = ?`, m.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	m.Status = "done"
	return &m, nil
}

func (s *Store) ListThreads(ctx context.Context, botID string) ([]Thread, error) {
	adb, err := s.actorDB(botID)
	if err != nil {
		return nil, err
	}
	rows, err := adb.QueryContext(ctx, `SELECT id, bot_id, title, created_at FROM threads WHERE bot_id = ? ORDER BY created_at DESC`, botID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Thread
	for rows.Next() {
		var t Thread
		if err := rows.Scan(&t.ID, &t.BotID, &t.Title, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) ClearStaleRuns(ctx context.Context) (int64, error) {
	bots, err := s.ListBots(ctx)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, b := range bots {
		adb, err := s.actorDB(b.ID)
		if err != nil {
			continue
		}
		res, err := adb.ExecContext(ctx, `DELETE FROM runs WHERE status IN ('done', 'failed')`)
		if err != nil {
			continue
		}
		n, _ := res.RowsAffected()
		total += n
		_, _ = adb.ExecContext(ctx, `DELETE FROM tool_tasks WHERE run_id NOT IN (SELECT request_id FROM runs)`)
	}
	return total, nil
}

func (s *Store) ListBotRuns(ctx context.Context, botID string) ([]Run, error) {
	adb, err := s.actorDB(botID)
	if err != nil {
		return nil, err
	}
	rows, err := adb.QueryContext(ctx, `
		SELECT request_id, bot_id, thread_id, prompt, status, final_answer, error, trace_id, parent_span_id, created_at, updated_at
		FROM runs WHERE bot_id = ? ORDER BY created_at DESC LIMIT 30`, botID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var r Run
		if err := rows.Scan(&r.RequestID, &r.BotID, &r.ThreadID, &r.Prompt, &r.Status, &r.FinalAnswer, &r.Error, &r.TraceID, &r.ParentSpanID, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ApproveToolTask(ctx context.Context, taskID string) (string, error) {
	botID, err := s.botForTask(ctx, taskID)
	if err != nil {
		return "", err
	}
	adb, err := s.actorDB(botID)
	if err != nil {
		return "", err
	}
	var runID string
	err = adb.QueryRowContext(ctx, `SELECT run_id FROM tool_tasks WHERE id = ?`, taskID).Scan(&runID)
	if err != nil {
		return "", err
	}
	now := time.Now().UnixMilli()
	tx, err := adb.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE tool_tasks SET status = 'pending', error = '', updated_at = ? WHERE id = ?`, now, taskID); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE runs SET status = 'queued', error = '', updated_at = ? WHERE request_id = ?`, now, runID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return botID, nil
}

type ACPEvent struct {
	ID        int64  `json:"id"`
	TaskID    string `json:"task_id"`
	BotID     string `json:"bot_id"`
	SessionID string `json:"session_id"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	RawJSON   string `json:"raw_json"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Store) AppendACPEvent(ctx context.Context, ev ACPEvent) error {
	adb, err := s.actorDB(ev.BotID)
	if err != nil {
		return err
	}
	_, err = adb.ExecContext(ctx, `
		INSERT INTO acp_events (task_id, bot_id, session_id, kind, text, raw_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ev.TaskID, ev.BotID, ev.SessionID, ev.Kind, ev.Text, ev.RawJSON, time.Now().UnixMilli(),
	)
	return err
}

func (s *Store) ListACPEvents(ctx context.Context, taskID string) ([]ACPEvent, error) {
	botID, err := s.botForTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	adb, err := s.actorDB(botID)
	if err != nil {
		return nil, err
	}
	rows, err := adb.QueryContext(ctx, `
		SELECT id, task_id, bot_id, session_id, kind, text, raw_json, created_at
		FROM acp_events WHERE task_id = ? ORDER BY id ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ACPEvent
	for rows.Next() {
		var ev ACPEvent
		if err := rows.Scan(&ev.ID, &ev.TaskID, &ev.BotID, &ev.SessionID, &ev.Kind, &ev.Text, &ev.RawJSON, &ev.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

type TelemetrySpan struct {
	ID           int64  `json:"id"`
	BotID        string `json:"bot_id"`
	RunID        string `json:"run_id"`
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	Provider     string `json:"provider,omitempty"`
	Model        string `json:"model,omitempty"`
	Status       string `json:"status"`
	LatencyMS    int64  `json:"latency_ms"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
	Error        string `json:"error,omitempty"`
	CreatedAt    int64  `json:"created_at"`
}

func (s *Store) RecordSpan(ctx context.Context, sp TelemetrySpan) error {
	if sp.CreatedAt == 0 {
		sp.CreatedAt = time.Now().UnixMilli()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO telemetry_spans (bot_id, run_id, kind, name, provider, model, status, latency_ms, input_tokens, output_tokens, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sp.BotID, sp.RunID, sp.Kind, sp.Name, sp.Provider, sp.Model, sp.Status, sp.LatencyMS, sp.InputTokens, sp.OutputTokens, sp.Error, sp.CreatedAt,
	)
	return err
}

func (s *Store) ListSpans(ctx context.Context, botID string, limit int) ([]TelemetrySpan, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if botID != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, bot_id, run_id, kind, name, provider, model, status, latency_ms, input_tokens, output_tokens, error, created_at
			FROM telemetry_spans WHERE bot_id = ? ORDER BY id DESC LIMIT ?`, botID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, bot_id, run_id, kind, name, provider, model, status, latency_ms, input_tokens, output_tokens, error, created_at
			FROM telemetry_spans ORDER BY id DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TelemetrySpan
	for rows.Next() {
		var sp TelemetrySpan
		if err := rows.Scan(&sp.ID, &sp.BotID, &sp.RunID, &sp.Kind, &sp.Name, &sp.Provider, &sp.Model, &sp.Status, &sp.LatencyMS, &sp.InputTokens, &sp.OutputTokens, &sp.Error, &sp.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

func EstimateTokens(text string) int {
	if len(text) == 0 {
		return 0
	}
	n := len(text) / 4
	if n < 1 {
		return 1
	}
	return n
}
