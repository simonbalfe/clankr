import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { ArrowUpRight, CheckCircle2, Clock, GitBranch, Terminal, XCircle } from "lucide-react";
import { useSessionDetail, useSessions } from "../api/queries";
import { cn } from "../lib/utils";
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

export function SessionsView() {
  const { data: sessions = [], isLoading } = useSessions();
  const [filter, setFilter] = useState<"all" | "running" | "failed">("all");
  const [selectedId, setSelectedId] = useState("");

  const filtered = sessions.filter((s) => {
    if (filter === "running") return s.status === "running" || s.status === "queued";
    if (filter === "failed") return s.status === "failed";
    return true;
  });

  const activeId = selectedId && filtered.some((s) => s.request_id === selectedId)
    ? selectedId
    : filtered[0]?.request_id ?? "";
  const { data: detail } = useSessionDetail(activeId);

  return (
    <main className="flex min-w-0 flex-1 overflow-hidden bg-white">
      <section className="flex w-80 shrink-0 flex-col border-r border-zinc-200 bg-zinc-50/70">
        <div className="flex h-14 shrink-0 items-center justify-between border-b border-zinc-200 px-3">
          <div className="flex items-center gap-2">
            <Terminal className="h-4 w-4 text-zinc-500" />
            <span className="text-sm font-semibold text-zinc-950">Sessions</span>
          </div>
          <div className="inline-flex h-8 items-center rounded-md border border-zinc-200 bg-zinc-100 p-0.5 text-[11px]">
            {(["all", "running", "failed"] as const).map((f) => (
              <button
                key={f}
                type="button"
                onClick={() => setFilter(f)}
                className={cn(
                  "h-7 rounded-sm px-2 font-medium capitalize transition-colors cursor-pointer",
                  filter === f ? "bg-white text-zinc-950 shadow-2xs" : "text-zinc-600 hover:text-zinc-950"
                )}
              >
                {f}
              </button>
            ))}
          </div>
        </div>

        <div className="flex-1 overflow-y-auto p-2 space-y-1">
          {filtered.map((s) => {
            const active = s.request_id === activeId;
            return (
              <button
                key={s.request_id}
                type="button"
                onClick={() => setSelectedId(s.request_id)}
                className={cn(
                  "flex w-full flex-col gap-1.5 rounded-lg px-2.5 py-2.5 text-left transition-colors cursor-pointer",
                  active ? "bg-zinc-200/80 text-zinc-950" : "hover:bg-zinc-100 text-zinc-700"
                )}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-2">
                    <BotMark name={s.bot_name} active={active} />
                    <span className="truncate text-xs font-semibold text-zinc-950">{s.bot_name}</span>
                  </div>
                  <StatusBadge status={s.status} />
                </div>
                <div className="line-clamp-2 text-xs text-zinc-600">
                  {s.prompt || "(empty prompt)"}
                </div>
                <div className="flex items-center justify-between gap-2 text-[11px] text-zinc-500">
                  <span className="truncate font-mono">
                    {s.task_count} {s.task_count === 1 ? "step" : "steps"}
                  </span>
                  <span className="inline-flex shrink-0 items-center gap-1">
                    <Clock className="h-3 w-3" />
                    {timeAgo(s.updated_at)}
                  </span>
                </div>
              </button>
            );
          })}
          {!isLoading && filtered.length === 0 && (
            <div className="px-3 py-12 text-center text-xs text-zinc-500">
              No sessions match this filter.
            </div>
          )}
        </div>
      </section>

      <section className="flex min-w-0 flex-1 flex-col overflow-hidden bg-white">
        {!detail ? (
          <div className="flex flex-1 items-center justify-center text-xs text-zinc-500">
            Select a session to inspect its steps and output.
          </div>
        ) : (
          <>
            <header className="flex h-14 shrink-0 items-center justify-between gap-3 border-b border-zinc-200 px-6">
              <div className="flex min-w-0 items-center gap-2.5">
                <BotMark name={detail.bot.name || "bot"} active />
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <span className="truncate text-sm font-semibold text-zinc-950">{detail.bot.name}</span>
                    <StatusBadge status={detail.run.status} />
                    {detail.bot.repo && (
                      <span className="inline-flex items-center gap-1 rounded-md border border-zinc-200 bg-zinc-50 px-1.5 py-0.5 font-mono text-[11px] text-zinc-600">
                        <GitBranch className="h-3 w-3 text-zinc-400" />
                        {detail.bot.repo}
                      </span>
                    )}
                  </div>
                </div>
              </div>
              <Link
                to="/bots/$botId"
                params={{ botId: detail.run.bot_id }}
                search={{ thread: detail.run.thread_id }}
              >
                <Button type="button" variant="outline" size="sm">
                  <span>Open in Chat</span>
                  <ArrowUpRight className="h-3.5 w-3.5" />
                </Button>
              </Link>
            </header>

            <div className="flex-1 overflow-y-auto px-6 py-6">
              <div className="mx-auto max-w-3xl space-y-6">
                <div>
                  <div className="mb-1.5 text-[11px] font-medium uppercase tracking-wider text-zinc-500">Prompt</div>
                  <div className="user-bubble rounded-xl px-4 py-3 text-sm leading-relaxed">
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
                        className="rounded-lg border border-zinc-200 bg-zinc-50/70 px-3.5 py-2.5 text-xs"
                        open={t.status === "running" || t.status === "error"}
                      >
                        <summary className="flex cursor-pointer select-none items-center justify-between gap-2 font-mono text-xs text-zinc-800">
                          <span className="truncate">
                            {idx + 1}. {t.tool_name}
                          </span>
                          <StatusBadge status={t.status === "ok" ? "done" : t.status} />
                        </summary>
                        <div className="mt-2.5 space-y-2">
                          {t.args_json && (
                            <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-all rounded border border-zinc-200 bg-white p-2.5 font-mono text-[11px] text-zinc-600">
                              {t.args_json}
                            </pre>
                          )}
                          {t.acp_events && t.acp_events.length > 0 && (
                            <div className="space-y-1 rounded border border-zinc-200 bg-white p-2.5 font-mono text-[11px] text-zinc-600">
                              {t.acp_events.map((ev) => (
                                <div key={ev.id} className="whitespace-pre-wrap break-words">
                                  <span className="text-zinc-400">[{ev.kind}]</span> {ev.text}
                                </div>
                              ))}
                            </div>
                          )}
                          {t.result && (
                            <pre className="max-h-56 overflow-auto whitespace-pre-wrap break-words rounded border border-zinc-200 bg-white p-2.5 font-mono text-[11px] text-zinc-700">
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
                    <div className="text-[14.5px] leading-7 text-zinc-900">
                      <Markdown text={detail.run.final_answer} />
                    </div>
                  </div>
                )}
              </div>
            </div>
          </>
        )}
      </section>
    </main>
  );
}
