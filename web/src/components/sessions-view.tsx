import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { Columns3, List, Terminal, Trash2 } from "lucide-react";
import { api } from "../api/client";
import { qk, useSessions } from "../api/queries";
import type { SessionSummary } from "../api/types";
import { cn } from "../lib/utils";
import { Button } from "./ui/button";

function timeAgo(ms: number): string {
  const sec = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  if (sec < 60) return `${sec}s ago`;
  const min = Math.floor(sec / 60);
  if (min < 60) return `${min}m ago`;
  const hr = Math.floor(min / 60);
  if (hr < 24) return `${hr}h ago`;
  return `${Math.floor(hr / 24)}d ago`;
}

function cleanSessionTitle(prompt: string): string {
  const trimmed = (prompt || "").trim();
  if (!trimmed) return "Untitled session";
  const jsonStart = trimmed.indexOf("{");
  const jsonEnd = trimmed.lastIndexOf("}");
  if (jsonStart !== -1 && jsonEnd > jsonStart) {
    try {
      const parsed = JSON.parse(trimmed.slice(jsonStart, jsonEnd + 1)) as Record<string, unknown>;
      const title = typeof parsed.title === "string" ? parsed.title.trim() : "";
      const issue = typeof parsed.issue === "string" ? parsed.issue.trim() : "";
      const msg = typeof parsed.message === "string" ? parsed.message.trim() : "";
      if (title) return title;
      if (issue && msg) return `${issue}: ${msg}`;
      if (msg) return msg;
    } catch {
    }
  }
  return trimmed.replace(/^Message from bot \S+:\s*/i, "").split("\n")[0];
}

function statusDotClass(status: string): string {
  if (status === "running" || status === "queued") return "bg-emerald-500 animate-pulse";
  if (status === "failed") return "bg-red-500";
  return "bg-zinc-400";
}

function SessionCard({
  s,
  active,
  onClick,
}: {
  s: SessionSummary;
  active: boolean;
  onClick: () => void;
}) {
  const title = cleanSessionTitle(s.prompt);
  const shortRepo = s.bot_repo ? s.bot_repo.replace(/^github:/, "").split("/").pop() : "";
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn(
        "flex w-full flex-col gap-1 rounded-md border px-2.5 py-2 text-left transition-colors cursor-pointer",
        active
          ? "border-zinc-900 bg-zinc-100 text-zinc-950"
          : "border-zinc-200 bg-white hover:bg-zinc-50 text-zinc-800"
      )}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className={cn("h-1.5 w-1.5 shrink-0 rounded-full", statusDotClass(s.status))} />
          <span className="truncate text-[11px] font-semibold text-zinc-950">{s.bot_name}</span>
          {shortRepo && (
            <span className="truncate font-mono text-[10px] text-zinc-500">{shortRepo}</span>
          )}
        </div>
        <span className="shrink-0 font-mono text-[10px] text-zinc-500">
          {timeAgo(s.updated_at)}
        </span>
      </div>

      <div className="line-clamp-2 text-[11.5px] leading-snug text-zinc-700">
        {title}
      </div>

      <div className="flex items-center justify-between gap-2 text-[10px] text-zinc-500">
        <span className="font-mono">
          {s.task_count} {s.task_count === 1 ? "step" : "steps"}
        </span>
        {s.error && (
          <span className="truncate font-mono text-red-400">{s.error}</span>
        )}
      </div>
    </button>
  );
}

