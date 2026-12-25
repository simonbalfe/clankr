import { useEffect, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Copy, Play, Trash2 } from "lucide-react";
import { api } from "../api/client";
import {
  qk,
  useBotCrons,
  useBotRuns,
  useBotThreads,
  useBotWebhooks,
  useCreateCron,
  useCreateWebhook,
  useDeleteCron,
  useDeleteMCP,
  useDeleteSkill,
  useDeleteWebhook,
  useKeyStatus,
  useMCPServers,
  useProviders,
  useRunCronNow,
  useSaveKeys,
  useSkills,
  useTestWebhook,
  useToggleCron,
  useToggleWebhook,
  useUpdateBot,
  useUpsertMCP,
  useUpsertSkill,
} from "../api/queries";
import {
  EXECUTOR_PRESETS,
  MODEL_SUGGESTIONS,
  PROVIDER_PRESETS,
  type Bot,
  type CreatedWebhook,
  type DetailsTab,
  type LiveEvent,
  type ProviderStatus,
} from "../api/types";
import { cn } from "../lib/utils";
import { ModelPicker, SectionLabel } from "./shared";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Input } from "./ui/input";
import { Select } from "./ui/select";
import { Textarea } from "./ui/textarea";

function BotTab({ bot }: { bot: Bot }) {
  const updateBot = useUpdateBot(bot.id);
  const [provider, setProvider] = useState(bot.provider || "agy");
  const [model, setModel] = useState(bot.model);
  const [executor, setExecutor] = useState(bot.executor || "pi-acp");
  const [workdir, setWorkdir] = useState(bot.workdir || "");
  const [saved, setSaved] = useState("");

  useEffect(() => {
    setProvider(bot.provider || "agy");
    setModel(bot.model);
    setExecutor(bot.executor || "pi-acp");
    setWorkdir(bot.workdir || "");
  }, [bot.id, bot.provider, bot.model, bot.executor, bot.workdir]);

  async function handleSave(e: React.FormEvent) {
    e.preventDefault();
    await updateBot.mutateAsync({
      provider,
      model,
      executor: provider === "agy" ? executor : "",
      workdir,
    });
    setSaved("Saved");
    setTimeout(() => setSaved(""), 1600);
  }

  return (
    <>
      <SectionLabel>Model &amp; Runtime</SectionLabel>
      <form onSubmit={handleSave} className="space-y-2 rounded-md border border-zinc-200 bg-white p-3">
        <Select
          value={provider}
          onChange={(e) => {
            const next = e.target.value;
            setProvider(next);
            const first = MODEL_SUGGESTIONS[next]?.[0];
            if (first) setModel(first);
          }}
        >
          {PROVIDER_PRESETS.map((p) => (
            <option key={p.id} value={p.id}>{p.label}</option>
          ))}
        </Select>
        <ModelPicker provider={provider} value={model} onChange={setModel} searchable />
        {provider === "agy" && (
          <>
            <Input
              list="edit-bot-executors"
              placeholder="ACP binary (e.g. pi-acp, agy acp)"
              value={executor}
              onChange={(e) => setExecutor(e.target.value)}
            />
            <datalist id="edit-bot-executors">
              {EXECUTOR_PRESETS.map((ex) => <option key={ex} value={ex} />)}
            </datalist>
          </>
        )}
        <Input placeholder="Workspace folder" value={workdir} onChange={(e) => setWorkdir(e.target.value)} />
        <div className="space-y-1.5 pt-1">
          <Button type="submit" className="w-full" disabled={updateBot.isPending}>Save Bot</Button>
          {saved && <div className="text-center text-xs font-medium text-emerald-600">{saved}</div>}
        </div>
      </form>

      <SectionLabel>Persistent Memory</SectionLabel>
      <div className="rounded-md border border-zinc-200 bg-white p-3 text-xs leading-relaxed text-zinc-600">
        {bot.memory || "No memory saved yet."}
      </div>
    </>
  );
}

function providerStatusLabel(status: string): string {
  if (status === "ready") return "ready";
  if (status === "not_ready") return "not connected";
  return status.replace(/_/g, " ");
}

