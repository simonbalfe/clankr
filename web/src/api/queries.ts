import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import type {
  Bot,
  KeyStatus,
  LiveEvent,
  MCPServer,
  ModelOption,
  OTelSpan,
  ProviderStatus,
  Run,
  Skill,
  Thread,
  ThreadMessagesResponse,
  TraceSummary,
} from "./types";

export const qk = {
  bots: ["bots"] as const,
  threads: (botId: string) => ["bots", botId, "threads"] as const,
  runs: (botId: string) => ["bots", botId, "runs"] as const,
  messages: (botId: string, threadId: string) => ["bots", botId, "threads", threadId, "messages"] as const,
  providers: ["providers"] as const,
  keys: ["settings", "keys"] as const,
  mcp: ["mcp-servers"] as const,
  skills: ["skills"] as const,
  models: (provider: string) => ["models", provider] as const,
  traces: ["traces"] as const,
  trace: (traceId: string) => ["traces", traceId] as const,
};

export function useBots() {
  return useQuery({
    queryKey: qk.bots,
    queryFn: () => api<Bot[]>("/api/bots"),
  });
}

export function useBotThreads(botId: string) {
  return useQuery({
    queryKey: qk.threads(botId),
    queryFn: () => api<Thread[]>(`/api/bots/${botId}/threads`),
    enabled: Boolean(botId),
  });
}

export function useBotRuns(botId: string) {
  return useQuery({
    queryKey: qk.runs(botId),
    queryFn: () => api<Run[]>(`/api/bots/${botId}/runs`),
    enabled: Boolean(botId),
    refetchInterval: (q) =>
      q.state.data?.some((r) => r.status === "queued" || r.status === "running") ? 1200 : false,
  });
}

export function useThreadMessages(botId: string, threadId: string) {
  const { data: runs } = useBotRuns(botId);
  const active = runs?.some((r) => r.status === "queued" || r.status === "running");
  return useQuery({
    queryKey: qk.messages(botId, threadId),
    queryFn: () => api<ThreadMessagesResponse>(`/api/bots/${botId}/threads/${threadId}/messages`),
    enabled: Boolean(botId && threadId),
    refetchInterval: active ? 1200 : false,
  });
}

export function useProviders() {
  return useQuery({
    queryKey: qk.providers,
    queryFn: () => api<ProviderStatus[]>("/api/providers"),
  });
}

export function useKeyStatus() {
  return useQuery({
    queryKey: qk.keys,
    queryFn: () => api<KeyStatus>("/api/settings/keys"),
  });
}

export function useMCPServers() {
  return useQuery({
    queryKey: qk.mcp,
    queryFn: () => api<MCPServer[]>("/api/mcp-servers"),
  });
}

export function useSkills() {
  return useQuery({
    queryKey: qk.skills,
    queryFn: () => api<Skill[]>("/api/skills"),
  });
}

export function useModels(provider: string) {
  return useQuery({
    queryKey: qk.models(provider),
    queryFn: () => api<ModelOption[]>(`/api/models?provider=${encodeURIComponent(provider)}`),
    enabled: Boolean(provider),
    staleTime: 5 * 60 * 1000,
  });
}

export function useTraces(enabled = true) {
  return useQuery({
    queryKey: qk.traces,
    queryFn: () => api<TraceSummary[]>("/api/traces"),
    enabled,
  });
}

export function useTraceSpans(traceId: string) {
  return useQuery({
    queryKey: qk.trace(traceId),
    queryFn: () => api<OTelSpan[]>(`/api/traces/${traceId}`),
    enabled: Boolean(traceId),
  });
}

export function useCreateBot() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { name: string; role: string; provider: string; model: string; executor: string }) =>
      api<Bot>("/api/bots", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.bots }),
  });
}

export function useUpdateBot(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { provider: string; model: string; executor: string; workdir: string }) =>
      api<Bot>(`/api/bots/${botId}`, { method: "PATCH", body: JSON.stringify(body) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.bots }),
  });
}

