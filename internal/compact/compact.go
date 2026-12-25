package compact

import (
	"context"
	"fmt"
	"strings"

	"github.com/simonbalfe/clankr/internal/llm"
	"github.com/simonbalfe/clankr/internal/store"
)

const compactionPrompt = `Update the running conversation summary using the earlier summary (if any) and the older messages below.
Return concise Markdown with these exact headings:
## Goal
## Constraints & Preferences
## Progress
## Key Decisions
## Next Steps
## Critical Context`

func ActiveMessages(all []store.Message, latest *store.Compaction) []store.Message {
	if latest == nil {
		return all
	}
	for i, m := range all {
		if m.ID >= latest.FirstKeptMessageID {
			return all[i:]
		}
	}
	return nil
}

func EstimateContextTokens(systemPrompt string, latest *store.Compaction, active []store.Message) int {
	total := store.EstimateTokens(systemPrompt)
	if latest != nil {
		total += store.EstimateTokens(latest.Summary)
	}
	for _, m := range active {
		if m.Tokens > 0 {
			total += m.Tokens
		} else {
			total += store.EstimateTokens(m.Content)
		}
	}
	return total
}

func NeedsCompaction(bot store.Bot, systemPrompt string, latest *store.Compaction, active []store.Message) bool {
	threshold := bot.ContextWindow - bot.ReserveTokens
	if threshold <= 0 {
		return false
	}
	return EstimateContextTokens(systemPrompt, latest, active) > threshold
}

func FindCutPoint(active []store.Message, keepRecentTokens int) int {
	if len(active) <= 1 {
		return 0
	}
	acc := 0
	cut := 0
	for i := len(active) - 1; i >= 0; i-- {
		tok := active[i].Tokens
		if tok == 0 {
			tok = store.EstimateTokens(active[i].Content)
		}
		acc += tok
		if acc >= keepRecentTokens {
			cut = i
			break
		}
	}
	for cut > 0 && active[cut].Role == "tool" {
		cut--
	}
	return cut
}

func BuildContext(systemPrompt string, latest *store.Compaction, active []store.Message) []llm.ChatMessage {
	out := make([]llm.ChatMessage, 0, len(active)+2)
	out = append(out, llm.ChatMessage{Role: "system", Content: systemPrompt})
	if latest != nil && latest.Summary != "" {
		out = append(out, llm.ChatMessage{
			Role:    "user",
			Content: "Compacted earlier conversation summary:\n\n" + latest.Summary,
		})
	}
	for _, m := range active {
		out = append(out, llm.ChatMessage{
			Role:       m.Role,
			Content:    m.Content,
			ToolCalls:  m.ToolCalls,
			ToolCallID: m.ToolCallID,
		})
	}
	return out
}

func Run(ctx context.Context, st *store.Store, client llm.Client, bot store.Bot, threadID string, force bool, systemPrompt string) (*store.Compaction, bool, error) {
	all, err := st.ListMessages(ctx, threadID)
	if err != nil {
		return nil, false, err
	}
	latest, err := st.LatestCompaction(ctx, threadID)
	if err != nil {
		return nil, false, err
	}
	active := ActiveMessages(all, latest)
	if !force && !NeedsCompaction(bot, systemPrompt, latest, active) {
		return latest, false, nil
	}
	cut := FindCutPoint(active, bot.KeepRecentTokens)
	if cut == 0 {
		return latest, false, nil
	}
	toSummarize := active[:cut]
	firstKeptID := active[cut].ID

	var sb strings.Builder
	if latest != nil && latest.Summary != "" {
		sb.WriteString("Previous summary:\n")
		sb.WriteString(latest.Summary)
		sb.WriteString("\n\n")
	}
	sb.WriteString("Messages to fold into summary:\n")
	for _, m := range toSummarize {
		fmt.Fprintf(&sb, "[%s] %s\n", m.Role, m.Content)
	}

	resp, err := client.Chat(ctx, llm.ChatRequest{
		Model: bot.Model,
		Messages: []llm.ChatMessage{
			{Role: "system", Content: compactionPrompt},
			{Role: "user", Content: sb.String()},
		},
	})
	if err != nil {
		return nil, false, err
	}
	saved, err := st.SaveCompaction(ctx, threadID, resp.Content, firstKeptID)
	if err != nil {
		return nil, false, err
	}
	return &saved, true, nil
}
