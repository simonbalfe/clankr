import { useState } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { Plus, SquareTerminal, X } from "lucide-react";
import { useBots, useCreateBot } from "../api/queries";
import { EXECUTOR_PRESETS, MODEL_SUGGESTIONS, PROVIDER_PRESETS } from "../api/types";
import { cn } from "../lib/utils";
import { BotMark, ModelPicker } from "./shared";
import { Button } from "./ui/button";
import { Input } from "./ui/input";
import { Select } from "./ui/select";

export function Sidebar({
  activeBotId,
  showNewBot,
  setShowNewBot,
}: {
  activeBotId?: string;
  showNewBot: boolean;
  setShowNewBot: (open: boolean) => void;
}) {
  const { data: bots = [] } = useBots();
  const createBot = useCreateBot();
  const navigate = useNavigate();

  const [name, setName] = useState("");
  const [role, setRole] = useState("");
  const [provider, setProvider] = useState("openrouter");
  const [model, setModel] = useState("anthropic/claude-sonnet-4");
  const [executor, setExecutor] = useState("pi-acp");
  const [err, setErr] = useState("");

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (!name.trim()) {
      setErr("Enter a bot name first.");
      return;
    }
    setErr("");
    try {
      const created = await createBot.mutateAsync({
        name: name.trim(),
        role: role.trim() || "Assistant",
        provider,
        model: model.trim(),
        executor: provider === "agy" ? executor.trim() || "pi-acp" : "",
      });
      setName("");
      setRole("");
      setShowNewBot(false);
      navigate({ to: "/bots/$botId", params: { botId: created.id } });
    } catch {
      setErr("Could not create bot (name may already exist).");
    }
  }

  return (
    <aside className="flex w-64 shrink-0 flex-col border-r border-zinc-200 bg-zinc-50/70">
      <div className="flex h-14 items-center justify-between border-b border-zinc-200 px-3">
        <Link to="/" className="flex h-9 items-center gap-2 rounded-md px-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-900">
          <div className="flex h-7 w-7 items-center justify-center rounded-md bg-zinc-900 text-white">
            <SquareTerminal className="h-4 w-4" />
          </div>
          <span className="text-sm font-semibold tracking-tight text-zinc-900">clankr</span>
        </Link>
        <Button
          type="button"
          variant={showNewBot ? "default" : "outline"}
          size="icon"
          title="New Bot"
          aria-label="New Bot"
          onClick={() => setShowNewBot(!showNewBot)}
        >
          {showNewBot ? <X className="h-4 w-4" /> : <Plus className="h-4 w-4" />}
        </Button>
      </div>

      {showNewBot && (
        <form onSubmit={handleSubmit} className="space-y-2 border-b border-zinc-200 bg-white p-3">
          <div className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">New Bot</div>
          <Input placeholder="Bot name" value={name} onChange={(e) => setName(e.target.value)} autoFocus />
          <Input placeholder="Role" value={role} onChange={(e) => setRole(e.target.value)} />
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
            <Select value={executor} onChange={(e) => setExecutor(e.target.value)}>
              {EXECUTOR_PRESETS.map((ex) => (
                <option key={ex} value={ex}>ACP: {ex}</option>
              ))}
            </Select>
          )}
          {err && <div className="text-[11px] font-medium text-red-600">{err}</div>}
          <div className="flex items-center gap-2 pt-0.5">
            <Button type="submit" className="flex-1" disabled={createBot.isPending}>
              Create Bot
            </Button>
            <Button type="button" variant="outline" onClick={() => setShowNewBot(false)}>
              Cancel
            </Button>
          </div>
        </form>
      )}

      <div className="flex-1 overflow-y-auto p-2 space-y-1">
        {bots.map((b) => {
          const active = b.id === activeBotId;
          return (
            <Link
              key={b.id}
              to="/bots/$botId"
              params={{ botId: b.id }}
              className={cn(
                "flex w-full items-center gap-2.5 rounded-md px-2 py-2 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-900",
                active ? "bg-zinc-200/80 text-zinc-950" : "text-zinc-700 hover:bg-zinc-100"
              )}
            >
              <BotMark name={b.name} active={active} />
              <div className="min-w-0 flex-1">
                <div className="truncate text-xs font-semibold text-zinc-900">{b.name}</div>
                <div className="truncate text-[11px] text-zinc-500">
                  {b.provider || "agy"} &middot; {b.role}
                </div>
              </div>
            </Link>
          );
        })}
      </div>
    </aside>
  );
}
