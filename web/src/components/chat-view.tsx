import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowUp } from "lucide-react";
import { useBotRuns, useSendRun, useThreadMessages } from "../api/queries";
import type { Bot, Message } from "../api/types";
import { cn } from "../lib/utils";
import { Markdown } from "./shared";
import { Button } from "./ui/button";

export type ChatViewMode = "chat" | "activity";

function filterMessagesForChat(messages: Message[]): Message[] {
  return messages.filter((m) => {
    if (m.role === "tool") return false;
    if (m.role === "assistant" && m.tool_calls && m.tool_calls.length > 0) return false;
    return Boolean(m.content && m.content.trim());
  });
}

export function ChatView({
  bot,
  threadId,
  viewMode = "chat",
  onThreadCreated,
  thinkingLabel,
  setThinkingLabel,
  activeArtifactHtml,
  onToggleArtifact,
}: {
  bot: Bot;
  threadId: string;
  viewMode?: ChatViewMode;
  onThreadCreated: (tid: string) => void;
  thinkingLabel: string;
  setThinkingLabel: (label: string) => void;
  activeArtifactHtml?: string;
  onToggleArtifact?: (html: string, title: string) => void;
}) {
  const [prompt, setPrompt] = useState("");
  const [pendingMsg, setPendingMsg] = useState<{ text: string; threadId: string } | null>(null);
  const [sendErr, setSendErr] = useState("");
  const bottomRef = useRef<HTMLDivElement | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const { data, isLoading } = useThreadMessages(bot.id, threadId);
  const { data: runs = [] } = useBotRuns(bot.id);
  const sendRun = useSendRun(bot.id);

  const messages = data?.messages ?? [];
  const compaction = data?.latest_compaction ?? null;
  const chatMessages = useMemo(() => filterMessagesForChat(messages), [messages]);
  const latestThreadRun = useMemo(
    () => runs.find((r) => r.thread_id === threadId) ?? null,
    [runs, threadId]
  );
  const showPending = Boolean(
    pendingMsg && !messages.some((m) => m.role === "user" && m.content === pendingMsg.text)
  );

  useEffect(() => {
    setPendingMsg(null);
    setSendErr("");
  }, [bot.id]);

  useEffect(() => {
    if (pendingMsg && pendingMsg.threadId && threadId && pendingMsg.threadId !== threadId) {
      setPendingMsg(null);
    }
  }, [threadId, pendingMsg]);

  useEffect(() => {
    if (pendingMsg && messages.some((m) => m.role === "user" && m.content === pendingMsg.text)) {
      setPendingMsg(null);
    }
  }, [messages, pendingMsg]);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "auto" });
  }, [messages.length, showPending, thinkingLabel]);

  function resizeComposer(el: HTMLTextAreaElement | null) {
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 160)}px`;
  }

  async function submitPrompt(overrideText?: string) {
    const text = (overrideText ?? prompt).trim();
    if (!text || sendRun.isPending) return;
    if (overrideText === undefined) {
      setPrompt("");
      if (textareaRef.current) textareaRef.current.style.height = "auto";
    }
    setSendErr("");
    setPendingMsg({ text, threadId });
    setThinkingLabel("Thinking");
    try {
      const run = await sendRun.mutateAsync({ thread_id: threadId, prompt: text });
      setPendingMsg({ text, threadId: run.thread_id });
      if (run.thread_id && run.thread_id !== threadId) {
        onThreadCreated(run.thread_id);
      }
    } catch (err) {
      setPendingMsg(null);
      setThinkingLabel("");
      setSendErr(err instanceof Error ? err.message : "Failed to send message");
    }
  }

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    submitPrompt();
  }

  function handleKeyDown(e: React.KeyboardEvent<HTMLTextAreaElement>) {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      submitPrompt();
    }
  }

  return (
    <>
      <div className="flex-1 overflow-y-auto px-4 py-4">
        <div className="mx-auto flex max-w-2xl flex-col gap-3.5">
          {compaction && (
            <div className="rounded-lg border border-zinc-200 bg-zinc-50 p-3 text-xs text-zinc-600">
              <div className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-zinc-500">
                Compacted Summary
              </div>
              <Markdown text={compaction.summary} />
            </div>
          )}

          {viewMode === "chat"
            ? chatMessages.map((m) => (
                <div key={m.id} className={cn("flex w-full", m.role === "user" ? "justify-end" : "justify-start")}>
                  {m.role === "user" ? (
                    <div className="user-bubble max-w-[80%] rounded-2xl px-4 py-2.5 text-[14px] leading-relaxed">
                      <Markdown text={m.content} invert />
                    </div>
                  ) : (
                    <div className="w-full text-[14.5px] leading-7 text-zinc-900">
                      <Markdown
                        text={m.content}
                        activeArtifactHtml={activeArtifactHtml}
                        onOpenArtifact={onToggleArtifact}
                      />
                    </div>
                  )}
                </div>
              ))
            : messages.map((m) => {
                if (m.role === "tool") {
                  const preview = m.content.length > 90 ? `${m.content.slice(0, 90).replace(/\s+/g, " ")}...` : m.content;
                  return (
                    <div key={m.id} className="flex w-full justify-start">
                      <details className="w-full rounded-lg border border-zinc-200 bg-zinc-50/70 px-3 py-2 text-xs text-zinc-500" open>
                        <summary className="cursor-pointer select-none font-mono text-[11px] text-zinc-500 hover:text-zinc-900">
                          Tool output ({m.content.length.toLocaleString()} chars) &middot; {preview}
                        </summary>
                        <pre className="mt-2 max-h-60 overflow-auto whitespace-pre-wrap break-words rounded border border-zinc-200 bg-white p-2.5 font-mono text-[11px] text-zinc-700">
                          {m.content}
                        </pre>
                      </details>
                    </div>
                  );
                }
                const hasContent = Boolean(m.content && m.content.trim());
                const hasToolCalls = Boolean(m.tool_calls && m.tool_calls.length > 0);
                return (
                  <div key={m.id} className={cn("flex w-full", m.role === "user" ? "justify-end" : "justify-start")}>
                    {m.role === "user" ? (
                      <div className="user-bubble max-w-[80%] rounded-2xl px-4 py-2.5 text-[14px] leading-relaxed">
                        <Markdown text={m.content} invert />
                      </div>
                    ) : (
                      <div className="w-full space-y-2 text-[14px] leading-relaxed text-zinc-900">
                        {hasContent && (
                          <Markdown
                            text={m.content}
                            activeArtifactHtml={activeArtifactHtml}
                            onOpenArtifact={onToggleArtifact}
                          />
                        )}
                        {hasToolCalls && (
                          <div className="space-y-1.5">
                            {m.tool_calls!.map((tc) => (
                              <details
                                key={tc.id}
                                className="rounded-lg border border-zinc-200 bg-zinc-50/70 px-3 py-1.5 text-xs text-zinc-500"
                                open
                              >
                                <summary className="cursor-pointer select-none font-mono text-[11px] text-zinc-600 hover:text-zinc-900">
                                  Ran {tc.function.name}
                                </summary>
                                <pre className="mt-1.5 max-h-48 overflow-auto whitespace-pre-wrap break-all rounded border border-zinc-200 bg-white p-2 font-mono text-[11px] text-zinc-700">
                                  {tc.function.arguments}
                                </pre>
                              </details>
                            ))}
                          </div>
                        )}
                      </div>
                    )}
                  </div>
                );
              })}

          {showPending && pendingMsg && (
            <div className="flex w-full justify-end">
              <div className="user-bubble max-w-[80%] rounded-2xl px-4 py-2.5 text-[14px] leading-relaxed opacity-90">
                <Markdown text={pendingMsg.text} invert />
              </div>
            </div>
          )}

          {thinkingLabel && (
            <div className="flex justify-start">
              <div className="inline-flex items-center gap-2.5 rounded-full border border-zinc-200 bg-zinc-50 px-3.5 py-1.5 text-xs text-zinc-600">
                <span className="flex items-center gap-1">
                  <span className="thinking-dot" />
                  <span className="thinking-dot" />
                  <span className="thinking-dot" />
                </span>
                <span>{thinkingLabel}</span>
              </div>
            </div>
          )}

          {!thinkingLabel && latestThreadRun?.status === "failed" && latestThreadRun.error && (
            <div className="rounded-lg border border-red-500/30 bg-red-500/10 px-3.5 py-2.5 text-xs text-red-400">
              Run failed: {latestThreadRun.error}
            </div>
          )}

          {!isLoading && messages.length === 0 && !showPending && !thinkingLabel && (
            <div className="py-24 text-center">
              <div className="mx-auto mb-3 flex h-11 w-11 items-center justify-center rounded-xl border border-zinc-200 bg-zinc-50 font-mono text-xs font-semibold uppercase text-zinc-700">
                {bot.name.slice(0, 2)}
              </div>
              <div className="text-base font-medium text-zinc-900">{bot.name}</div>
              <div className="mt-1 text-xs text-zinc-500">{bot.role || "Send a message to start a durable thread."}</div>
            </div>
          )}
          <div ref={bottomRef} />
        </div>
      </div>

      <div className="shrink-0 bg-white px-4 pb-3 pt-1.5">
        <div className="mx-auto max-w-2xl">
          {sendErr && <div className="mb-1 text-xs font-medium text-red-500">{sendErr}</div>}
          <form
            onSubmit={handleSubmit}
            className="flex items-end gap-1.5 rounded-xl border border-zinc-200 bg-zinc-50/70 p-1.5 shadow-2xs focus-within:border-zinc-400"
          >
            <textarea
              ref={textareaRef}
              rows={1}
              className="max-h-40 min-h-[38px] flex-1 resize-none border-0 !bg-transparent px-2.5 py-2 text-sm leading-5 text-zinc-950 placeholder:text-zinc-500 focus:outline-none disabled:opacity-50"
              placeholder={`Message ${bot.name}...`}
              value={prompt}
              onChange={(e) => {
                setPrompt(e.target.value);
                resizeComposer(e.target);
              }}
              onKeyDown={handleKeyDown}
            />
            <Button type="submit" size="icon" className="h-9 w-9 rounded-xl" disabled={!prompt.trim() || sendRun.isPending} aria-label="Send">
              <ArrowUp className="h-4 w-4" />
            </Button>
          </form>
        </div>
      </div>
    </>
  );
}