export function SessionsView() {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const { data: sessions = [], isLoading } = useSessions();
  const [layout, setLayout] = useState<"board" | "list">("board");
  const [clearing, setClearing] = useState(false);
  const [hiddenIds, setHiddenIds] = useState<string[]>(() => {
    try {
      return JSON.parse(localStorage.getItem("clankr-cleared-sessions") || "[]") as string[];
    } catch {
      return [];
    }
  });

  const visibleSessions = sessions.filter((s) => !hiddenIds.includes(s.request_id));
  const activeSessions = visibleSessions.filter((s) => s.status === "running" || s.status === "queued");
  const failedSessions = visibleSessions.filter((s) => s.status === "failed");
  const doneSessions = visibleSessions.filter((s) => s.status === "done");

  function openSession(s: SessionSummary) {
    navigate({
      to: "/bots/$botId",
      params: { botId: s.bot_id },
      search: { thread: s.thread_id },
    });
  }

  async function handleClearStale() {
    setClearing(true);
    const staleIds = visibleSessions
      .filter((s) => s.status === "done" || s.status === "failed")
      .map((s) => s.request_id);
    const nextHidden = Array.from(new Set([...hiddenIds, ...staleIds]));
    setHiddenIds(nextHidden);
    localStorage.setItem("clankr-cleared-sessions", JSON.stringify(nextHidden));
    try {
      await api("/api/sessions/stale", { method: "DELETE" });
      await qc.invalidateQueries({ queryKey: qk.sessions });
    } catch {
    } finally {
      setClearing(false);
    }
  }

  const columns: { id: string; title: string; dot: string; items: SessionSummary[] }[] = [
    { id: "running", title: "In Progress", dot: "bg-emerald-500 animate-pulse", items: activeSessions },
    { id: "failed", title: "Needs Attention", dot: "bg-red-500", items: failedSessions },
    { id: "done", title: "Done", dot: "bg-zinc-400", items: doneSessions },
  ];

  return (
    <div className="flex min-w-0 flex-1 overflow-hidden bg-white">
      <main className="flex min-w-0 flex-1 flex-col overflow-hidden bg-white">
        <header className="flex h-11 shrink-0 items-center justify-between gap-2 border-b border-zinc-200 px-3.5">
          <div className="flex items-center gap-2">
            <Terminal className="h-3.5 w-3.5 text-zinc-500" />
            <span className="text-xs font-semibold text-zinc-950">Worker Sessions</span>
            <span className="rounded bg-zinc-100 px-1.5 py-0.5 font-mono text-[10px] text-zinc-500">
              {visibleSessions.length}
            </span>
          </div>

          <div className="flex items-center gap-1.5">
            {(failedSessions.length > 0 || doneSessions.length > 0) && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 px-2 text-[11px]"
                disabled={clearing}
                onClick={() => void handleClearStale()}
              >
                <Trash2 className="h-3 w-3" />
                <span>Clear stale</span>
              </Button>
            )}
            <div className="inline-flex h-7 items-center rounded-md border border-zinc-200 bg-zinc-100 p-0.5 text-[11px]">
              <button
                type="button"
                onClick={() => setLayout("board")}
                className={cn(
                  "inline-flex h-6 items-center gap-1 rounded-sm px-2 font-medium transition-colors cursor-pointer",
                  layout === "board" ? "bg-white text-zinc-950 shadow-2xs" : "text-zinc-600 hover:text-zinc-950"
                )}
              >
                <Columns3 className="h-3 w-3" />
                <span>Board</span>
              </button>
              <button
                type="button"
                onClick={() => setLayout("list")}
                className={cn(
                  "inline-flex h-6 items-center gap-1 rounded-sm px-2 font-medium transition-colors cursor-pointer",
                  layout === "list" ? "bg-white text-zinc-950 shadow-2xs" : "text-zinc-600 hover:text-zinc-950"
                )}
              >
                <List className="h-3 w-3" />
                <span>List</span>
              </button>
            </div>
          </div>
        </header>

        {layout === "board" ? (
          <div className="grid min-h-0 flex-1 grid-cols-3 gap-2.5 overflow-x-auto p-2.5">
            {columns.map((col) => (
              <div
                key={col.id}
                className="flex min-w-[220px] flex-col overflow-hidden rounded-lg border border-zinc-200 bg-zinc-50/70"
              >
                <div className="flex h-9 shrink-0 items-center justify-between border-b border-zinc-200 px-2.5">
                  <div className="flex items-center gap-1.5">
                    <span className={cn("h-1.5 w-1.5 rounded-full", col.dot)} />
                    <span className="text-[11px] font-semibold text-zinc-900">{col.title}</span>
                  </div>
                  <span className="font-mono text-[10px] text-zinc-500">{col.items.length}</span>
                </div>
                <div className="flex-1 space-y-1.5 overflow-y-auto p-2">
                  {col.items.map((s) => (
                    <SessionCard
                      key={s.request_id}
                      s={s}
                      active={false}
                      onClick={() => openSession(s)}
                    />
                  ))}
                  {!isLoading && col.items.length === 0 && (
                    <div className="py-8 text-center text-[11px] text-zinc-500">Empty</div>
                  )}
                </div>
              </div>
            ))}
          </div>
        ) : (
          <div className="flex-1 overflow-y-auto p-2.5">
            <div className="mx-auto max-w-3xl space-y-1.5">
              {visibleSessions.map((s) => (
                <SessionCard
                  key={s.request_id}
                  s={s}
                  active={false}
                  onClick={() => openSession(s)}
                />
              ))}
            </div>
          </div>
        )}
      </main>
    </div>
  );
}
