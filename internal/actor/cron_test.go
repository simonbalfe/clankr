package actor

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/simonbalfe/clankr/internal/llm"
	"github.com/simonbalfe/clankr/internal/store"
)

func TestNextCronTime(t *testing.T) {
	base := time.Date(2026, 12, 25, 10, 7, 0, 0, time.UTC)

	next, err := NextCronTime("every 5m", base)
	if err != nil {
		t.Fatal(err)
	}
	if !next.Equal(base.Add(5 * time.Minute)) {
		t.Fatalf("expected +5m, got %v", next)
	}

	next, err = NextCronTime("*/15 * * * *", base)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 25, 10, 15, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("expected %v, got %v", want, next)
	}

	next, err = NextCronTime("0 9 * * 1-5", base)
	if err != nil {
		t.Fatal(err)
	}
	want = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("expected Monday 09:00 %v, got %v", want, next)
	}

	if _, err := NextCronTime("every 2s", base); err == nil {
		t.Fatal("expected error for <10s interval")
	}
	if _, err := NextCronTime("not a cron", base); err == nil {
		t.Fatal("expected error for invalid cron")
	}
}

func TestDueCronFiresRun(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "cron.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	bot, err := st.CreateBot(ctx, store.Bot{Name: "gtm", Role: "GTM", Model: "mock"})
	if err != nil {
		t.Fatal(err)
	}

	fc := &scriptedLLM{handler: func(_ int, _ llm.ChatRequest) llm.ChatResponse {
		return llm.ChatResponse{Content: "daily summary ready"}
	}}
	sup := NewSupervisor(st, fc, &fakeRunner{}, t.TempDir())
	if err := sup.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer sup.Stop()

	now := time.Now()
	job, err := st.CreateCronJob(ctx, store.CronJob{
		BotID:     bot.ID,
		Name:      "morning-digest",
		Schedule:  "every 1h",
		Prompt:    "Summarize new leads",
		NewThread: true,
		Enabled:   true,
		NextRunAt: now.Add(-time.Second).UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}

	sup.runDueCrons(ctx, now)

	updated, err := st.GetCronJob(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.RunCount != 1 {
		t.Fatalf("expected run_count=1, got %d", updated.RunCount)
	}
	if updated.NextRunAt <= now.UnixMilli() {
		t.Fatalf("expected next_run_at in future, got %d", updated.NextRunAt)
	}
}
