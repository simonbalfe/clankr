import { useEffect, useState } from "react";
import { type QueryClient, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import type {
  ArtifactsRepo,
  Bot,
  CreatedWebhook,
  CronJob,
  KeyStatus,
  LiveEvent,
  MCPServer,
  ModelOption,
  OTelSpan,
  ProviderStatus,
  RepoNamespace,
  Room,
  RoomMessage,
  Run,
  SessionDetail,
  SessionSummary,
  Skill,
  Thread,
  ThreadMessagesResponse,
  TraceSummary,
  Webhook,
} from "./types";

export const qk = {
  bots: ["bots"] as const,
  threads: (botId: string) => ["bots", botId, "threads"] as const,
  runs: (botId: string) => ["bots", botId, "runs"] as const,
  messages: (botId: string, threadId: string) => ["bots", botId, "threads", threadId, "messages"] as const,
  webhooks: (botId: string) => ["bots", botId, "webhooks"] as const,
  crons: (botId: string) => ["bots", botId, "crons"] as const,
  providers: ["providers"] as const,
  keys: ["settings", "keys"] as const,
  mcp: ["mcp-servers"] as const,
  skills: ["skills"] as const,
  models: (provider: string) => ["models", provider] as const,
  traces: ["traces"] as const,
  trace: (traceId: string) => ["traces", traceId] as const,
  rooms: ["rooms"] as const,
  roomMessages: (roomId: string) => ["rooms", roomId, "messages"] as const,
  repoNamespaces: ["repos", "namespaces"] as const,
  repos: (ns: string) => ["repos", ns] as const,
  sessions: ["sessions"] as const,
  session: (id: string) => ["sessions", id] as const,
};

export async function prefetchBot(qc: QueryClient, botId: string) {
  if (!botId) return;
  const threads = await qc.fetchQuery({
    queryKey: qk.threads(botId),
    queryFn: () => api<Thread[]>(`/api/bots/${botId}/threads`),
    staleTime: 5 * 60_000,
  });
  const firstThread = threads[0]?.id;
  if (firstThread) {
    void qc.prefetchQuery({
      queryKey: qk.messages(botId, firstThread),
      queryFn: () => api<ThreadMessagesResponse>(`/api/bots/${botId}/threads/${firstThread}/messages`),
      staleTime: 5 * 60_000,
    });
  }
}

export function useBots() {
  return useQuery({
    queryKey: qk.bots,
    queryFn: () => api<Bot[]>("/api/bots"),
    refetchInterval: 2500,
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

export function useRepoNamespaces(enabled = true) {
  return useQuery({
    queryKey: qk.repoNamespaces,
    queryFn: () => api<RepoNamespace[]>("/api/repos/namespaces"),
    enabled,
    staleTime: 60_000,
  });
}

export function useNamespaceRepos(namespace: string) {
  return useQuery({
    queryKey: qk.repos(namespace),
    queryFn: () => api<ArtifactsRepo[]>(`/api/repos?namespace=${encodeURIComponent(namespace)}`),
    enabled: Boolean(namespace),
    staleTime: 60_000,
  });
}

export function useSessions() {
  return useQuery({
    queryKey: qk.sessions,
    queryFn: () => api<SessionSummary[]>("/api/sessions"),
    refetchInterval: 2500,
  });
}

export function useSessionDetail(runId: string) {
  return useQuery({
    queryKey: qk.session(runId),
    queryFn: () => api<SessionDetail>(`/api/sessions/${runId}`),
    enabled: Boolean(runId),
    refetchInterval: 2000,
  });
}

export function useCreateBot() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { name: string; role: string; provider: string; model: string; repo?: string }) =>
      api<Bot>("/api/bots", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.bots }),
  });
}

export function useUpdateBot(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { name?: string; role?: string; provider?: string; model?: string; repo?: string; memory?: string }) =>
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

export function useCancelSession(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (requestId: string) =>
      api<{ cancelled: boolean }>(`/api/sessions/${requestId}/cancel`, { method: "POST" }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: qk.runs(botId) });
      qc.invalidateQueries({ queryKey: qk.sessions });
      qc.invalidateQueries({ queryKey: qk.bots });
    },
  });
}

export function useSteerSession(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { requestId: string; message: string; interrupt?: boolean }) =>
      api<Run>(`/api/sessions/${body.requestId}/steer`, {
        method: "POST",
        body: JSON.stringify({ message: body.message, interrupt: Boolean(body.interrupt) }),
      }),
    onSuccess: (run) => {
      qc.invalidateQueries({ queryKey: qk.runs(botId) });
      qc.invalidateQueries({ queryKey: qk.sessions });
      if (run.thread_id) {
        qc.invalidateQueries({ queryKey: qk.messages(botId, run.thread_id) });
      }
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

export function useBotWebhooks(botId: string) {
  return useQuery({
    queryKey: qk.webhooks(botId),
    queryFn: () => api<Webhook[]>(`/api/bots/${botId}/webhooks`),
    enabled: Boolean(botId),
  });
}

export function useCreateWebhook(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { name: string; prompt_template: string; new_thread: boolean }) =>
      api<CreatedWebhook>(`/api/bots/${botId}/webhooks`, { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.webhooks(botId) }),
  });
}