function AuthTab() {
  const qc = useQueryClient();
  const { data: providers = [] } = useProviders();
  const { data: keyStatus = { openrouter: false, gemini: false, openai: false } } = useKeyStatus();
  const saveKeys = useSaveKeys();

  const [orKey, setOrKey] = useState("");
  const [gmKey, setGmKey] = useState("");
  const [oaKey, setOaKey] = useState("");
  const [saved, setSaved] = useState("");
  const [loginPrompt, setLoginPrompt] = useState<{ provider: string; url?: string; message?: string } | null>(null);

  async function handleConnect(id: string) {
    setLoginPrompt({ provider: id, message: "Starting OAuth login..." });
    try {
      const data = await api<{ url?: string; message?: string }>(`/api/providers/${id}/login`, { method: "POST" });
      setLoginPrompt({ provider: id, url: data.url, message: data.message });
      if (data.url) window.open(data.url, "_blank", "noopener,noreferrer");
      const poll = setInterval(async () => {
        const list = await api<ProviderStatus[]>("/api/providers");
        qc.setQueryData(qk.providers, list);
        if (list.find((p) => p.id === id)?.status === "ready") {
          setLoginPrompt(null);
          clearInterval(poll);
        }
      }, 2500);
      setTimeout(() => clearInterval(poll), 120000);
    } catch {
      setLoginPrompt(null);
    }
  }

  async function handleSaveKeys(e: React.FormEvent) {
    e.preventDefault();
    await saveKeys.mutateAsync({
      openrouter_api_key: orKey.trim(),
      gemini_api_key: gmKey.trim(),
      openai_api_key: oaKey.trim(),
    });
    setOrKey("");
    setGmKey("");
    setOaKey("");
    setSaved("Keys saved");
    setTimeout(() => setSaved(""), 1600);
  }

  return (
    <>
      <SectionLabel>Providers (Pi Auth)</SectionLabel>
      {loginPrompt && (
        <div className="mb-2 rounded-md border border-zinc-300 bg-white p-2.5 text-xs">
          <div className="font-semibold text-zinc-900">Sign in to {loginPrompt.provider}</div>
          {loginPrompt.url ? (
            <a
              href={loginPrompt.url}
              target="_blank"
              rel="noreferrer"
              className="mt-1 inline-block font-medium text-zinc-900 underline underline-offset-2"
            >
              Open OAuth Sign-In
            </a>
          ) : (
            <div className="mt-1 text-zinc-600">{loginPrompt.message}</div>
          )}
        </div>
      )}
      <div className="space-y-1.5">
        {providers.map((p) => (
          <div
            key={p.id}
            className="flex items-center justify-between gap-2 rounded-md border border-zinc-200 bg-white px-3 py-2"
          >
            <div className="min-w-0">
              <div className="truncate text-xs font-medium text-zinc-900">{p.label}</div>
              <div className="mt-1">
                <Badge variant={p.status === "ready" ? "success" : "secondary"}>{providerStatusLabel(p.status)}</Badge>
              </div>
            </div>
            <Button
              type="button"
              variant={p.status === "ready" ? "outline" : "default"}
              size="sm"
              onClick={() => handleConnect(p.id)}
            >
              {p.status === "ready" ? "Re-auth" : "Connect"}
            </Button>
          </div>
        ))}
      </div>

      <SectionLabel>API Keys (Agnostic Store)</SectionLabel>
      <form onSubmit={handleSaveKeys} className="space-y-2.5 rounded-md border border-zinc-200 bg-white p-3">
        {[
          { label: "OpenRouter", ready: keyStatus.openrouter, placeholder: "sk-or-v1-...", val: orKey, set: setOrKey },
          { label: "Gemini API ($100 credits)", ready: keyStatus.gemini, placeholder: "AIza...", val: gmKey, set: setGmKey },
          { label: "OpenAI API", ready: Boolean(keyStatus.openai), placeholder: "sk-...", val: oaKey, set: setOaKey },
        ].map((item) => (
          <div key={item.label} className="space-y-1">
            <div className="flex items-center justify-between">
              <span className="text-xs font-medium text-zinc-900">{item.label}</span>
              <Badge variant={item.ready ? "success" : "secondary"}>{item.ready ? "ready" : "not set"}</Badge>
            </div>
            <Input
              type="password"
              autoComplete="new-password"
              placeholder={item.placeholder}
              value={item.val}
              onChange={(e) => item.set(e.target.value)}
            />
          </div>
        ))}
        <div className="space-y-1.5 pt-1">
          <Button type="submit" className="w-full" disabled={saveKeys.isPending}>Save Keys</Button>
          {saved && <div className="text-center text-xs font-medium text-emerald-600">{saved}</div>}
        </div>
      </form>
    </>
  );
}

