package compact

import (
	"context"
	"strings"
	"testing"

	"github.com/simonbalfe/clankr/internal/llm"
	"github.com/simonbalfe/clankr/internal/store"
)

type fakeLLM struct {
	calls int
}

func (f *fakeLLM) Chat(_ context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	f.calls++
	return llm.ChatResponse{Content: "## Goal\nCompacted summary #" + string(rune('0'+f.calls))}, nil
}

func TestFindCutPointNeverSplitsToolResult(t *testing.T) {
	msgs := []store.Message{
		{ID: 1, Role: "user", Content: "old prompt", Tokens: 50},
		{ID: 2, Role: "assistant", Content: "calling tool", ToolCalls: []store.ToolCall{{ID: "c1"}}, Tokens: 50},
		{ID: 3, Role: "tool", Content: "tool output", ToolCallID: "c1", Tokens: 50},
		{ID: 4, Role: "assistant", Content: "final reply", Tokens: 50},
	}
	cut := FindCutPoint(msgs, 80)
	if cut != 1 {
		t.Fatalf("expected cut=1 (assistant tool call boundary), got %d (role=%s)", cut, msgs[cut].Role)
	}
}

func TestIterativeCompactionAndBuildContext(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx := context.Background()
	bot, err := st.CreateBot(ctx, store.Bot{
		Name:             "planner",
		Role:             "Plan tasks",
		ContextWindow:    200,
		ReserveTokens:    50,
		KeepRecentTokens: 40,
	})
	if err != nil {
		t.Fatal(err)
	}
	r1, _, err := st.SubmitRun(ctx, store.Run{RequestID: "r1", BotID: bot.ID, Prompt: strings.Repeat("a", 300)})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAssistantTurn(ctx, r1, strings.Repeat("b", 300), nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SubmitRun(ctx, store.Run{RequestID: "r2", BotID: bot.ID, ThreadID: r1.ThreadID, Prompt: "short recent question"}); err != nil {
		t.Fatal(err)
	}

	fl := &fakeLLM{}
	comp, did, err := Run(ctx, st, fl, bot, r1.ThreadID, false, "sys")
	if err != nil {
		t.Fatal(err)
	}
	if !did || comp == nil {
		t.Fatalf("expected auto compaction to trigger")
	}
	all, _ := st.ListMessages(ctx, r1.ThreadID)
	active := ActiveMessages(all, comp)
	built := BuildContext("sys", comp, active)
	if len(built) < 3 {
		t.Fatalf("expected system + summary + recent messages, got %d", len(built))
	}
	if !strings.Contains(built[1].Content, "Compacted summary #1") {
		t.Fatalf("expected compaction summary in context, got %q", built[1].Content)
	}
}