export function useToggleWebhook(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { id: string; enabled: boolean }) =>
      api<Webhook>(`/api/webhooks/${body.id}`, { method: "PATCH", body: JSON.stringify({ enabled: body.enabled }) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.webhooks(botId) }),
  });
}

export function useDeleteWebhook(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api<void>(`/api/webhooks/${id}`, { method: "DELETE" }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.webhooks(botId) }),
  });
}

export function useTestWebhook(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      api<{ request_id: string; thread_id: string }>(`/api/webhooks/${id}/test`, { method: "POST", body: "{}" }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: qk.webhooks(botId) });
      qc.invalidateQueries({ queryKey: qk.runs(botId) });
      qc.invalidateQueries({ queryKey: qk.threads(botId) });
    },
  });
}

export function useBotCrons(botId: string) {
  return useQuery({
    queryKey: qk.crons(botId),
    queryFn: () => api<CronJob[]>(`/api/bots/${botId}/crons`),
    enabled: Boolean(botId),
  });
}

export function useCreateCron(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { name: string; schedule: string; prompt: string; new_thread: boolean }) =>
      api<CronJob>(`/api/bots/${botId}/crons`, { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.crons(botId) }),
  });
}

export function useToggleCron(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { id: string; enabled: boolean }) =>
      api<CronJob>(`/api/crons/${body.id}`, { method: "PATCH", body: JSON.stringify({ enabled: body.enabled }) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.crons(botId) }),
  });
}

export function useDeleteCron(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api<void>(`/api/crons/${id}`, { method: "DELETE" }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.crons(botId) }),
  });
}

export function useRunCronNow(botId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      api<{ request_id: string; thread_id: string }>(`/api/crons/${id}/run`, { method: "POST" }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: qk.crons(botId) });
      qc.invalidateQueries({ queryKey: qk.runs(botId) });
      qc.invalidateQueries({ queryKey: qk.threads(botId) });
    },
  });
}

export function useRooms() {
  return useQuery({
    queryKey: qk.rooms,
    queryFn: () => api<Room[]>("/api/rooms"),
  });
}

export function useCreateRoom() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { name: string; member_ids: string[] }) =>
      api<Room>("/api/rooms", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.rooms }),
  });
}

export function useDeleteRoom() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (roomId: string) => api<void>(`/api/rooms/${roomId}`, { method: "DELETE" }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.rooms }),
  });
}

export function useAddRoomMember(roomId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (botId: string) =>
      api<Room>(`/api/rooms/${roomId}/members`, { method: "POST", body: JSON.stringify({ bot_id: botId }) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.rooms }),
  });
}

export function useRemoveRoomMember(roomId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (botId: string) =>
      api<Room>(`/api/rooms/${roomId}/members/${botId}`, { method: "DELETE" }),
    onSuccess: () => qc.invalidateQueries({ queryKey: qk.rooms }),
  });
}

export function useRoomMessages(roomId: string) {
  return useQuery({
    queryKey: qk.roomMessages(roomId),
    queryFn: () => api<RoomMessage[]>(`/api/rooms/${roomId}/messages`),
    enabled: Boolean(roomId),
    refetchInterval: 1500,
  });
}

export function usePostRoomMessage(roomId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (content: string) =>
      api<RoomMessage>(`/api/rooms/${roomId}/messages`, { method: "POST", body: JSON.stringify({ content }) }),
    onSuccess: (msg) => {
      qc.setQueryData<RoomMessage[]>(qk.roomMessages(roomId), (prev = []) =>
        prev.some((m) => m.id === msg.id) ? prev : [...prev, msg]
      );
      qc.invalidateQueries({ queryKey: qk.roomMessages(roomId) });
    },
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
        else if (parsed.kind === "run_steered") setThinkingLabel("Redirecting");
        else if (parsed.kind === "run_done" || parsed.kind === "run_failed" || parsed.kind === "run_cancelled" || parsed.kind === "needs_human") {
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
      "run_cancelled",
      "run_steered",
      "needs_human",
    ];
    kinds.forEach((k) => es.addEventListener(k, onEv));
    return () => es.close();
  }, [botId, qc]);

  return { events, thinkingLabel, setThinkingLabel };
}
