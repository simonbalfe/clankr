package actor

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/simonbalfe/clankr/internal/executor"
	"github.com/simonbalfe/clankr/internal/llm"
	"github.com/simonbalfe/clankr/internal/store"
	"github.com/simonbalfe/clankr/internal/trace"
)

type scriptedLLM struct {
	mu      sync.Mutex
	calls   int
	handler func(callNum int, req llm.ChatRequest) llm.ChatResponse
}

func (s *scriptedLLM) Chat(_ context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	s.mu.Lock()
	s.calls++
	n := s.calls
	s.mu.Unlock()
	return s.handler(n, req), nil
}

type fakeRunner struct {
	mu       sync.Mutex
	attempts int
	resumed  bool
	blockCh  chan struct{}
	started  chan struct{}
}

func (f *fakeRunner) Run(ctx context.Context, req executor.Request) (string, error) {
	f.mu.Lock()
	f.attempts++
	n := f.attempts
	if req.IsResume {
		f.resumed = true
	}
	f.mu.Unlock()
	if n == 1 && f.blockCh != nil {
		close(f.started)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-f.blockCh:
		}
	}
	return "patched main.go and tests pass", nil
}

func waitForRunStatus(t *testing.T, st *store.Store, reqID, want string) store.Run {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		r, err := st.GetRun(context.Background(), reqID)
		if err == nil && r.Status == want {
			return r
		}
		time.Sleep(15 * time.Millisecond)
	}
	r, _ := st.GetRun(context.Background(), reqID)
	t.Fatalf("timed out waiting for run %s status=%s (got %s, err=%s)", reqID, want, r.Status, r.Error)
	return r
}

