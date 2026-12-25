import { useEffect, useRef, useState } from "react";
import { useNavigate } from "@tanstack/react-router";
import { ArrowUp, Hash, Plus, Trash2, X } from "lucide-react";
import {
  useAddRoomMember,
  useBots,
  useDeleteRoom,
  usePostRoomMessage,
  useRemoveRoomMember,
  useRoomMessages,
} from "../api/queries";
import type { Room } from "../api/types";
import { cn } from "../lib/utils";
import { BotMark, Markdown } from "./shared";
import { Button } from "./ui/button";
import { Select } from "./ui/select";
import { ArtifactPane } from "./widget-frame";

export function RoomView({ room }: { room: Room }) {
  const navigate = useNavigate();
  const { data: bots = [] } = useBots();
  const { data: messages = [], isLoading } = useRoomMessages(room.id);
  const postMsg = usePostRoomMessage(room.id);
  const addMember = useAddRoomMember(room.id);
  const removeMember = useRemoveRoomMember(room.id);
  const deleteRoom = useDeleteRoom();

  const [prompt, setPrompt] = useState("");
  const [addingBotId, setAddingBotId] = useState("");
  const [artifact, setArtifact] = useState<{ html: string; title: string } | null>(null);
  const bottomRef = useRef<HTMLDivElement | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);

  useEffect(() => {
    setArtifact(null);
  }, [room.id]);

  const members = bots.filter((b) => room.member_ids.includes(b.id));
  const nonMembers = bots.filter((b) => !room.member_ids.includes(b.id));

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "auto" });
  }, [messages.length]);

  function resizeComposer(el: HTMLTextAreaElement | null) {
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 160)}px`;
  }

  async function submitPrompt() {
    const text = prompt.trim();
    if (!text || postMsg.isPending) return;
    setPrompt("");
    if (textareaRef.current) textareaRef.current.style.height = "auto";
    await postMsg.mutateAsync(text);
  }

  function handleKeyDown(e: React.KeyboardEvent<HTMLTextAreaElement>) {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      submitPrompt();
    }
  }

  return (
    <>
    <main className="flex min-w-0 flex-1 flex-col bg-white">
      <header className="flex h-14 shrink-0 items-center justify-between gap-3 border-b border-zinc-200 px-4">
        <div className="flex min-w-0 items-center gap-2.5">
          <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-zinc-900 text-white">
            <Hash className="h-4 w-4" />
          </div>
          <div className="min-w-0">
            <div className="truncate text-sm font-semibold text-zinc-950">{room.name}</div>
            <div className="truncate text-[11px] text-zinc-500">
              {members.length} {members.length === 1 ? "bot" : "bots"} &middot; @mention a bot or message everyone
            </div>
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          {nonMembers.length > 0 && (
            <div className="flex items-center gap-1">
              <Select
                className="w-36"
                value={addingBotId}
                onChange={(e) => setAddingBotId(e.target.value)}
              >
                <option value="">Add bot...</option>
                {nonMembers.map((b) => (
                  <option key={b.id} value={b.id}>{b.name}</option>
                ))}
              </Select>
              <Button
                type="button"
                variant="outline"
                size="icon"
                disabled={!addingBotId}
                aria-label="Add bot to group"
                onClick={async () => {
                  if (!addingBotId) return;
                  await addMember.mutateAsync(addingBotId);
                  setAddingBotId("");
                }}
              >
                <Plus className="h-4 w-4" />
              </Button>
            </div>
          )}
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={`Delete group ${room.name}`}
            onClick={async () => {
              await deleteRoom.mutateAsync(room.id);
              navigate({ to: "/" });
            }}
          >
            <Trash2 className="h-4 w-4 text-zinc-500" />
          </Button>
        </div>
      </header>

      <div className="flex flex-wrap items-center gap-1.5 border-b border-zinc-200 bg-zinc-50/70 px-4 py-2">
        <span className="text-[11px] font-medium uppercase tracking-wider text-zinc-500 mr-1">Members:</span>
        {members.map((m) => (
          <span
            key={m.id}
            className="inline-flex items-center gap-1.5 rounded-md border border-zinc-200 bg-white pl-2 pr-1 py-0.5 text-xs text-zinc-800"
          >
            <span className="font-mono text-[11px] font-semibold">@{m.name}</span>
            <button
              type="button"
              aria-label={`Remove ${m.name}`}
              onClick={() => removeMember.mutate(m.id)}
              className="flex h-5 w-5 items-center justify-center rounded hover:bg-zinc-100 text-zinc-400 hover:text-zinc-900 cursor-pointer"
            >
              <X className="h-3 w-3" />
            </button>
          </span>
        ))}
        {members.length === 0 && (
          <span className="text-xs text-zinc-400">No bots yet — add one from the top right.</span>
        )}
      </div>

      <div className="flex-1 overflow-y-auto px-6 py-6">
        <div className="mx-auto flex max-w-3xl flex-col gap-3">
          {messages.map((m) => {
            const isUser = m.sender_kind === "user";
            return (
              <div key={m.id} className={cn("flex w-full gap-2.5", isUser ? "justify-end" : "justify-start")}>
                {!isUser && <BotMark name={m.sender_name} />}
                <div className={cn("max-w-[78%]", isUser ? "items-end" : "items-start")}>
                  {!isUser && (
                    <div className="mb-1 text-[11px] font-semibold text-zinc-600">{m.sender_name}</div>
                  )}
                  <div
                    className={cn(
                      "rounded-lg px-3.5 py-2.5 text-[13.5px] leading-relaxed",
                      isUser ? "bg-zinc-900 text-zinc-50" : "border border-zinc-200 bg-zinc-50 text-zinc-900"
                    )}
                  >
                    <Markdown
                      text={m.content}
                      invert={isUser}
                      activeArtifactHtml={artifact?.html}
                      onOpenArtifact={
                        !isUser
                          ? (html, title) =>
                              setArtifact((prev) => (prev?.html === html ? null : { html, title }))
                          : undefined
                      }
                    />
                  </div>
                </div>
              </div>
            );
          })}

          {!isLoading && messages.length === 0 && (
            <div className="py-20 text-center">
              <div className="mx-auto mb-3 flex h-10 w-10 items-center justify-center rounded-md border border-zinc-200 bg-zinc-50 text-zinc-700">
                <Hash className="h-4 w-4" />
              </div>
              <div className="text-sm font-medium text-zinc-900">#{room.name}</div>
              <div className="mt-1 text-xs text-zinc-500">
                Send a message to talk to all bots here, or use @name to address one.
              </div>
            </div>
          )}
          <div ref={bottomRef} />
        </div>
      </div>

      <div className="shrink-0 border-t border-zinc-200 bg-white px-6 py-3">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            submitPrompt();
          }}
          className="mx-auto flex max-w-3xl items-end gap-2 rounded-lg border border-zinc-200 bg-white p-1.5 shadow-2xs focus-within:border-zinc-400"
        >
          <textarea
            ref={textareaRef}
            rows={1}
            className="max-h-40 min-h-[36px] flex-1 resize-none bg-transparent px-2.5 py-2 text-sm leading-5 text-zinc-950 placeholder:text-zinc-400 focus:outline-none disabled:opacity-50"
            placeholder={`Message #${room.name}... (@bot or everyone)`}
            value={prompt}
            onChange={(e) => {
              setPrompt(e.target.value);
              resizeComposer(e.target);
            }}
            onKeyDown={handleKeyDown}
            disabled={members.length === 0}
          />
          <Button type="submit" size="icon" disabled={!prompt.trim() || members.length === 0 || postMsg.isPending} aria-label="Send">
            <ArrowUp className="h-4 w-4" />
          </Button>
        </form>
      </div>
    </main>
    {artifact && (
      <ArtifactPane
        title={artifact.title}
        html={artifact.html}
        onClose={() => setArtifact(null)}
        onSend={(txt) => void postMsg.mutateAsync(txt)}
      />
    )}
    </>
  );
}
