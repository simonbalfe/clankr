package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const actorSchema = `
CREATE TABLE IF NOT EXISTS threads (
	id TEXT PRIMARY KEY,
	bot_id TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS runs (
	request_id TEXT PRIMARY KEY,
	bot_id TEXT NOT NULL,
	thread_id TEXT NOT NULL REFERENCES threads(id),
	prompt TEXT NOT NULL,
	status TEXT NOT NULL,
	final_answer TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	trace_id TEXT NOT NULL DEFAULT '',
	parent_span_id TEXT NOT NULL DEFAULT '',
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
	bot_id TEXT NOT NULL,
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
	to_bot_id TEXT NOT NULL,
	from_bot_id TEXT NOT NULL,
	thread_id TEXT NOT NULL,
	body TEXT NOT NULL,
	trace_id TEXT NOT NULL DEFAULT '',
	parent_span_id TEXT NOT NULL DEFAULT '',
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
CREATE INDEX IF NOT EXISTS idx_actor_runs_bot_status ON runs(bot_id, status, created_at);
CREATE INDEX IF NOT EXISTS idx_actor_messages_thread ON messages(thread_id, id);
CREATE INDEX IF NOT EXISTS idx_actor_tasks_run ON tool_tasks(run_id, created_at);
CREATE INDEX IF NOT EXISTS idx_actor_inbox_bot_status ON inbox(to_bot_id, status, created_at);
CREATE INDEX IF NOT EXISTS idx_actor_acp_events_task ON acp_events(task_id, id);
`

type actorHandle struct {
	db       *sql.DB
	lastUsed time.Time
}

func (s *Store) actorDSN(botID string) (string, error) {
	if s.isVFS {
		vfsName := "objvfs"
		if idx := strings.Index(s.basePath, "?"); idx >= 0 {
			if q, err := url.ParseQuery(s.basePath[idx+1:]); err == nil && q.Get("vfs") != "" {
				vfsName = q.Get("vfs")
			}
		}
		return fmt.Sprintf("file:actors/%s.db?vfs=%s", botID, vfsName), nil
	}
	if s.basePath == ":memory:" || strings.HasPrefix(s.basePath, "file::memory:") {
		return fmt.Sprintf("file:actor_%s_%s?mode=memory&cache=shared", s.memPrefix, botID), nil
	}
	dir := filepath.Join(filepath.Dir(s.basePath), "actors")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(dir, botID+".sqlite"), nil
}

