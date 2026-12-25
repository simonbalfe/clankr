import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowUp } from "lucide-react";
import { useSendRun, useThreadMessages } from "../api/queries";
import type { Bot, Message } from "../api/types";
import { cn } from "../lib/utils";
import { Markdown } from "./shared";
import { Button } from "./ui/button";

export type ChatViewMode = "chat" | "activity";

type DisplayItem =
  | { kind: "message"; msg: Message }
  | { kind: "steps"; id: string; toolNames: string[]; messages: Message[] };

function groupMessagesForChat(messages: Message[]): DisplayItem[] {
  const out: DisplayItem[] = [];
  let pendingSteps: Message[] = [];
  let pendingNames: string[] = [];

  const flush = () => {
    if (pendingSteps.length === 0) return;
    out.push({
      kind: "steps",
      id: `steps-${pendingSteps[0].id}`,
      toolNames: pendingNames,
      messages: pendingSteps,
    });
    pendingSteps = [];
    pendingNames = [];
  };

  for (const m of messages) {
    const hasContent = Boolean(m.content && m.content.trim());
    const hasTools = Boolean(m.tool_calls && m.tool_calls.length > 0);
    if (m.role === "tool") {
      pendingSteps.push(m);
      continue;
    }
    if (m.role === "assistant" && hasTools) {
      for (const tc of m.tool_calls ?? []) {
        pendingNames.push(tc.function.name);
      }
      pendingSteps.push(m);
      continue;
    }
    if (m.role === "assistant" && !hasContent) {
      continue;
    }
    flush();
    out.push({ kind: "message", msg: m });
  }
  flush();
  return out;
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
  const sendRun = useSendRun(bot.id);

  const messages = data?.messages ?? [];
  const compaction = data?.latest_compaction ?? null;
  const chatItems = useMemo(() => groupMessagesForChat(messages), [messages]);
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
      <div className="flex-1 overflow-y-auto px-6 py-6">
        <div className="mx-auto flex max-w-3xl flex-col gap-3">
          {compaction && (
            <div className="rounded-md border border-zinc-200 bg-zinc-50 p-3 text-xs text-zinc-600">
              <div className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-zinc-500">
                Compacted Summary
              </div>
              <Markdown text={compaction.summary} />
            </div>
          )}

          {viewMode === "chat"
            ? chatItems.map((item) => {
                if (item.kind === "steps") {
                  const unique = Array.from(new Set(item.toolNames));
                  const count = item.toolNames.length || item.messages.length;
                  const summary = unique.slice(0, 3).join(", ") + (unique.length > 3 ? ` +${unique.length - 3}` : "");
                  return (
                    <div key={item.id} className="flex w-full justify-start">
                      <details className="max-w-[85%] rounded-md border border-zinc-200 bg-zinc-50/70 px-3 py-1.5 text-xs text-zinc-500">
                        <summary className="cursor-pointer select-none font-mono text-[11px] text-zinc-500 hover:text-zinc-900">
                          {count} {count === 1 ? "step" : "steps"}
                          {summary ? ` · ${summary}` : ""}
                        </summary>
                        <div className="mt-2 space-y-2">
                          {item.messages.map((sm) => {
                            if (sm.role === "tool") {
                              return (
                                <pre
                                  key={sm.id}
                                  className="max-h-48 overflow-auto whitespace-pre-wrap break-words rounded border border-zinc-200 bg-white p-2 font-mono text-[11px] text-zinc-700"
                                >
                                  {sm.content}
                                </pre>
                              );
                            }
                            return (
                              <div key={sm.id} className="space-y-1">
                                {sm.content?.trim() && (
                                  <div className="text-xs text-zinc-600">{sm.content.trim()}</div>
                                )}
                                {sm.tool_calls?.map((tc) => (
                                  <div key={tc.id} className="rounded border border-zinc-200 bg-white p-2 font-mono text-[11px] text-zinc-700">
                                    <div className="font-semibold text-zinc-900">{tc.function.name}</div>
                                    <div className="mt-0.5 break-all text-zinc-500">{tc.function.arguments}</div>
                                  </div>
                                ))}
                              </div>
                            );
                          })}
                        </div>
                      </details>
                    </div>
                  );
                }
                const m = item.msg;
                const hasContent = Boolean(m.content && m.content.trim());
                if (!hasContent) return null;
                return (
                  <div key={m.id} className={cn("flex w-full", m.role === "user" ? "justify-end" : "justify-start")}>
                    <div
                      className={cn(
                        "max-w-[85%] rounded-lg px-3.5 py-2.5 text-[13.5px] leading-relaxed",
                        m.role === "user" && "bg-zinc-900 text-zinc-50",
                        m.role === "assistant" && "border border-zinc-200 bg-zinc-50 text-zinc-900"
                      )}
                    >
                      <Markdown
                        text={m.content}
                        invert={m.role === "user"}
                        activeArtifactHtml={activeArtifactHtml}
                        onOpenArtifact={m.role === "assistant" ? onToggleArtifact : undefined}
                      />
                    </div>
                  </div>
                );
              })
            : messages.map((m) => {
                if (m.role === "tool") {
                  const preview = m.content.length > 90 ? `${m.content.slice(0, 90).replace(/\s+/g, " ")}...` : m.content;
                  return (
                    <div key={m.id} className="flex w-full justify-start">
                      <details className="max-w-[85%] rounded-md border border-zinc-200 bg-zinc-50/70 px-3 py-1.5 text-xs text-zinc-500" open>
                        <summary className="cursor-pointer select-none font-mono text-[11px] text-zinc-500 hover:text-zinc-900">
                          Tool output ({m.content.length.toLocaleString()} chars) &middot; {preview}
                        </summary>
                        <pre className="mt-2 max-h-60 overflow-auto whitespace-pre-wrap break-words rounded border border-zinc-200 bg-white p-2 font-mono text-[11px] text-zinc-700">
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
                    <div
                      className={cn(
                        "max-w-[85%] rounded-lg px-3.5 py-2.5 text-[13.5px] leading-relaxed",
                        m.role === "user" && "bg-zinc-900 text-zinc-50",
                        m.role === "assistant" && hasContent && "border border-zinc-200 bg-zinc-50 text-zinc-900",
                        m.role === "assistant" && !hasContent && "p-0"
                      )}
                    >
                      {hasContent && (
                        <Markdown
                          text={m.content}
                          invert={m.role === "user"}
                          activeArtifactHtml={activeArtifactHtml}
                          onOpenArtifact={m.role === "assistant" ? onToggleArtifact : undefined}
                        />
                      )}
                      {hasToolCalls && (
                        <div className={cn("space-y-1", hasContent && "mt-2")}>
                          {m.tool_calls!.map((tc) => (
                            <details
                              key={tc.id}
                              className="rounded-md border border-zinc-200 bg-zinc-50/70 px-2.5 py-1 text-xs text-zinc-500"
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
                  </div>
                );
              })}

          {showPending && pendingMsg && (
            <div className="flex w-full justify-end">
              <div className="max-w-[80%] rounded-lg bg-zinc-900 px-3.5 py-2.5 text-[13.5px] leading-relaxed text-zinc-50 opacity-90">
                <Markdown text={pendingMsg.text} invert />
              </div>
            </div>
          )}

          {thinkingLabel && (
            <div className="flex justify-start">
              <div className="inline-flex items-center gap-2.5 rounded-lg border border-zinc-200 bg-zinc-50 px-3.5 py-2.5 text-xs text-zinc-600">
                <span className="flex items-center gap-1">
                  <span className="thinking-dot" />
                  <span className="thinking-dot" />
                  <span className="thinking-dot" />
                </span>
                <span>{thinkingLabel}</span>
              </div>
            </div>
          )}

          {!isLoading && messages.length === 0 && !showPending && !thinkingLabel && (
            <div className="py-20 text-center">
              <div className="mx-auto mb-3 flex h-10 w-10 items-center justify-center rounded-md border border-zinc-200 bg-zinc-50 font-mono text-xs font-semibold uppercase text-zinc-700">
                {bot.name.slice(0, 2)}
              </div>
              <div className="text-sm font-medium text-zinc-900">{bot.name}</div>
              <div className="mt-1 text-xs text-zinc-500">Send a message to start a durable thread.</div>
            </div>
          )}
          <div ref={bottomRef} />
        </div>
      </div>

      <div className="shrink-0 border-t border-zinc-200 bg-white px-6 py-3">
        <div className="mx-auto max-w-3xl">
          {sendErr && <div className="mb-1.5 text-xs font-medium text-red-600">{sendErr}</div>}
          <form
            onSubmit={handleSubmit}
            className="flex items-end gap-2 rounded-lg border border-zinc-200 bg-white p-1.5 shadow-2xs focus-within:border-zinc-400"
          >
            <textarea
              ref={textareaRef}
              rows={1}
              className="max-h-40 min-h-[36px] flex-1 resize-none bg-transparent px-2.5 py-2 text-sm leading-5 text-zinc-950 placeholder:text-zinc-400 focus:outline-none disabled:opacity-50"
              placeholder={`Message ${bot.name}... (Shift+Enter for newline)`}
              value={prompt}
              onChange={(e) => {
                setPrompt(e.target.value);
                resizeComposer(e.target);
              }}
              onKeyDown={handleKeyDown}
            />
            <Button type="submit" size="icon" disabled={!prompt.trim() || sendRun.isPending} aria-label="Send">
              <ArrowUp className="h-4 w-4" />
            </Button>
          </form>
        </div>
      </div>
    </>
  );
}
