import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { ArrowUpRight, CheckCircle2, Clock, Columns3, GitBranch, List, Terminal, X, XCircle } from "lucide-react";
import { useSessionDetail, useSessions } from "../api/queries";
import type { SessionSummary } from "../api/types";
import { cn } from "../lib/utils";
import { ResizableRightPane } from "./resizable-pane";
import { BotMark, Markdown } from "./shared";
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

function StatusBadge({ status }: { status: string }) {
  if (status === "running" || status === "queued") {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-500/15 px-2 py-0.5 text-[11px] font-medium text-emerald-500">
        <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500" />
        {status}
      </span>
    );
  }
  if (status === "failed") {
    return (
      <span className="inline-flex items-center gap-1 rounded-full bg-red-500/15 px-2 py-0.5 text-[11px] font-medium text-red-400">
        <XCircle className="h-3 w-3" />
        failed
      </span>
    );
  }
  return (
    <span className="inline-flex items-center gap-1 rounded-full bg-zinc-200 px-2 py-0.5 text-[11px] font-medium text-zinc-600">
      <CheckCircle2 className="h-3 w-3" />
      done
    </span>
  );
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
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn(
        "flex w-full flex-col gap-2 rounded-lg border p-3 text-left transition-colors cursor-pointer",
        active
          ? "border-zinc-900 bg-zinc-100 text-zinc-950"
          : "border-zinc-200 bg-white hover:bg-zinc-50 text-zinc-800"
      )}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <BotMark name={s.bot_name} active={active} />
          <span className="truncate text-xs font-semibold text-zinc-950">{s.bot_name}</span>
        </div>
        <span className="inline-flex shrink-0 items-center gap-1 text-[11px] text-zinc-500">
          <Clock className="h-3 w-3" />
          {timeAgo(s.updated_at)}
        </span>
      </div>

      <div className="line-clamp-3 text-xs leading-relaxed text-zinc-700">
        {s.prompt || "(empty prompt)"}
      </div>

      {s.error && (
        <div className="line-clamp-2 rounded bg-red-500/10 px-2 py-1 font-mono text-[11px] text-red-400">
          {s.error}
        </div>
      )}

      <div className="flex items-center justify-between gap-2 pt-0.5 text-[11px] text-zinc-500">
        <span className="truncate font-mono">
          {s.task_count} {s.task_count === 1 ? "step" : "steps"}
        </span>
        {s.bot_repo && (
          <span className="inline-flex max-w-[160px] items-center gap-1 truncate font-mono text-[10px] text-zinc-500">
            <GitBranch className="h-3 w-3 shrink-0" />
            <span className="truncate">{s.bot_repo.replace(/^github:/, "")}</span>
          </span>
        )}
      </div>
    </button>
  );
}

function SessionInspector({
  runId,
  onClose,
}: {
  runId: string;
  onClose?: () => void;
}) {
  const { data: detail } = useSessionDetail(runId);

  if (!detail) {
    return (
      <div className="flex flex-1 items-center justify-center p-6 text-xs text-zinc-500">
        Loading session...
      </div>
    );
  }

  return (
    <>
      <header className="flex h-14 shrink-0 items-center justify-between gap-2 border-b border-zinc-200 px-4">
        <div className="flex min-w-0 items-center gap-2">
          <BotMark name={detail.bot.name || "bot"} active />
          <span className="truncate text-sm font-semibold text-zinc-950">{detail.bot.name}</span>
          <StatusBadge status={detail.run.status} />
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          <Link
            to="/bots/$botId"
            params={{ botId: detail.run.bot_id }}
            search={{ thread: detail.run.thread_id }}
          >
            <Button type="button" variant="outline" size="sm">
              <span>Chat</span>
              <ArrowUpRight className="h-3.5 w-3.5" />
            </Button>
          </Link>
          {onClose && (
            <Button type="button" variant="ghost" size="icon" aria-label="Close session details" onClick={onClose}>
              <X className="h-4 w-4" />
            </Button>
          )}
        </div>
      </header>

      <div className="flex-1 overflow-y-auto px-5 py-5">
        <div className="space-y-5">
          <div>
            <div className="mb-1.5 text-[11px] font-medium uppercase tracking-wider text-zinc-500">Prompt</div>
            <div className="user-bubble rounded-xl px-4 py-3 text-xs leading-relaxed">
              <Markdown text={detail.run.prompt} invert />
            </div>
          </div>

          {detail.tasks.length > 0 && (
            <div className="space-y-2">
              <div className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">
                Execution Steps ({detail.tasks.length})
              </div>
              {detail.tasks.map((t, idx) => (
                <details
                  key={t.id}
                  className="rounded-lg border border-zinc-200 bg-zinc-50/70 px-3 py-2 text-xs"
                  open={t.status === "running" || t.status === "error"}
                >
                  <summary className="flex cursor-pointer select-none items-center justify-between gap-2 font-mono text-xs text-zinc-800">
                    <span className="truncate">
                      {idx + 1}. {t.tool_name}
                    </span>
                    <StatusBadge status={t.status === "ok" ? "done" : t.status} />
                  </summary>
                  <div className="mt-2 space-y-2">
                    {t.args_json && (
                      <pre className="max-h-36 overflow-auto whitespace-pre-wrap break-all rounded border border-zinc-200 bg-white p-2 font-mono text-[11px] text-zinc-600">
                        {t.args_json}
                      </pre>
                    )}
                    {t.acp_events && t.acp_events.length > 0 && (
                      <div className="space-y-1 rounded border border-zinc-200 bg-white p-2 font-mono text-[11px] text-zinc-600">
                        {t.acp_events.map((ev) => (
                          <div key={ev.id} className="whitespace-pre-wrap break-words">
                            <span className="text-zinc-400">[{ev.kind}]</span> {ev.text}
                          </div>
                        ))}
                      </div>
                    )}
                    {t.result && (
                      <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-words rounded border border-zinc-200 bg-white p-2 font-mono text-[11px] text-zinc-700">
                        {t.result}
                      </pre>
                    )}
                    {t.error && (
                      <div className="rounded border border-red-500/30 bg-red-500/10 p-2 font-mono text-[11px] text-red-400">
                        {t.error}
                      </div>
                    )}
                  </div>
                </details>
              ))}
            </div>
          )}

          {detail.run.error && (
            <div className="rounded-lg border border-red-500/30 bg-red-500/10 px-4 py-3 text-xs text-red-400">
              Run failed: {detail.run.error}
            </div>
          )}

          {detail.run.final_answer && (
            <div>
              <div className="mb-1.5 text-[11px] font-medium uppercase tracking-wider text-zinc-500">
                Final Response
              </div>
              <div className="text-sm leading-7 text-zinc-900">
                <Markdown text={detail.run.final_answer} />
              </div>
            </div>
          )}
        </div>
      </div>
    </>
  );
}

