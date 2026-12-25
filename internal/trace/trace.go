package trace

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "github.com/ncruces/go-sqlite3/driver"
	_ "modernc.org/sqlite"
)

type ctxKey int

const (
	ctxTraceID ctxKey = iota + 1
	ctxSpanID
)

type Span struct {
	SpanID         string         `json:"span_id"`
	TraceID        string         `json:"trace_id"`
	ParentSpanID   string         `json:"parent_span_id,omitempty"`
	Operation      string         `json:"operation"`
	Name           string         `json:"name"`
	AgentID        string         `json:"agent_id,omitempty"`
	AgentName      string         `json:"agent_name,omitempty"`
	ConversationID string         `json:"conversation_id,omitempty"`
	Provider       string         `json:"provider,omitempty"`
	Model          string         `json:"model,omitempty"`
	Status         string         `json:"status"`
	StartedAt      int64          `json:"started_at"`
	EndedAt        int64          `json:"ended_at"`
	LatencyMS      int64          `json:"latency_ms"`
	InputTokens    int            `json:"input_tokens"`
	OutputTokens   int            `json:"output_tokens"`
	Attributes     map[string]any `json:"attributes"`
	InputJSON      string         `json:"input_json,omitempty"`
	OutputJSON     string         `json:"output_json,omitempty"`
	Error          string         `json:"error,omitempty"`
}

type TraceSummary struct {
	TraceID      string `json:"trace_id"`
	RootName     string `json:"root_name"`
	AgentName    string `json:"agent_name"`
	Status       string `json:"status"`
	SpanCount    int    `json:"span_count"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
	LatencyMS    int64  `json:"latency_ms"`
	StartedAt    int64  `json:"started_at"`
}

type Tracer struct {
	db *sql.DB
}

func Open(path string) (*Tracer, error) {
	driverName := "sqlite"
	dsn := path
	if strings.Contains(path, "vfs=") {
		driverName = "sqlite3"
	} else if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		dsn = fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", path)
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if driverName == "sqlite3" {
		if _, err := db.Exec(`PRAGMA journal_mode=MEMORY;`); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	t := &Tracer{db: db}
	if err := t.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return t, nil
}

func (t *Tracer) Close() error {
	return t.db.Close()
}

func (t *Tracer) migrate() error {
	_, err := t.db.Exec(`
	CREATE TABLE IF NOT EXISTS otel_spans (
		span_id TEXT PRIMARY KEY,
		trace_id TEXT NOT NULL,
		parent_span_id TEXT NOT NULL DEFAULT '',
		operation TEXT NOT NULL,
		name TEXT NOT NULL,
		agent_id TEXT NOT NULL DEFAULT '',
		agent_name TEXT NOT NULL DEFAULT '',
		conversation_id TEXT NOT NULL DEFAULT '',
		provider TEXT NOT NULL DEFAULT '',
		model TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		started_at INTEGER NOT NULL,
		ended_at INTEGER NOT NULL,
		latency_ms INTEGER NOT NULL,
		input_tokens INTEGER NOT NULL DEFAULT 0,
		output_tokens INTEGER NOT NULL DEFAULT 0,
		attributes_json TEXT NOT NULL DEFAULT '{}',
		input_json TEXT NOT NULL DEFAULT '',
		output_json TEXT NOT NULL DEFAULT '',
		error TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS idx_otel_trace ON otel_spans(trace_id, started_at);
	CREATE INDEX IF NOT EXISTS idx_otel_started ON otel_spans(started_at DESC);
	`)
	return err
}

func WithTrace(ctx context.Context, traceID, parentSpanID string) context.Context {
	if traceID != "" {
		ctx = context.WithValue(ctx, ctxTraceID, traceID)
	}
	if parentSpanID != "" {
		ctx = context.WithValue(ctx, ctxSpanID, parentSpanID)
	}
	return ctx
}

func TraceIDFrom(ctx context.Context) string {
	v, _ := ctx.Value(ctxTraceID).(string)
	return v
}

func SpanIDFrom(ctx context.Context) string {
	v, _ := ctx.Value(ctxSpanID).(string)
	return v
}

type SpanBuilder struct {
	tracer *Tracer
	span   Span
}

func (t *Tracer) Start(ctx context.Context, operation, name string) (context.Context, *SpanBuilder) {
	traceID := TraceIDFrom(ctx)
	if traceID == "" {
		traceID = "tr_" + uuid.NewString()[:12]
	}
	parentID := SpanIDFrom(ctx)
	spanID := "sp_" + uuid.NewString()[:12]

	attrs := map[string]any{
		"gen_ai.operation.name": operation,
	}
	sb := &SpanBuilder{
		tracer: t,
		span: Span{
			SpanID:       spanID,
			TraceID:      traceID,
			ParentSpanID: parentID,
			Operation:    operation,
			Name:         name,
			Status:       "ok",
			StartedAt:    time.Now().UnixMilli(),
			Attributes:   attrs,
		},
	}
	childCtx := WithTrace(ctx, traceID, spanID)
	return childCtx, sb
}

func (b *SpanBuilder) TraceID() string { return b.span.TraceID }
func (b *SpanBuilder) SpanID() string  { return b.span.SpanID }

func (b *SpanBuilder) SetAgent(id, name, convID string) *SpanBuilder {
	b.span.AgentID = id
	b.span.AgentName = name
	b.span.ConversationID = convID
	if id != "" {
		b.span.Attributes["gen_ai.agent.id"] = id
	}
	if name != "" {
		b.span.Attributes["gen_ai.agent.name"] = name
	}
	if convID != "" {
		b.span.Attributes["gen_ai.conversation.id"] = convID
	}
	return b
}

func (b *SpanBuilder) SetModel(provider, model string) *SpanBuilder {
	b.span.Provider = provider
	b.span.Model = model
	if provider != "" {
		b.span.Attributes["gen_ai.provider.name"] = provider
	}
	if model != "" {
		b.span.Attributes["gen_ai.request.model"] = model
	}
	return b
}

func (b *SpanBuilder) SetTool(name, callID string) *SpanBuilder {
	if name != "" {
		b.span.Attributes["gen_ai.tool.name"] = name
	}
	if callID != "" {
		b.span.Attributes["gen_ai.tool.call.id"] = callID
	}
	return b
}

func (b *SpanBuilder) SetAttr(k string, v any) *SpanBuilder {
	b.span.Attributes[k] = v
	return b
}

func (b *SpanBuilder) SetInput(v any) *SpanBuilder {
	b.span.InputJSON = marshalCompact(v)
	return b
}

func (b *SpanBuilder) SetUsage(inTok, outTok int) *SpanBuilder {
	b.span.InputTokens = inTok
	b.span.OutputTokens = outTok
	b.span.Attributes["gen_ai.usage.input_tokens"] = inTok
	b.span.Attributes["gen_ai.usage.output_tokens"] = outTok
	return b
}

func (b *SpanBuilder) End(output any, err error) {
	if b == nil || b.tracer == nil {
		return
	}
	b.span.EndedAt = time.Now().UnixMilli()
	b.span.LatencyMS = b.span.EndedAt - b.span.StartedAt
	if output != nil {
		b.span.OutputJSON = marshalCompact(output)
	}
	if err != nil {
		b.span.Status = "error"
		b.span.Error = err.Error()
	}
	rawAttrs, _ := json.Marshal(b.span.Attributes)
	_, _ = b.tracer.db.Exec(`
		INSERT OR REPLACE INTO otel_spans
		(span_id, trace_id, parent_span_id, operation, name, agent_id, agent_name, conversation_id, provider, model, status, started_at, ended_at, latency_ms, input_tokens, output_tokens, attributes_json, input_json, output_json, error)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.span.SpanID, b.span.TraceID, b.span.ParentSpanID, b.span.Operation, b.span.Name,
		b.span.AgentID, b.span.AgentName, b.span.ConversationID, b.span.Provider, b.span.Model,
		b.span.Status, b.span.StartedAt, b.span.EndedAt, b.span.LatencyMS,
		b.span.InputTokens, b.span.OutputTokens, string(rawAttrs),
		b.span.InputJSON, b.span.OutputJSON, b.span.Error,
	)
}

