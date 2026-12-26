import { useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { GitBranch, Hash, Moon, PanelLeftClose, PanelLeftOpen, Plus, SquareTerminal, Sun, Terminal, X } from "lucide-react";
import { prefetchBot, useBots, useCreateBot, useCreateRoom, useRooms } from "../api/queries";
import { MODEL_SUGGESTIONS, PROVIDER_PRESETS } from "../api/types";
import { cn } from "../lib/utils";
import { RepoPicker } from "./repo-picker";
import { BotMark, ModelPicker } from "./shared";
import { Button } from "./ui/button";
import { Input } from "./ui/input";
import { Select } from "./ui/select";

export function Sidebar({
  activeBotId,
  activeRoomId,
  activeSessions,
  showNewBot,
  setShowNewBot,
}: {
  activeBotId?: string;
  activeRoomId?: string;
  activeSessions?: boolean;
  showNewBot: boolean;
  setShowNewBot: (open: boolean) => void;
}) {
  const qc = useQueryClient();
  const { data: bots = [] } = useBots();
  const { data: rooms = [] } = useRooms();
  const createBot = useCreateBot();
  const createRoom = useCreateRoom();
  const navigate = useNavigate();

  const [showNewRoom, setShowNewRoom] = useState(false);
  const [roomName, setRoomName] = useState("");
  const [roomMembers, setRoomMembers] = useState<string[]>([]);
  const [roomErr, setRoomErr] = useState("");
  const [dark, setDark] = useState(() => document.documentElement.classList.contains("dark"));
  const [collapsed, setCollapsed] = useState(() => localStorage.getItem("clankr-sidebar-collapsed") === "1");
  const [width, setWidth] = useState(() => {
    const raw = Number(localStorage.getItem("clankr-sidebar-width"));
    return Number.isFinite(raw) && raw >= 200 && raw <= 420 ? raw : 256;
  });
  const [dragging, setDragging] = useState(false);
  const draggingRef = useRef(false);

  useEffect(() => {
    if (!dragging) return;
    const onMove = (e: MouseEvent) => {
      if (!draggingRef.current) return;
      if (e.clientX < 140) {
        setCollapsed(true);
        localStorage.setItem("clankr-sidebar-collapsed", "1");
        return;
      }
      setCollapsed(false);
      localStorage.setItem("clankr-sidebar-collapsed", "0");
      const next = Math.max(200, Math.min(420, e.clientX));
      setWidth(next);
      localStorage.setItem("clankr-sidebar-width", String(next));
    };
    const onUp = () => {
      draggingRef.current = false;
      setDragging(false);
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
    return () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
  }, [dragging]);

  function toggleCollapsed() {
    const next = !collapsed;
    setCollapsed(next);
    localStorage.setItem("clankr-sidebar-collapsed", next ? "1" : "0");
  }

  function startDrag(e: React.MouseEvent) {
    e.preventDefault();
    draggingRef.current = true;
    setDragging(true);
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";
  }

  function toggleTheme() {
    const next = !dark;
    setDark(next);
    document.documentElement.classList.toggle("dark", next);
    localStorage.setItem("clankr-theme", next ? "dark" : "light");
  }

  const [name, setName] = useState("");
  const [role, setRole] = useState("");
  const [repo, setRepo] = useState("");
  const [provider, setProvider] = useState("pi-acp");
  const [model, setModel] = useState("google-ai-ultra/gemini-4-neon");
  const [err, setErr] = useState("");

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    const fallbackName = repo ? repo.split("/").pop() ?? "" : "";
    const finalName = name.trim() || fallbackName;
    if (!finalName) {
      setErr("Enter a bot name or pick a repository.");
      return;
    }
    setErr("");
    try {
      const created = await createBot.mutateAsync({
        name: finalName,
        role: role.trim() || (repo ? `Engineer on ${repo}` : "Assistant"),
        provider,
        model: model.trim(),
        repo: repo.trim(),
      });
      setName("");
      setRole("");
      setRepo("");
      setShowNewBot(false);
      navigate({ to: "/bots/$botId", params: { botId: created.id } });
    } catch {
      setErr("Could not create bot (name may already exist).");
    }
  }

  async function handleCreateRoom(e: React.FormEvent) {
    e.preventDefault();
    if (!roomName.trim()) {
      setRoomErr("Enter a group name.");
      return;
    }
    setRoomErr("");
    try {
      const created = await createRoom.mutateAsync({
        name: roomName.trim(),
        member_ids: roomMembers.length > 0 ? roomMembers : bots.map((b) => b.id),
      });
      setRoomName("");
      setRoomMembers([]);
      setShowNewRoom(false);
      navigate({ to: "/rooms/$roomId", params: { roomId: created.id } });
    } catch {
      setRoomErr("Could not create group.");
    }
  }

  if (collapsed) {
    return (
      <aside className="flex w-12 shrink-0 flex-col items-center border-r border-zinc-200 bg-zinc-50/70 py-3 gap-2">
        <Button
          type="button"
          variant="ghost"
          size="icon"
          title="Expand sidebar"
          aria-label="Expand sidebar"
          onClick={toggleCollapsed}
        >
          <PanelLeftOpen className="h-4 w-4" />
        </Button>
        <Link to="/sessions" title="Sessions">
          <Button type="button" variant={activeSessions ? "secondary" : "ghost"} size="icon" aria-label="Sessions">
            <Terminal className="h-4 w-4" />
          </Button>
        </Link>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          title={dark ? "Switch to light mode" : "Switch to dark mode"}
          aria-label="Toggle theme"
          onClick={toggleTheme}
        >
          {dark ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
        </Button>
      </aside>
    );
  }

  return (
    <aside
      style={{ width }}
      className="relative flex shrink-0 flex-col border-r border-zinc-200 bg-zinc-50/70"
    >
      <div
        role="separator"
        aria-orientation="vertical"
        aria-label="Resize sidebar"
        onMouseDown={startDrag}
        className={cn(
          "group absolute bottom-0 right-0 top-0 z-30 flex w-2.5 translate-x-1/2 cursor-col-resize items-center justify-center transition-colors",
          dragging ? "bg-zinc-500/30" : "hover:bg-zinc-400/20"
        )}
      >
        <div
          className={cn(
            "h-10 w-1 rounded-full transition-colors",
            dragging ? "bg-zinc-400" : "bg-zinc-400/40 group-hover:bg-zinc-400"
          )}
        />
      </div>
      {dragging && <div className="fixed inset-0 z-20 cursor-col-resize" />}
      <div className="flex h-11 items-center justify-between border-b border-zinc-200 px-2.5">
        <Link to="/" className="flex h-9 items-center gap-2 rounded-md px-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-900">
          <div className="flex h-7 w-7 items-center justify-center rounded-md bg-zinc-900 text-white">
            <SquareTerminal className="h-4 w-4" />
          </div>
          <span className="text-sm font-semibold tracking-tight text-zinc-900">clankr</span>
        </Link>
        <div className="flex items-center gap-1">
          <Button
            type="button"
            variant="ghost"
            size="icon"
            title="Collapse sidebar"
            aria-label="Collapse sidebar"
            onClick={toggleCollapsed}
          >
            <PanelLeftClose className="h-4 w-4" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            title={dark ? "Switch to light mode" : "Switch to dark mode"}
            aria-label="Toggle theme"
            onClick={toggleTheme}
          >
            {dark ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
          </Button>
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
      </div>

      {showNewBot && (
        <form onSubmit={handleSubmit} className="space-y-2 border-b border-zinc-200 bg-white p-3">
          <div className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">Spawn Bot</div>
          <RepoPicker
            value={repo}
            onChange={(nextRepo) => {
              setRepo(nextRepo);
              if (!name.trim() && nextRepo) {
                setName(nextRepo.split("/").pop() ?? "");
              }
            }}
          />
          <Input placeholder="Bot name" value={name} onChange={(e) => setName(e.target.value)} autoFocus />
          <Input placeholder="Role (optional)" value={role} onChange={(e) => setRole(e.target.value)} />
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
          {err && <div className="text-[11px] font-medium text-red-600">{err}</div>}
          <div className="flex items-center gap-2 pt-0.5">
            <Button type="submit" className="flex-1" disabled={createBot.isPending}>
              Spawn Bot
            </Button>
            <Button type="button" variant="outline" onClick={() => setShowNewBot(false)}>
              Cancel
            </Button>
          </div>
        </form>
      )}

      <div className="flex-1 overflow-y-auto p-2 space-y-1">
        <Link
          to="/sessions"
          className={cn(
            "mb-2 flex w-full items-center justify-between gap-2 rounded-md px-2.5 py-2 text-xs font-medium transition-colors",
            activeSessions ? "bg-zinc-200/80 text-zinc-950" : "text-zinc-600 hover:bg-zinc-100 hover:text-zinc-950"
          )}
        >
          <span className="flex items-center gap-2">
            <Terminal className="h-3.5 w-3.5" />
            <span>Sessions</span>
          </span>
          {bots.some((b) => b.status === "running") && (
            <span className="inline-flex items-center gap-1 text-[10px] font-medium text-emerald-500">
              <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500" />
              {bots.filter((b) => b.status === "running").length}
            </span>
          )}
        </Link>

        <div className="px-2 pb-1 pt-1 text-[11px] font-medium uppercase tracking-wider text-zinc-500">Bots</div>
        {bots.map((b) => {
          const active = b.id === activeBotId;
          return (
            <Link
              key={b.id}
              to="/bots/$botId"
              params={{ botId: b.id }}
              onMouseEnter={() => void prefetchBot(qc, b.id)}
              onFocus={() => void prefetchBot(qc, b.id)}
              className={cn(
                "flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-900",
                active ? "bg-zinc-200/80 text-zinc-950" : "text-zinc-700 hover:bg-zinc-100"
              )}
            >
              <BotMark name={b.name} active={active} />
              <div className="min-w-0 flex-1">
                <div className="flex items-center justify-between gap-1.5">
                  <span className="truncate text-xs font-semibold text-zinc-900">{b.name}</span>
                  {b.status === "running" && (
                    <span className="inline-flex shrink-0 items-center gap-1 text-[10px] font-medium text-emerald-500">
                      <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500" />
                      working
                    </span>
                  )}
                  {b.status === "failed" && (
                    <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-red-500" title="Last run failed" />
                  )}
                </div>
                <div className="flex items-center gap-1 truncate text-[11px] text-zinc-500">
                  {b.repo ? (
                    <>
                      <GitBranch className="h-3 w-3 shrink-0 text-zinc-400" />
                      <span className="truncate">{b.repo}</span>
                    </>
                  ) : (
                    <span className="truncate">{b.role}</span>
                  )}
                </div>
              </div>
            </Link>
          );
        })}

        <div className="mt-4 flex items-center justify-between border-t border-zinc-200 px-2 pt-2">
          <span className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">Groups</span>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            title="New Group Chat"
            aria-label="New Group Chat"
            onClick={() => setShowNewRoom((v) => !v)}
          >
            {showNewRoom ? <X className="h-3.5 w-3.5" /> : <Plus className="h-3.5 w-3.5" />}
          </Button>
        </div>

        {showNewRoom && (
          <form onSubmit={handleCreateRoom} className="space-y-2 rounded-md border border-zinc-200 bg-white p-2.5">
            <Input placeholder="Group name (e.g. launch-team)" value={roomName} onChange={(e) => setRoomName(e.target.value)} autoFocus />
            <div className="space-y-1">
              {bots.map((b) => {
                const checked = roomMembers.includes(b.id);
                return (
                  <label key={b.id} className="flex items-center gap-2 text-xs text-zinc-700 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={checked}
                      onChange={() =>
                        setRoomMembers((prev) => (checked ? prev.filter((id) => id !== b.id) : [...prev, b.id]))
                      }
                    />
                    <span className="truncate">{b.name}</span>
                  </label>
                );
              })}
            </div>
            {roomErr && <div className="text-[11px] font-medium text-red-600">{roomErr}</div>}
            <Button type="submit" className="w-full" disabled={createRoom.isPending}>
              Create Group
            </Button>
          </form>
        )}

        {rooms.map((r) => {
          const active = r.id === activeRoomId;
          return (
            <Link
              key={r.id}
              to="/rooms/$roomId"
              params={{ roomId: r.id }}
              className={cn(
                "flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-900",
                active ? "bg-zinc-200/80 text-zinc-950" : "text-zinc-700 hover:bg-zinc-100"
              )}
            >
              <div
                className={cn(
                  "flex h-8 w-8 shrink-0 items-center justify-center rounded-md border transition-colors",
                  active ? "border-zinc-900 bg-zinc-900 text-white" : "border-zinc-200 bg-white text-zinc-700"
                )}
              >
                <Hash className="h-3.5 w-3.5" />
              </div>
              <div className="min-w-0 flex-1">
                <div className="truncate text-xs font-semibold text-zinc-900">{r.name}</div>
                <div className="truncate text-[11px] text-zinc-500">
                  {r.member_ids.length} {r.member_ids.length === 1 ? "bot" : "bots"}
                </div>
              </div>
            </Link>
          );
        })}
      </div>
    </aside>
  );
}
