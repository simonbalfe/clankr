package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"github.com/simonbalfe/clankr/internal/llm"
	"github.com/simonbalfe/clankr/internal/store"
)

type ReplayPolicy string

const (
	ReplaySafe ReplayPolicy = "safe"
	ReplayOnce ReplayPolicy = "once"
)

type API struct {
	TaskID     string
	RunID      string
	ToolCallID string
	Attempts   int
	Bot        store.Bot
}

type Tool struct {
	Name        string
	Description string
	Parameters  map[string]any
	Replay      ReplayPolicy
	Execute     func(ctx context.Context, args json.RawMessage, api API) (string, error)
}

type Registry struct {
	mu    sync.RWMutex
	tools map[string]Tool
}

func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]Tool)}
}

func (r *Registry) Register(t Tool) {
	if t.Replay == "" {
		t.Replay = ReplaySafe
	}
	r.mu.Lock()
	r.tools[t.Name] = t
	r.mu.Unlock()
}

func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	t, ok := r.tools[name]
	r.mu.RUnlock()
	return t, ok
}

func (r *Registry) ReplayPolicy(name string) string {
	t, ok := r.Get(name)
	if !ok || t.Replay == "" {
		return string(ReplaySafe)
	}
	return string(t.Replay)
}

func (r *Registry) Specs() []llm.ToolSpec {
	r.mu.RLock()
	names := make([]string, 0, len(r.tools))
	for k := range r.tools {
		names = append(names, k)
	}
	sort.Strings(names)
	specs := make([]llm.ToolSpec, 0, len(names))
	for _, n := range names {
		t := r.tools[n]
		specs = append(specs, llm.ToolSpec{
			Type: "function",
			Function: llm.ToolSpecFunc{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			},
		})
	}
	r.mu.RUnlock()
	return specs
}

func (r *Registry) Execute(ctx context.Context, name string, args json.RawMessage, api API) (string, error) {
	t, ok := r.Get(name)
	if !ok {
		return "", fmt.Errorf("unknown tool: %s", name)
	}
	return t.Execute(ctx, args, api)
}
