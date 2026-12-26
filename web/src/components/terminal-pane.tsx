import { useEffect, useMemo, useRef, useState } from "react";
import { CornerDownLeft, Terminal, X } from "lucide-react";
import { api } from "../api/client";
import { useThreadMessages } from "../api/queries";
import { ResizableRightPane } from "./resizable-pane";
import { Button } from "./ui/button";

type TermEntry = {
  id: string;
  cmd: string;
  stdout: string;
  stderr: string;
  exitCode?: number;
  running?: boolean;
};

export function TerminalPane({
  botId,
  threadId,
  onClose,
}: {
  botId: string;
  threadId: string;
  onClose: () => void;
}) {
  const { data } = useThreadMessages(botId, threadId);
  const [manual, setManual] = useState<TermEntry[]>([]);
  const [cmdInput, setCmdInput] = useState("");
  const [busy, setBusy] = useState(false);
  const bottomRef = useRef<HTMLDivElement | null>(null);

  const botEntries = useMemo(() => {
    const msgs = data?.messages ?? [];
    const resultsById = new Map<string, string>();
    for (const m of msgs) {
      if (m.role === "tool" && m.tool_call_id) {
        resultsById.set(m.tool_call_id, m.content);
      }
    }
    const out: TermEntry[] = [];
    for (const m of msgs) {
      for (const tc of m.tool_calls ?? []) {
        const name = tc.function.name;
        if (
          name !== "sandbox_exec" &&
          name !== "sandbox_clone_repo" &&
          name !== "sandbox_create_pr" &&
          name !== "sandbox_write_file"
        ) {
          continue;
        }
        let cmdLabel = name;
        try {
          const args = JSON.parse(tc.function.arguments || "{}") as Record<string, unknown>;
          if (name === "sandbox_exec" && typeof args.command === "string") {
            cmdLabel = args.command;
          } else if (name === "sandbox_clone_repo" && typeof args.repo === "string") {
            cmdLabel = `git clone ${args.repo}`;
          } else if (name === "sandbox_create_pr" && typeof args.branch === "string") {
            cmdLabel = `gh pr create --head ${args.branch} --title "${String(args.title ?? "")}"`;
          } else if (name === "sandbox_write_file" && typeof args.path === "string") {
            cmdLabel = `write ${args.path}`;
          }
        } catch {
        }
        const rawOut = resultsById.get(tc.id);
        let stdout = "";
        let stderr = "";
        let exitCode: number | undefined;
        if (rawOut !== undefined) {
          try {
            const parsed = JSON.parse(rawOut) as Record<string, unknown>;
            stdout = String(parsed.stdout ?? parsed.output ?? rawOut);
            stderr = String(parsed.stderr ?? "");
            if (typeof parsed.exit_code === "number") exitCode = parsed.exit_code;
          } catch {
            stdout = rawOut;
          }
        }
        out.push({
          id: tc.id,
          cmd: cmdLabel,
          stdout,
          stderr,
          exitCode,
          running: rawOut === undefined,
        });
      }
    }
    return out;
  }, [data?.messages]);

  const allEntries = useMemo(() => [...botEntries, ...manual], [botEntries, manual]);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "auto" });
  }, [allEntries.length]);

  async function handleRun(e: React.FormEvent) {
    e.preventDefault();
    const cmd = cmdInput.trim();
    if (!cmd || busy) return;
    setCmdInput("");
    setBusy(true);
    const entryId = `manual-${Date.now()}`;
    setManual((prev) => [...prev, { id: entryId, cmd, stdout: "", stderr: "", running: true }]);
    try {
      const res = await api<{ stdout: string; stderr: string; exit_code: number }>(
        `/api/bots/${botId}/sandbox/exec`,
        { method: "POST", body: JSON.stringify({ command: cmd }) }
      );
      setManual((prev) =>
        prev.map((it) =>
          it.id === entryId
            ? { ...it, stdout: res.stdout, stderr: res.stderr, exitCode: res.exit_code, running: false }
            : it
        )
      );
    } catch (err) {
      setManual((prev) =>
        prev.map((it) =>
          it.id === entryId
            ? { ...it, stderr: err instanceof Error ? err.message : "Command failed", exitCode: 1, running: false }
            : it
        )
      );
    } finally {
      setBusy(false);
    }
  }

  return (
    <ResizableRightPane
      storageKey="terminal"
      defaultWidth={480}
      minWidth={320}
      className="!bg-[#0c0c0e] !text-zinc-100"
    >
      <div className="flex h-11 shrink-0 items-center justify-between border-b border-zinc-800 bg-[#111114] px-3">
        <div className="flex items-center gap-2 text-xs font-medium text-zinc-200">
          <Terminal className="h-3.5 w-3.5 text-emerald-400" />
          <span className="font-mono">sandbox terminal</span>
        </div>
        <Button type="button" variant="ghost" size="icon" aria-label="Close terminal" onClick={onClose}>
          <X className="h-4 w-4 text-zinc-400" />
        </Button>
      </div>

      <div className="flex-1 overflow-y-auto bg-[#0c0c0e] p-3 font-mono text-[11.5px] leading-relaxed text-zinc-200 space-y-3">
        {allEntries.length === 0 && (
          <div className="py-10 text-center text-zinc-500">
            No sandbox commands yet. Run a command below or ask the bot to code.
          </div>
        )}
        {allEntries.map((entry) => (
          <div key={entry.id} className="space-y-1">
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0 break-all text-emerald-400">
                <span className="select-none text-zinc-500">$ </span>
                {entry.cmd}
              </div>
              {entry.running ? (
                <span className="shrink-0 text-[10px] text-amber-400">running</span>
              ) : entry.exitCode !== undefined && entry.exitCode !== 0 ? (
                <span className="shrink-0 rounded bg-red-500/20 px-1.5 text-[10px] text-red-400">
                  exit {entry.exitCode}
                </span>
              ) : null}
            </div>
            {entry.stdout && (
              <pre className="max-h-72 overflow-auto whitespace-pre-wrap break-words text-zinc-300">
                {entry.stdout}
              </pre>
            )}
            {entry.stderr && (
              <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-words text-red-400">
                {entry.stderr}
              </pre>
            )}
          </div>
        ))}
        <div ref={bottomRef} />
      </div>

      <form onSubmit={handleRun} className="flex shrink-0 items-center gap-1.5 border-t border-zinc-800 bg-[#111114] px-2.5 py-2">
        <span className="font-mono text-xs text-emerald-400 select-none">$</span>
        <input
          value={cmdInput}
          onChange={(e) => setCmdInput(e.target.value)}
          placeholder="Run command in this bot's microVM (e.g. git status)..."
          className="h-7 min-w-0 flex-1 border-0 !bg-transparent font-mono text-xs text-zinc-100 placeholder:text-zinc-500 focus:outline-none"
        />
        <Button type="submit" size="icon" variant="ghost" className="h-7 w-7" disabled={busy || !cmdInput.trim()}>
          <CornerDownLeft className="h-3.5 w-3.5 text-zinc-400" />
        </Button>
      </form>
    </ResizableRightPane>
  );
}