function ToolsTab() {
  const { data: mcpServers = [] } = useMCPServers();
  const { data: skills = [] } = useSkills();
  const upsertMCP = useUpsertMCP();
  const deleteMCP = useDeleteMCP();
  const upsertSkill = useUpsertSkill();
  const deleteSkill = useDeleteSkill();

  const [mcpName, setMcpName] = useState("");
  const [mcpUrl, setMcpUrl] = useState("");
  const [mcpToken, setMcpToken] = useState("");
  const [skillName, setSkillName] = useState("");
  const [skillDesc, setSkillDesc] = useState("");
  const [skillBody, setSkillBody] = useState("");
  const [mcpErr, setMcpErr] = useState("");
  const [skillErr, setSkillErr] = useState("");
  const [saved, setSaved] = useState("");

  async function handleAddMCP(e: React.FormEvent) {
    e.preventDefault();
    if (!mcpName.trim() || !mcpUrl.trim()) {
      setMcpErr("Enter both a server name and URL.");
      return;
    }
    setMcpErr("");
    try {
      const res = await upsertMCP.mutateAsync({ name: mcpName.trim(), url: mcpUrl.trim(), bearer_token: mcpToken.trim() });
      setMcpName("");
      setMcpUrl("");
      setMcpToken("");
      setSaved(`Synced ${res.synced_tools} MCP tools`);
      setTimeout(() => setSaved(""), 2000);
    } catch (err) {
      setMcpErr(err instanceof Error ? err.message : "Could not connect to MCP server.");
    }
  }

  async function handleAddSkill(e: React.FormEvent) {
    e.preventDefault();
    if (!skillName.trim() || !skillBody.trim()) {
      setSkillErr("Enter both a skill name and instructions.");
      return;
    }
    setSkillErr("");
    try {
      await upsertSkill.mutateAsync({ name: skillName.trim(), description: skillDesc.trim(), body: skillBody.trim() });
      setSkillName("");
      setSkillDesc("");
      setSkillBody("");
      setSaved("Skill saved");
      setTimeout(() => setSaved(""), 1600);
    } catch (err) {
      setSkillErr(err instanceof Error ? err.message : "Could not save skill.");
    }
  }

  return (
    <>
      <SectionLabel>Shared MCP Servers (Direct + ACP)</SectionLabel>
      <div className="mb-2 space-y-1.5">
        {mcpServers.map((m) => (
          <div
            key={m.name}
            className="flex items-center justify-between gap-2 rounded-md border border-zinc-200 bg-white px-3 py-2"
          >
            <div className="min-w-0">
              <div className="truncate text-xs font-medium text-zinc-900">{m.name}</div>
              <div className="truncate font-mono text-[11px] text-zinc-500">{m.url}</div>
            </div>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label={`Remove ${m.name}`}
              onClick={() => deleteMCP.mutate(m.name)}
            >
              <Trash2 className="h-3.5 w-3.5 text-zinc-500" />
            </Button>
          </div>
        ))}
      </div>
      <form onSubmit={handleAddMCP} className="space-y-2 rounded-md border border-zinc-200 bg-white p-3">
        <Input placeholder="Name (e.g. codemode)" value={mcpName} onChange={(e) => setMcpName(e.target.value)} />
        <Input placeholder="https://.../mcp" value={mcpUrl} onChange={(e) => setMcpUrl(e.target.value)} />
        <Input
          type="password"
          autoComplete="new-password"
          placeholder="Bearer token (optional)"
          value={mcpToken}
          onChange={(e) => setMcpToken(e.target.value)}
        />
        {mcpErr && <div className="text-[11px] font-medium text-red-600">{mcpErr}</div>}
        <Button type="submit" className="w-full" disabled={upsertMCP.isPending}>Add MCP Server</Button>
      </form>

      <SectionLabel>Shared Skills (Direct + ACP)</SectionLabel>
      <div className="mb-2 space-y-1.5">
        {skills.map((sk) => (
          <div
            key={sk.name}
            className="flex items-center justify-between gap-2 rounded-md border border-zinc-200 bg-white px-3 py-2"
          >
            <div className="min-w-0">
              <div className="truncate text-xs font-medium text-zinc-900">{sk.name}</div>
              <div className="truncate text-[11px] text-zinc-500">{sk.description || "Markdown skill"}</div>
            </div>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label={`Remove ${sk.name}`}
              onClick={() => deleteSkill.mutate(sk.name)}
            >
              <Trash2 className="h-3.5 w-3.5 text-zinc-500" />
            </Button>
          </div>
        ))}
      </div>
      <form onSubmit={handleAddSkill} className="space-y-2 rounded-md border border-zinc-200 bg-white p-3">
        <Input placeholder="Skill name (e.g. outreach)" value={skillName} onChange={(e) => setSkillName(e.target.value)} />
        <Input placeholder="Short description" value={skillDesc} onChange={(e) => setSkillDesc(e.target.value)} />
        <Textarea rows={4} placeholder="Markdown instructions..." value={skillBody} onChange={(e) => setSkillBody(e.target.value)} />
        {skillErr && <div className="text-[11px] font-medium text-red-600">{skillErr}</div>}
        <div className="space-y-1.5 pt-1">
          <Button type="submit" className="w-full" disabled={upsertSkill.isPending}>Save Skill</Button>
          {saved && <div className="text-center text-xs font-medium text-emerald-600">{saved}</div>}
        </div>
      </form>
    </>
  );
}