func (s *Store) actorDB(botID string) (*sql.DB, error) {
	if botID == "" {
		return nil, fmt.Errorf("bot_id is required")
	}
	s.actorsMu.Lock()
	if h, ok := s.actors[botID]; ok {
		h.lastUsed = time.Now()
		db := h.db
		s.actorsMu.Unlock()
		return db, nil
	}
	s.actorsMu.Unlock()

	dsn, err := s.actorDSN(botID)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if s.isVFS {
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
	if _, err := db.Exec(actorSchema); err != nil {
		_ = db.Close()
		return nil, err
	}

	s.migrateLegacyActorData(context.Background(), botID, db)

	s.actorsMu.Lock()
	if existing, ok := s.actors[botID]; ok {
		existing.lastUsed = time.Now()
		s.actorsMu.Unlock()
		_ = db.Close()
		return existing.db, nil
	}
	s.actors[botID] = &actorHandle{db: db, lastUsed: time.Now()}
	s.actorsMu.Unlock()
	return db, nil
}

func (s *Store) SleepActor(botID string) error {
	s.actorsMu.Lock()
	h, ok := s.actors[botID]
	if ok {
		delete(s.actors, botID)
	}
	s.actorsMu.Unlock()
	if !ok {
		return nil
	}
	return h.db.Close()
}

func (s *Store) ActiveActorDBCount() int {
	s.actorsMu.Lock()
	defer s.actorsMu.Unlock()
	return len(s.actors)
}

func (s *Store) IsActorDBOpen(botID string) bool {
	s.actorsMu.Lock()
	defer s.actorsMu.Unlock()
	_, ok := s.actors[botID]
	return ok
}

func (s *Store) indexThread(ctx context.Context, threadID, botID string) {
	_, _ = s.db.ExecContext(ctx, `INSERT OR REPLACE INTO thread_index (thread_id, bot_id) VALUES (?, ?)`, threadID, botID)
}

func (s *Store) indexRun(ctx context.Context, runID, botID string) {
	_, _ = s.db.ExecContext(ctx, `INSERT OR REPLACE INTO run_index (request_id, bot_id) VALUES (?, ?)`, runID, botID)
}

func (s *Store) indexTask(ctx context.Context, taskID, botID string) {
	_, _ = s.db.ExecContext(ctx, `INSERT OR REPLACE INTO task_index (task_id, bot_id) VALUES (?, ?)`, taskID, botID)
}

func (s *Store) botForThread(ctx context.Context, threadID string) (string, error) {
	var botID string
	err := s.db.QueryRowContext(ctx, `SELECT bot_id FROM thread_index WHERE thread_id = ?`, threadID).Scan(&botID)
	if err == nil {
		return botID, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		if err2 := s.db.QueryRowContext(ctx, `SELECT bot_id FROM threads WHERE id = ?`, threadID).Scan(&botID); err2 == nil {
			s.indexThread(ctx, threadID, botID)
			return botID, nil
		}
	}
	return "", err
}

func (s *Store) botForRun(ctx context.Context, runID string) (string, error) {
	var botID string
	err := s.db.QueryRowContext(ctx, `SELECT bot_id FROM run_index WHERE request_id = ?`, runID).Scan(&botID)
	if err == nil {
		return botID, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		if err2 := s.db.QueryRowContext(ctx, `SELECT bot_id FROM runs WHERE request_id = ?`, runID).Scan(&botID); err2 == nil {
			s.indexRun(ctx, runID, botID)
			return botID, nil
		}
	}
	return "", err
}

func (s *Store) botForTask(ctx context.Context, taskID string) (string, error) {
	var botID string
	err := s.db.QueryRowContext(ctx, `SELECT bot_id FROM task_index WHERE task_id = ?`, taskID).Scan(&botID)
	if err == nil {
		return botID, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		if err2 := s.db.QueryRowContext(ctx, `SELECT bot_id FROM tool_tasks WHERE id = ?`, taskID).Scan(&botID); err2 == nil {
			s.indexTask(ctx, taskID, botID)
			return botID, nil
		}
	}
	return "", err
}

func (s *Store) migrateLegacyActorData(ctx context.Context, botID string, adb *sql.DB) {
	var existing int
	if err := adb.QueryRowContext(ctx, `SELECT COUNT(*) FROM threads`).Scan(&existing); err != nil || existing > 0 {
		return
	}
	var legacy int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM threads WHERE bot_id = ?`, botID).Scan(&legacy); err != nil || legacy == 0 {
		return
	}

	tx, err := adb.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()

	tRows, err := s.db.QueryContext(ctx, `SELECT id, bot_id, title, created_at FROM threads WHERE bot_id = ?`, botID)
	if err != nil {
		return
	}
	var threadIDs []string
	for tRows.Next() {
		var id, bid, title string
		var ts int64
		if err := tRows.Scan(&id, &bid, &title, &ts); err == nil {
			_, _ = tx.ExecContext(ctx, `INSERT OR IGNORE INTO threads (id, bot_id, title, created_at) VALUES (?, ?, ?, ?)`, id, bid, title, ts)
			threadIDs = append(threadIDs, id)
		}
	}
	tRows.Close()

	rRows, err := s.db.QueryContext(ctx, `SELECT request_id, bot_id, thread_id, prompt, status, final_answer, error, trace_id, parent_span_id, created_at, updated_at FROM runs WHERE bot_id = ?`, botID)
	var runIDs []string
	if err == nil {
		for rRows.Next() {
			var r Run
			if err := rRows.Scan(&r.RequestID, &r.BotID, &r.ThreadID, &r.Prompt, &r.Status, &r.FinalAnswer, &r.Error, &r.TraceID, &r.ParentSpanID, &r.CreatedAt, &r.UpdatedAt); err == nil {
				_, _ = tx.ExecContext(ctx, `INSERT OR IGNORE INTO runs (request_id, bot_id, thread_id, prompt, status, final_answer, error, trace_id, parent_span_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					r.RequestID, r.BotID, r.ThreadID, r.Prompt, r.Status, r.FinalAnswer, r.Error, r.TraceID, r.ParentSpanID, r.CreatedAt, r.UpdatedAt)
				runIDs = append(runIDs, r.RequestID)
			}
		}
		rRows.Close()
	}

	for _, tid := range threadIDs {
		mRows, err := s.db.QueryContext(ctx, `SELECT id, thread_id, run_id, role, content, tool_calls_json, tool_call_id, tokens, created_at FROM messages WHERE thread_id = ?`, tid)
		if err == nil {
			for mRows.Next() {
				var id, ts int64
				var mTid, runID, role, content, callsJSON, callID string
				var tokens int
				if err := mRows.Scan(&id, &mTid, &runID, &role, &content, &callsJSON, &callID, &tokens, &ts); err == nil {
					_, _ = tx.ExecContext(ctx, `INSERT OR IGNORE INTO messages (id, thread_id, run_id, role, content, tool_calls_json, tool_call_id, tokens, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
						id, mTid, runID, role, content, callsJSON, callID, tokens, ts)
				}
			}
			mRows.Close()
		}
		cRows, err := s.db.QueryContext(ctx, `SELECT id, thread_id, summary, first_kept_message_id, created_at FROM compactions WHERE thread_id = ?`, tid)
		if err == nil {
			for cRows.Next() {
				var id, fk, ts int64
				var cTid, sum string
				if err := cRows.Scan(&id, &cTid, &sum, &fk, &ts); err == nil {
					_, _ = tx.ExecContext(ctx, `INSERT OR IGNORE INTO compactions (id, thread_id, summary, first_kept_message_id, created_at) VALUES (?, ?, ?, ?, ?)`,
						id, cTid, sum, fk, ts)
				}
			}
			cRows.Close()
		}
	}

	var taskIDs []string
	ttRows, err := s.db.QueryContext(ctx, `SELECT id, run_id, thread_id, bot_id, tool_call_id, tool_name, args_json, replay_policy, status, result, error, session_file, pid, attempts, created_at, updated_at FROM tool_tasks WHERE bot_id = ?`, botID)
	if err == nil {
		for ttRows.Next() {
			var t ToolTask
			if err := ttRows.Scan(&t.ID, &t.RunID, &t.ThreadID, &t.BotID, &t.ToolCallID, &t.ToolName, &t.ArgsJSON, &t.ReplayPolicy, &t.Status, &t.Result, &t.Error, &t.SessionFile, &t.PID, &t.Attempts, &t.CreatedAt, &t.UpdatedAt); err == nil {
				_, _ = tx.ExecContext(ctx, `INSERT OR IGNORE INTO tool_tasks (id, run_id, thread_id, bot_id, tool_call_id, tool_name, args_json, replay_policy, status, result, error, session_file, pid, attempts, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					t.ID, t.RunID, t.ThreadID, t.BotID, t.ToolCallID, t.ToolName, t.ArgsJSON, t.ReplayPolicy, t.Status, t.Result, t.Error, t.SessionFile, t.PID, t.Attempts, t.CreatedAt, t.UpdatedAt)
				taskIDs = append(taskIDs, t.ID)
			}
		}
		ttRows.Close()
	}

	if err := tx.Commit(); err != nil {
		return
	}
	for _, tid := range threadIDs {
		s.indexThread(ctx, tid, botID)
	}
	for _, rid := range runIDs {
		s.indexRun(ctx, rid, botID)
	}
	for _, id := range taskIDs {
		s.indexTask(ctx, id, botID)
	}
}
