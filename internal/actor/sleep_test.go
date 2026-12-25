package actor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/simonbalfe/clankr/internal/llm"
	"github.com/simonbalfe/clankr/internal/store"
)

func TestPerActorSQLiteSleepAndColdWake(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "registry.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	bot1, err := st.CreateBot(ctx, store.Bot{Name: "alpha", Role: "Alpha", Model: "mock"})
	if err != nil {
		t.Fatal(err)
	}
	bot2, err := st.CreateBot(ctx, store.Bot{Name: "beta", Role: "Beta", Model: "mock"})
	if err != nil {
		t.Fatal(err)
	}

	fc := &scriptedLLM{handler: func(n int, req llm.ChatRequest) llm.ChatResponse {
		if n == 1 {
			return llm.ChatResponse{Content: "first reply"}
		}
		return llm.ChatResponse{Content: "second reply"}
	}}
	sup := NewSupervisor(st, fc, &fakeRunner{}, t.TempDir())
	sup.IdleTimeout = 120 * time.Millisecond
	if err := sup.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer sup.Stop()

	if sup.AwakeCount() != 0 || st.ActiveActorDBCount() != 0 {
		t.Fatalf("expected 0 awake actors on cold start, got awake=%d dbs=%d", sup.AwakeCount(), st.ActiveActorDBCount())
	}

	run1, _, err := sup.Submit(ctx, store.Run{BotID: bot1.ID, Prompt: "hello alpha"})
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r, err := st.GetRun(ctx, run1.RequestID)
		if err == nil && r.Status == "done" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	actor1File := filepath.Join(dir, "actors", bot1.ID+".sqlite")
	if _, err := os.Stat(actor1File); err != nil {
		t.Fatalf("expected isolated sqlite file for bot1 at %s: %v", actor1File, err)
	}
	actor2File := filepath.Join(dir, "actors", bot2.ID+".sqlite")
	if _, err := os.Stat(actor2File); !os.IsNotExist(err) {
		t.Fatalf("expected bot2 to remain cold without sqlite file, err=%v", err)
	}

	sleepDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(sleepDeadline) {
		if !sup.IsAwake(bot1.ID) && !st.IsActorDBOpen(bot1.ID) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if sup.IsAwake(bot1.ID) || st.IsActorDBOpen(bot1.ID) {
		t.Fatalf("expected bot1 to sleep after idle timeout (awake=%v dbOpen=%v)", sup.IsAwake(bot1.ID), st.IsActorDBOpen(bot1.ID))
	}

	run2, _, err := sup.Submit(ctx, store.Run{BotID: bot1.ID, ThreadID: run1.ThreadID, Prompt: "wake up alpha"})
	if err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r, err := st.GetRun(ctx, run2.RequestID)
		if err == nil && r.Status == "done" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	msgs, err := st.ListMessages(ctx, run1.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 4 {
		t.Fatalf("expected 4 messages across sleep/cold-wake, got %d", len(msgs))
	}
}