function RunsTab({
  botId,
  threadId,
  onSelectThread,
  events,
}: {
  botId: string;
  threadId: string;
  onSelectThread: (tid: string) => void;
  events: LiveEvent[];
}) {
  const { data: threads = [] } = useBotThreads(botId);
  const { data: runs = [] } = useBotRuns(botId);

  return (
    <>
      <SectionLabel>Threads ({threads.length})</SectionLabel>
      <div className="space-y-1">
        {threads.map((t) => (
          <button
            type="button"
            key={t.id}
            onClick={() => onSelectThread(t.id)}
            className={cn(
              "flex min-h-[36px] w-full items-center rounded-md border px-2.5 text-left font-mono text-xs transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-900 cursor-pointer",
              t.id === threadId
                ? "border-zinc-900 bg-zinc-900 text-white"
                : "border-zinc-200 bg-white text-zinc-700 hover:bg-zinc-50"
            )}
          >
            Thread {t.id.slice(0, 8)}
          </button>
        ))}
      </div>

      <SectionLabel>Durable Runs</SectionLabel>
      <div className="space-y-1.5">
        {runs.slice(0, 6).map((r) => (
          <div key={r.request_id} className="rounded-md border border-zinc-200 bg-white p-2.5 text-xs">
            <div className="mb-1 flex items-center justify-between gap-2">
              <span className="font-mono font-semibold text-zinc-900">{r.request_id.slice(0, 8)}</span>
              <Badge variant={r.status === "done" ? "success" : r.status === "failed" ? "destructive" : "secondary"}>
                {r.status}
              </Badge>
            </div>
            <div className="text-zinc-600">{r.prompt}</div>
            {r.error && <div className="mt-1 text-red-600">{r.error}</div>}
          </div>
        ))}
      </div>

      <SectionLabel>Live Events</SectionLabel>
      <div className="space-y-1">
        {events.length === 0 ? (
          <div className="rounded-md border border-zinc-200 bg-white p-3 text-xs text-zinc-500">
            No live events yet.
          </div>
        ) : (
          events.map((ev, i) => (
            <div key={i} className="rounded-md border border-zinc-200 bg-white px-2.5 py-1.5 font-mono text-[11px] text-zinc-700 break-words">
              <strong className="text-zinc-950">{ev.kind}</strong> {ev.payload}
            </div>
          ))
        )}
      </div>
    </>
  );
}

