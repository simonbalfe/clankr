package actor

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/simonbalfe/clankr/internal/llm"
	"github.com/simonbalfe/clankr/internal/store"
)

func TestBotDirectoryAndGroupChatMentions(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "rooms.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	alice, err := st.CreateBot(ctx, store.Bot{Name: "alice", Role: "Strategist", Provider: "openrouter", Model: "mock"})
	if err != nil {
		t.Fatal(err)
	}
	bob, err := st.CreateBot(ctx, store.Bot{Name: "bob", Role: "Engineer", Provider: "gemini", Model: "mock"})
	if err != nil {
		t.Fatal(err)
	}

	allBots, _ := st.ListBots(ctx)
	sys := buildSystemPrompt(alice, nil, allBots)
	if !strings.Contains(sys, "bob (gemini/mock): Engineer") {
		t.Fatalf("expected alice system prompt to list bob, got: %s", sys)
	}

	room, err := st.CreateRoom(ctx, "launch-team", []string{alice.ID, bob.ID})
	if err != nil {
		t.Fatal(err)
	}

	fc := &scriptedLLM{handler: func(_ int, req llm.ChatRequest) llm.ChatResponse {
		sysMsg := req.Messages[0].Content
		if strings.Contains(sysMsg, "You are alice.") {
			return llm.ChatResponse{Content: "Good idea, @bob can you build it?"}
		}
		return llm.ChatResponse{Content: "On it, building now!"}
	}}
	sup := NewSupervisor(st, fc, &fakeRunner{}, t.TempDir())
	if err := sup.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer sup.Stop()

	if _, err := sup.PostRoomMessage(ctx, room.ID, "@alice should we ship today?"); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		msgs, _ := st.ListRoomMessages(ctx, room.ID, 20)
		if len(msgs) >= 3 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	msgs, err := st.ListRoomMessages(ctx, room.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages (user -> alice -> @bob), got %d", len(msgs))
	}
	if msgs[1].SenderName != "alice" || msgs[2].SenderName != "bob" {
		t.Fatalf("unexpected reply order: %+v", msgs)
	}
}