export function SessionsView() {
  const { data: sessions = [], isLoading } = useSessions();
  const [layout, setLayout] = useState<"board" | "list">("board");
  const [selectedId, setSelectedId] = useState("");

  const activeSessions = sessions.filter((s) => s.status === "running" || s.status === "queued");
  const failedSessions = sessions.filter((s) => s.status === "failed");
  const doneSessions = sessions.filter((s) => s.status === "done");

  const columns: { id: string; title: string; dot: string; items: SessionSummary[] }[] = [
    { id: "running", title: "In Progress", dot: "bg-emerald-500 animate-pulse", items: activeSessions },
    { id: "failed", title: "Needs Attention", dot: "bg-red-500", items: failedSessions },
    { id: "done", title: "Done", dot: "bg-zinc-400", items: doneSessions },
  ];

  return (
    <div className="flex min-w-0 flex-1 overflow-hidden bg-white">
      <main className="flex min-w-0 flex-1 flex-col overflow-hidden bg-white">
        <header className="flex h-14 shrink-0 items-center justify-between gap-3 border-b border-zinc-200 px-5">
          <div className="flex items-center gap-2.5">
            <Terminal className="h-4 w-4 text-zinc-500" />
            <span className="text-sm font-semibold text-zinc-950">Worker Sessions</span>
            <span className="rounded-full bg-zinc-100 px-2 py-0.5 font-mono text-[11px] text-zinc-500">
              {sessions.length}
            </span>
          </div>

          <div className="inline-flex h-9 items-center rounded-lg border border-zinc-200 bg-zinc-100 p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setLayout("board")}
              className={cn(
                "inline-flex h-8 items-center gap-1.5 rounded-md px-2.5 font-medium transition-colors cursor-pointer",
                layout === "board" ? "bg-white text-zinc-950 shadow-2xs" : "text-zinc-600 hover:text-zinc-950"
              )}
            >
              <Columns3 className="h-3.5 w-3.5" />
              <span>Board</span>
            </button>
            <button
              type="button"
              onClick={() => setLayout("list")}
              className={cn(
                "inline-flex h-8 items-center gap-1.5 rounded-md px-2.5 font-medium transition-colors cursor-pointer",
                layout === "list" ? "bg-white text-zinc-950 shadow-2xs" : "text-zinc-600 hover:text-zinc-950"
              )}
            >
              <List className="h-3.5 w-3.5" />
              <span>List</span>
            </button>
          </div>
        </header>

        {layout === "board" ? (
          <div className="grid min-h-0 flex-1 grid-cols-3 gap-4 overflow-x-auto p-4">
            {columns.map((col) => (
              <div
                key={col.id}
                className="flex min-w-[240px] flex-col overflow-hidden rounded-xl border border-zinc-200 bg-zinc-50/70"
              >
                <div className="flex h-11 shrink-0 items-center justify-between border-b border-zinc-200 px-3.5">
                  <div className="flex items-center gap-2">
                    <span className={cn("h-2 w-2 rounded-full", col.dot)} />
                    <span className="text-xs font-semibold text-zinc-900">{col.title}</span>
                  </div>
                  <span className="font-mono text-[11px] text-zinc-500">{col.items.length}</span>
                </div>
                <div className="flex-1 space-y-2.5 overflow-y-auto p-2.5">
                  {col.items.map((s) => (
                    <SessionCard
                      key={s.request_id}
                      s={s}
                      active={s.request_id === selectedId}
                      onClick={() => setSelectedId((prev) => (prev === s.request_id ? "" : s.request_id))}
                    />
                  ))}
                  {!isLoading && col.items.length === 0 && (
                    <div className="py-10 text-center text-xs text-zinc-500">Empty</div>
                  )}
                </div>
              </div>
            ))}
          </div>
        ) : (
          <div className="flex-1 overflow-y-auto p-4">
            <div className="mx-auto max-w-3xl space-y-2">
              {sessions.map((s) => (
                <SessionCard
                  key={s.request_id}
                  s={s}
                  active={s.request_id === selectedId}
                  onClick={() => setSelectedId((prev) => (prev === s.request_id ? "" : s.request_id))}
                />
              ))}
            </div>
          </div>
        )}
      </main>

      {selectedId && (
        <ResizableRightPane storageKey="session-detail" defaultWidth={460} minWidth={340} className="bg-white">
          <SessionInspector runId={selectedId} onClose={() => setSelectedId("")} />
        </ResizableRightPane>
      )}
    </div>
  );
}