func (t *Tracer) ListTraces(ctx context.Context, limit int) ([]TraceSummary, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := t.db.QueryContext(ctx, `
		SELECT
			trace_id,
			COALESCE(MAX(CASE WHEN parent_span_id = '' THEN name END), MAX(name)),
			COALESCE(MAX(CASE WHEN parent_span_id = '' THEN agent_name END), MAX(agent_name)),
			CASE WHEN SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END) > 0 THEN 'error' ELSE 'ok' END,
			COUNT(*),
			SUM(input_tokens),
			SUM(output_tokens),
			MAX(ended_at) - MIN(started_at),
			MIN(started_at)
		FROM otel_spans
		GROUP BY trace_id
		ORDER BY MIN(started_at) DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TraceSummary
	for rows.Next() {
		var ts TraceSummary
		if err := rows.Scan(&ts.TraceID, &ts.RootName, &ts.AgentName, &ts.Status, &ts.SpanCount, &ts.InputTokens, &ts.OutputTokens, &ts.LatencyMS, &ts.StartedAt); err != nil {
			return nil, err
		}
		out = append(out, ts)
	}
	return out, rows.Err()
}

func (t *Tracer) GetTrace(ctx context.Context, traceID string) ([]Span, error) {
	rows, err := t.db.QueryContext(ctx, `
		SELECT span_id, trace_id, parent_span_id, operation, name, agent_id, agent_name, conversation_id, provider, model, status, started_at, ended_at, latency_ms, input_tokens, output_tokens, attributes_json, input_json, output_json, error
		FROM otel_spans WHERE trace_id = ? ORDER BY started_at ASC`, traceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Span
	for rows.Next() {
		var sp Span
		var rawAttrs string
		if err := rows.Scan(&sp.SpanID, &sp.TraceID, &sp.ParentSpanID, &sp.Operation, &sp.Name, &sp.AgentID, &sp.AgentName, &sp.ConversationID, &sp.Provider, &sp.Model, &sp.Status, &sp.StartedAt, &sp.EndedAt, &sp.LatencyMS, &sp.InputTokens, &sp.OutputTokens, &rawAttrs, &sp.InputJSON, &sp.OutputJSON, &sp.Error); err != nil {
			return nil, err
		}
		sp.Attributes = make(map[string]any)
		_ = json.Unmarshal([]byte(rawAttrs), &sp.Attributes)
		out = append(out, sp)
	}
	return out, rows.Err()
}

func marshalCompact(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