function TriggersTab({ botId, onSelectThread }: { botId: string; onSelectThread: (tid: string) => void }) {
  const { data: webhooks = [] } = useBotWebhooks(botId);
  const { data: crons = [] } = useBotCrons(botId);
  const createWebhook = useCreateWebhook(botId);
  const toggleWebhook = useToggleWebhook(botId);
  const deleteWebhook = useDeleteWebhook(botId);
  const testWebhook = useTestWebhook(botId);
  const createCron = useCreateCron(botId);
  const toggleCron = useToggleCron(botId);
  const deleteCron = useDeleteCron(botId);
  const runCronNow = useRunCronNow(botId);

  const [whName, setWhName] = useState("");
  const [whTemplate, setWhTemplate] = useState("Handle incoming lead:\n\n{{payload}}");
  const [whErr, setWhErr] = useState("");
  const [justCreated, setJustCreated] = useState<CreatedWebhook | null>(null);
  const [copied, setCopied] = useState(false);

  const [cronName, setCronName] = useState("");
  const [cronSchedule, setCronSchedule] = useState("0 9 * * 1-5");
  const [cronPrompt, setCronPrompt] = useState("");
  const [cronErr, setCronErr] = useState("");

  async function handleCreateWebhook(e: React.FormEvent) {
    e.preventDefault();
    if (!whName.trim()) {
      setWhErr("Enter a webhook name.");
      return;
    }
    setWhErr("");
    try {
      const res = await createWebhook.mutateAsync({
        name: whName.trim(),
        prompt_template: whTemplate.trim(),
        new_thread: true,
      });
      setWhName("");
      setJustCreated(res);
    } catch (err) {
      setWhErr(err instanceof Error ? err.message : "Could not create webhook.");
    }
  }

  async function handleCreateCron(e: React.FormEvent) {
    e.preventDefault();
    if (!cronName.trim() || !cronSchedule.trim() || !cronPrompt.trim()) {
      setCronErr("Enter name, schedule, and prompt.");
      return;
    }
    setCronErr("");
    try {
      await createCron.mutateAsync({
        name: cronName.trim(),
        schedule: cronSchedule.trim(),
        prompt: cronPrompt.trim(),
        new_thread: true,
      });
      setCronName("");
      setCronPrompt("");
    } catch (err) {
      setCronErr(err instanceof Error ? err.message : "Invalid schedule.");
    }
  }

  const origin = window.location.origin.startsWith("http") ? window.location.origin : "http://127.0.0.1:8787";
  const curlCmd = justCreated
    ? `curl -X POST ${origin}${justCreated.path} -H "X-Webhook-Secret: ${justCreated.secret}" -H "Content-Type: application/json" -d '{"lead":"acme"}'`
    : "";

  return (
    <>
      <SectionLabel>Webhooks ({webhooks.length})</SectionLabel>
      {justCreated && (
        <div className="mb-2 space-y-1.5 rounded-md border border-emerald-200 bg-emerald-50/70 p-2.5 text-xs">
          <div className="flex items-center justify-between gap-2">
            <span className="font-semibold text-emerald-900">Secret (shown once)</span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                navigator.clipboard?.writeText(curlCmd);
                setCopied(true);
                setTimeout(() => setCopied(false), 1500);
              }}
            >
              <Copy className="h-3 w-3" />
              <span>{copied ? "Copied" : "Copy curl"}</span>
            </Button>
          </div>
          <pre className="overflow-x-auto whitespace-pre-wrap break-all rounded border border-emerald-200 bg-white p-2 font-mono text-[10.5px] text-zinc-800">
            {curlCmd}
          </pre>
        </div>
      )}
      <div className="mb-2 space-y-1.5">
        {webhooks.map((wh) => (
          <div key={wh.id} className="space-y-1.5 rounded-md border border-zinc-200 bg-white p-2.5">
            <div className="flex items-center justify-between gap-2">
              <div className="min-w-0">
                <div className="truncate text-xs font-medium text-zinc-900">{wh.name}</div>
                <div className="truncate font-mono text-[10.5px] text-zinc-500">
                  /api/webhooks/{wh.id.slice(0, 8)} &middot; {wh.fire_count} runs
                </div>
              </div>
              <Badge variant={wh.enabled ? "success" : "secondary"}>{wh.enabled ? "on" : "paused"}</Badge>
            </div>
            <div className="flex items-center gap-1.5">
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="flex-1"
                onClick={async () => {
                  const res = await testWebhook.mutateAsync(wh.id);
                  if (res.thread_id) onSelectThread(res.thread_id);
                }}
              >
                <Play className="h-3 w-3" />
                <span>Test</span>
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => toggleWebhook.mutate({ id: wh.id, enabled: !wh.enabled })}
              >
                {wh.enabled ? "Pause" : "Enable"}
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                aria-label={`Delete ${wh.name}`}
                onClick={() => deleteWebhook.mutate(wh.id)}
              >
                <Trash2 className="h-3.5 w-3.5 text-zinc-500" />
              </Button>
            </div>
          </div>
        ))}
      </div>
      <form onSubmit={handleCreateWebhook} className="space-y-2 rounded-md border border-zinc-200 bg-white p-3">
        <Input placeholder="Name (e.g. hubspot-lead)" value={whName} onChange={(e) => setWhName(e.target.value)} />
        <Textarea rows={2} placeholder="Prompt template with {{payload}}" value={whTemplate} onChange={(e) => setWhTemplate(e.target.value)} />
        {whErr && <div className="text-[11px] font-medium text-red-600">{whErr}</div>}
        <Button type="submit" className="w-full" disabled={createWebhook.isPending}>Create Webhook</Button>
      </form>

      <SectionLabel>Cron Schedules ({crons.length})</SectionLabel>
      <div className="mb-2 space-y-1.5">
        {crons.map((c) => (
          <div key={c.id} className="space-y-1.5 rounded-md border border-zinc-200 bg-white p-2.5">
            <div className="flex items-center justify-between gap-2">
              <div className="min-w-0">
                <div className="truncate text-xs font-medium text-zinc-900">{c.name}</div>
                <div className="truncate font-mono text-[10.5px] text-zinc-500">
                  {c.schedule} &middot; {c.run_count} runs
                </div>
              </div>
              <Badge variant={c.enabled ? "success" : "secondary"}>{c.enabled ? "on" : "paused"}</Badge>
            </div>
            <div className="flex items-center gap-1.5">
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="flex-1"
                onClick={async () => {
                  const res = await runCronNow.mutateAsync(c.id);
                  if (res.thread_id) onSelectThread(res.thread_id);
                }}
              >
                <Play className="h-3 w-3" />
                <span>Run now</span>
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => toggleCron.mutate({ id: c.id, enabled: !c.enabled })}
              >
                {c.enabled ? "Pause" : "Enable"}
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                aria-label={`Delete ${c.name}`}
                onClick={() => deleteCron.mutate(c.id)}
              >
                <Trash2 className="h-3.5 w-3.5 text-zinc-500" />
              </Button>
            </div>
          </div>
        ))}
      </div>
      <form onSubmit={handleCreateCron} className="space-y-2 rounded-md border border-zinc-200 bg-white p-3">
        <Input placeholder="Name (e.g. morning-digest)" value={cronName} onChange={(e) => setCronName(e.target.value)} />
        <Input placeholder="Schedule (e.g. every 15m or 0 9 * * 1-5)" value={cronSchedule} onChange={(e) => setCronSchedule(e.target.value)} />
        <Textarea rows={2} placeholder="Prompt to run on schedule..." value={cronPrompt} onChange={(e) => setCronPrompt(e.target.value)} />
        {cronErr && <div className="text-[11px] font-medium text-red-600">{cronErr}</div>}
        <Button type="submit" className="w-full" disabled={createCron.isPending}>Add Cron Job</Button>
      </form>
    </>
  );
}