func TestDurableCrashRecoveryAndIdempotency(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "clankr.sqlite")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	bot, err := st.CreateBot(context.Background(), store.Bot{Name: "coder", Role: "Write Go code"})
	if err != nil {
		t.Fatal(err)
	}

	model := &scriptedLLM{
		handler: func(n int, req llm.ChatRequest) llm.ChatResponse {
			if n == 1 {
				return llm.ChatResponse{
					ToolCalls: []store.ToolCall{{
						ID:   "tc-pi-1",
						Type: "function",
						Function: store.ToolFunction{
							Name:      "run_coding_agent",
							Arguments: `{"prompt":"fix bug in main.go"}`,
						},
					}},
				}
			}
			return llm.ChatResponse{Content: "Fixed main.go and verified tests."}
		},
	}

	runner := &fakeRunner{blockCh: make(chan struct{}), started: make(chan struct{})}
	sup1 := NewSupervisor(st, model, runner, filepath.Join(t.TempDir(), "sessions"))
	if err := sup1.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := sup1.Submit(context.Background(), store.Run{
		RequestID: "job-1",
		BotID:     bot.ID,
		Prompt:    "Fix the bug",
	}); err != nil {
		t.Fatal(err)
	}

	<-runner.started
	sup1.Stop()

	sup2 := NewSupervisor(st, model, runner, filepath.Join(t.TempDir(), "sessions"))
	if err := sup2.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer sup2.Stop()

	done := waitForRunStatus(t, st, "job-1", "done")
	if done.FinalAnswer != "Fixed main.go and verified tests." {
		t.Fatalf("unexpected final answer: %q", done.FinalAnswer)
	}
	if !runner.resumed {
		t.Fatalf("expected Pi executor to resume with IsResume=true after crash")
	}

	callsBefore := model.calls
	again, created, err := sup2.Submit(context.Background(), store.Run{
		RequestID: "job-1",
		BotID:     bot.ID,
		Prompt:    "Fix the bug",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created || again.FinalAnswer != done.FinalAnswer || model.calls != callsBefore {
		t.Fatalf("expected idempotent replay with zero extra LLM calls")
	}
}

func TestBotToBotDurableMessaging(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	planner, _ := st.CreateBot(context.Background(), store.Bot{Name: "planner", Role: "Coordinate"})
	coder, _ := st.CreateBot(context.Background(), store.Bot{Name: "coder", Role: "Implement"})

	var mu sync.Mutex
	coderGotMsg := make(chan string, 1)

	model := &scriptedLLM{
		handler: func(_ int, req llm.ChatRequest) llm.ChatResponse {
			sys := req.Messages[0].Content
			last := req.Messages[len(req.Messages)-1]
			if len(req.Messages) == 2 && sys[:15] == "You are planner" {
				return llm.ChatResponse{
					ToolCalls: []store.ToolCall{{
						ID:   "tc-msg-1",
						Type: "function",
						Function: store.ToolFunction{
							Name:      "send_message",
							Arguments: `{"to":"coder","body":"Build the SQLite store"}`,
						},
					}},
				}
			}
			if sys[:13] == "You are coder" {
				mu.Lock()
				select {
				case coderGotMsg <- last.Content:
				default:
				}
				mu.Unlock()
				return llm.ChatResponse{Content: "SQLite store built."}
			}
			return llm.ChatResponse{Content: "Delegated to coder."}
		},
	}

	sup := NewSupervisor(st, model, nil, "")
	if err := sup.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer sup.Stop()

	if _, _, err := sup.Submit(context.Background(), store.Run{
		RequestID: "plan-1",
		BotID:     planner.ID,
		Prompt:    "Ask coder to build store",
	}); err != nil {
		t.Fatal(err)
	}

	waitForRunStatus(t, st, "plan-1", "done")
	select {
	case msg := <-coderGotMsg:
		if msg == "" {
			t.Fatal("expected non-empty message for coder")
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("coder bot %s never received inbox message", coder.ID)
	}
}

func TestUnifiedOTelTraceAcrossSubagentAndBotHandoff(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	tr, err := trace.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()

	planner, _ := st.CreateBot(context.Background(), store.Bot{Name: "planner", Role: "Plan", Provider: "openrouter", Model: "openai/gpt-4.1"})
	coder, _ := st.CreateBot(context.Background(), store.Bot{Name: "coder", Role: "Code", Provider: "gemini", Model: "gemini-2.5-flash"})

	coderDone := make(chan struct{}, 1)
	model := &scriptedLLM{
		handler: func(_ int, req llm.ChatRequest) llm.ChatResponse {
			sys := req.Messages[0].Content
			if len(req.Messages) == 2 && sys[:15] == "You are planner" {
				return llm.ChatResponse{
					ToolCalls: []store.ToolCall{
						{
							ID:   "tc-sub-1",
							Type: "function",
							Function: store.ToolFunction{
								Name:      "spawn_subagent",
								Arguments: `{"role":"researcher","prompt":"Check SQLite WAL"}`,
							},
						},
						{
							ID:   "tc-msg-2",
							Type: "function",
							Function: store.ToolFunction{
								Name:      "send_message",
								Arguments: `{"to":"coder","body":"Ship it"}`,
							},
						},
					},
				}
			}
			if sys[:26] == "You are a focused subagent" {
				return llm.ChatResponse{Content: "SQLite WAL verified."}
			}
			if sys[:13] == "You are coder" {
				select {
				case coderDone <- struct{}{}:
				default:
				}
				return llm.ChatResponse{Content: "Shipped."}
			}
			return llm.ChatResponse{Content: "All done."}
		},
	}

	sup := NewSupervisor(st, model, nil, "")
	sup.Tracer = tr
	if err := sup.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer sup.Stop()

	if _, _, err := sup.Submit(context.Background(), store.Run{
		RequestID: "trace-run-1",
		BotID:     planner.ID,
		Prompt:    "Research and ship",
	}); err != nil {
		t.Fatal(err)
	}

	waitForRunStatus(t, st, "trace-run-1", "done")
	select {
	case <-coderDone:
	case <-time.After(3 * time.Second):
		t.Fatalf("coder %s did not finish", coder.ID)
	}
	time.Sleep(100 * time.Millisecond)

	traces, err := tr.ListTraces(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(traces) != 1 {
		t.Fatalf("expected 1 unified trace across planner + researcher + coder, got %d", len(traces))
	}
	spans, err := tr.GetTrace(context.Background(), traces[0].TraceID)
	if err != nil {
		t.Fatal(err)
	}
	if len(spans) < 7 {
		t.Fatalf("expected >= 7 nested OTel spans in unified trace, got %d", len(spans))
	}
}