export function useSendRun(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { thread_id: string; prompt: string }) =>
      api<Run>(`/api/bots/${botId}/runs`, { method: "POST", body: JSON.stringify(body) }),
    onSuccess: (run, vars) => {
      qc.setQueryData<ThreadMessagesResponse>(qk.messages(botId, run.thread_id), (prev) => {
        const existing = prev?.messages ?? [];
        if (existing.some((m) => m.role === "user" && m.content === vars.prompt)) {
          return prev;
        }
        return {
          messages: [...existing, { id: -Date.now(), role: "user", content: vars.prompt }],
          latest_compaction: prev?.latest_compaction ?? null,
        };
      });
      qc.invalidateQueries({ queryKey: qk.threads(botId) });
      qc.invalidateQueries({ queryKey: qk.runs(botId) });
      qc.invalidateQueries({ queryKey: qk.messages(botId, run.thread_id) });
    },
  });
}

export function useCompactThread(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (threadId: string) =>
      api<void>(`/api/bots/${botId}/threads/${threadId}/compact`, { method: "POST" }),
    onSuccess: (_data, threadId) => {
      qc.invalidateQueries({ queryKey: qk.messages(botId, threadId) });
    },
  });
}

export function useSaveKeys() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { openrouter_api_key: string; gemini_api_key: string; openai_api_key: string }) =>
      api<KeyStatus>("/api/settings/keys", { method: "PUT", body: JSON.stringify(body) }),
    onSuccess: (data) => qc.setQueryData(qk.keys, data),
  });
}

export function useUpsertMCP() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { name: string; url: string; bearer_token: string }) =>
      api<{ synced_tools: number }>(`/api/mcp-servers/${encodeURIComponent(body.name)}`, {
        method: "PUT",
        body: JSON.stringify({ url: body.url, bearer_token: body.bearer_token, enabled: true }),
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.mcp }),
  });
}

export function useDeleteMCP() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) =>
      api<void>(`/api/mcp-servers/${encodeURIComponent(name)}`, { method: "DELETE" }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.mcp }),
  });
}

export function useUpsertSkill() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { name: string; description: string; body: string }) =>
      api<void>(`/api/skills/${encodeURIComponent(body.name)}`, {
        method: "PUT",
        body: JSON.stringify({ description: body.description, body: body.body }),
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.skills }),
  });
}

export function useDeleteSkill() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) =>
      api<void>(`/api/skills/${encodeURIComponent(name)}`, { method: "DELETE" }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.skills }),
  });
}

export function useBotEvents(botId: string) {
  const qc = useQueryClient();
  const [events, setEvents] = useState<LiveEvent[]>([]);
  const [thinkingLabel, setThinkingLabel] = useState("");

  useEffect(() => {
    if (!botId) return;
    setEvents([]);
    setThinkingLabel("");
    if (window.location.protocol === "wails:") return;

    const es = new EventSource(`/api/bots/${botId}/events`);
    const onEv = (e: MessageEvent) => {
      try {
        const parsed: LiveEvent = JSON.parse(e.data);
        setEvents((prev) => [parsed, ...prev.slice(0, 14)]);
        if (parsed.kind === "run_started") setThinkingLabel("Thinking");
        else if (parsed.kind === "tool_started") setThinkingLabel(`Running ${parsed.payload}`);
        else if (parsed.kind === "tool_update") setThinkingLabel("Executor working");
        else if (parsed.kind === "compacted") setThinkingLabel("Compacting memory");
        else if (parsed.kind === "run_done" || parsed.kind === "run_failed" || parsed.kind === "needs_human") {
          setThinkingLabel("");
        }
      } catch {}
      qc.invalidateQueries({ queryKey: ["bots", botId] });
      qc.invalidateQueries({ queryKey: qk.bots });
    };

    const kinds = [
      "run_started",
      "tool_calls_queued",
      "tool_started",
      "tool_update",
      "tool_done",
      "compacted",
      "run_done",
      "run_failed",
      "needs_human",
    ];
    kinds.forEach((k) => es.addEventListener(k, onEv));
    return () => es.close();
  }, [botId, qc]);

  return { events, thinkingLabel, setThinkingLabel };
}