export function DetailsDrawer({
  bot,
  tab,
  onTabChange,
  threadId,
  onSelectThread,
  events,
}: {
  bot: Bot;
  tab: DetailsTab;
  onTabChange: (tab: DetailsTab) => void;
  threadId: string;
  onSelectThread: (tid: string) => void;
  events: LiveEvent[];
}) {
  return (
    <aside className="flex w-[340px] shrink-0 flex-col border-l border-zinc-200 bg-zinc-50/70">
      <div className="flex h-14 shrink-0 items-center border-b border-zinc-200 px-3">
        <div className="grid flex-1 grid-cols-5 gap-1 rounded-md border border-zinc-200 bg-zinc-100 p-0.5">
          {(["bot", "auth", "tools", "triggers", "runs"] as const).map((t) => (
            <button
              type="button"
              key={t}
              onClick={() => onTabChange(t)}
              className={cn(
                "h-8 rounded-sm text-[11px] font-medium capitalize transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-900 cursor-pointer",
                tab === t ? "bg-white text-zinc-950 shadow-2xs" : "text-zinc-600 hover:text-zinc-950"
              )}
            >
              {t}
            </button>
          ))}
        </div>
      </div>

      <div className="flex-1 overflow-y-auto p-3">
        {tab === "bot" && <BotTab bot={bot} />}
        {tab === "auth" && <AuthTab />}
        {tab === "tools" && <ToolsTab />}
        {tab === "triggers" && <TriggersTab botId={bot.id} onSelectThread={onSelectThread} />}
        {tab === "runs" && (
          <RunsTab botId={bot.id} threadId={threadId} onSelectThread={onSelectThread} events={events} />
        )}
      </div>
    </aside>
  );
}
