package actor

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/simonbalfe/clankr/internal/llm"
	"github.com/simonbalfe/clankr/internal/store"
	"github.com/simonbalfe/clankr/internal/trace"
)

const maxRoomHops = 3

func mentionedMembers(text string, members []store.Bot) []store.Bot {
	lower := strings.ToLower(text)
	var out []store.Bot
	for _, m := range members {
		needle := "@" + strings.ToLower(m.Name)
		if strings.Contains(lower, needle) {
			out = append(out, m)
		}
	}
	return out
}

func (s *Supervisor) PostRoomMessage(ctx context.Context, roomID, content string) (store.RoomMessage, error) {
	room, err := s.Store.GetRoom(ctx, roomID)
	if err != nil {
		return store.RoomMessage{}, err
	}
	msg, err := s.Store.AppendRoomMessage(ctx, store.RoomMessage{
		RoomID:     room.ID,
		SenderKind: "user",
		SenderID:   "user",
		SenderName: "You",
		Content:    content,
	})
	if err != nil {
		return store.RoomMessage{}, err
	}

	members := s.loadRoomMembers(ctx, room.MemberIDs)
	if len(members) == 0 {
		return msg, nil
	}
	targets := mentionedMembers(content, members)
	if len(targets) == 0 {
		targets = members
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.dispatchRoomTurn(s.ctx, room, members, targets, 0)
	}()
	return msg, nil
}

func (s *Supervisor) loadRoomMembers(ctx context.Context, ids []string) []store.Bot {
	out := make([]store.Bot, 0, len(ids))
	for _, id := range ids {
		if b, err := s.Store.GetBot(ctx, id); err == nil {
			out = append(out, b)
		}
	}
	return out
}

func (s *Supervisor) dispatchRoomTurn(ctx context.Context, room store.Room, members []store.Bot, targets []store.Bot, hop int) {
	if hop >= maxRoomHops || ctx.Err() != nil || len(targets) == 0 {
		return
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var nextTargets []store.Bot
	seenNext := map[string]bool{}

	for _, target := range targets {
		bot := target
		wg.Add(1)
		go func() {
			defer wg.Done()
			reply, err := s.replyInRoom(ctx, room, members, bot)
			if err != nil || strings.TrimSpace(reply) == "" {
				return
			}
			_, _ = s.Store.AppendRoomMessage(ctx, store.RoomMessage{
				RoomID:     room.ID,
				SenderKind: "bot",
				SenderID:   bot.ID,
				SenderName: bot.Name,
				Content:    strings.TrimSpace(reply),
			})
			for _, m := range mentionedMembers(reply, members) {
				if m.ID == bot.ID {
					continue
				}
				mu.Lock()
				if !seenNext[m.ID] {
					seenNext[m.ID] = true
					nextTargets = append(nextTargets, m)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if len(nextTargets) > 0 {
		s.dispatchRoomTurn(ctx, room, members, nextTargets, hop+1)
	}
}

func (s *Supervisor) replyInRoom(ctx context.Context, room store.Room, members []store.Bot, bot store.Bot) (string, error) {
	history, err := s.Store.ListRoomMessages(ctx, room.ID, 40)
	if err != nil {
		return "", err
	}
	skills, _ := s.Store.ListSkills(ctx)
	allBots, _ := s.Store.ListBots(ctx)
	sys := buildSystemPrompt(bot, skills, allBots)

	var roster []string
	for _, m := range members {
		roster = append(roster, fmt.Sprintf("@%s (%s)", m.Name, m.Role))
	}
	sys += fmt.Sprintf("\nGroup Chat: #%s\nMembers in this room: %s\nKeep replies concise and collaborative. Mention another member with @name only if you want them to respond next.", room.Name, strings.Join(roster, ", "))

	var transcript strings.Builder
	for _, m := range history {
		fmt.Fprintf(&transcript, "[%s]: %s\n", m.SenderName, m.Content)
	}

	reqMsgs := []llm.ChatMessage{
		{Role: "system", Content: sys},
		{Role: "user", Content: "Recent group chat messages:\n" + transcript.String() + "\nReply as " + bot.Name + ":"},
	}

	var span *trace.SpanBuilder
	callCtx := ctx
	if s.Tracer != nil {
		callCtx, span = s.Tracer.Start(ctx, "invoke_agent", fmt.Sprintf("%s (#%s)", bot.Name, room.Name))
		span.SetAgent(bot.ID, bot.Name, room.ID).
			SetModel(bot.Provider, bot.Model).
			SetInput(transcript.String())
	}
	resp, err := s.ClientForBot(bot).Chat(callCtx, llm.ChatRequest{
		Model:    bot.Model,
		Messages: reqMsgs,
	})
	if err != nil {
		if span != nil {
			span.End("", err)
		}
		return "", err
	}
	if span != nil {
		span.SetUsage(store.EstimateTokens(sys)+store.EstimateTokens(transcript.String()), store.EstimateTokens(resp.Content))
		span.End(resp.Content, nil)
	}
	return resp.Content, nil
}
