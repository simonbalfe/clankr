import { useEffect, useMemo, useRef, useState } from "react";
import { Check, Copy, CornerDownLeft, RefreshCw, Trash2 } from "lucide-react";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import { api } from "../api/client";
import { useThreadMessages } from "../api/queries";

type TermEntry = {
  id: string;
  cmd: string;
  stdout: string;
  stderr: string;
  exitCode?: number;
  running?: boolean;
};

type AnsiSpan = { text: string; className: string };

const ANSI_COLORS: Record<number, string> = {
  30: "text-zinc-500",
  31: "text-rose-400",
  32: "text-emerald-400",
  33: "text-amber-300",
  34: "text-sky-400",
  35: "text-violet-400",
  36: "text-cyan-300",
  37: "text-zinc-200",
  90: "text-zinc-500",
  91: "text-rose-300",
  92: "text-emerald-300",
  93: "text-amber-200",
  94: "text-sky-300",
  95: "text-violet-300",
  96: "text-cyan-200",
  97: "text-white",
};

function parseAnsi(input: string): AnsiSpan[] {
  const re = /\x1b\[([0-9;]*)m/g;
  const spans: AnsiSpan[] = [];
  let lastIndex = 0;
  let color = "";
  let bold = false;
  let match: RegExpExecArray | null;
  while ((match = re.exec(input)) !== null) {
    if (match.index > lastIndex) {
      spans.push({
        text: input.slice(lastIndex, match.index),
        className: `${color} ${bold ? "font-semibold" : ""}`.trim(),
      });
    }
    const codes = (match[1] || "0").split(";").map(Number);
    for (const c of codes) {
      if (c === 0) {
        color = "";
        bold = false;
      } else if (c === 1) {
        bold = true;
      } else if (ANSI_COLORS[c]) {
        color = ANSI_COLORS[c];
      }
    }
    lastIndex = re.lastIndex;
  }
  if (lastIndex < input.length) {
    spans.push({
      text: input.slice(lastIndex),
      className: `${color} ${bold ? "font-semibold" : ""}`.trim(),
    });
  }
  return spans;
}

function AnsiOutput({ text, fallbackClass }: { text: string; fallbackClass?: string }) {
  const lines = text.split("\n");
  const isDiff = lines.some((l) => l.startsWith("diff --git ") || l.startsWith("@@ "));
  return (
    <pre className={`max-h-80 overflow-auto whitespace-pre-wrap break-words leading-[1.6] ${fallbackClass || "text-[#c9d1d9]"}`}>
      {lines.map((line, i) => {
        if (isDiff) {
          let cls = "";
          if (line.startsWith("+") && !line.startsWith("+++")) cls = "bg-emerald-500/10 text-emerald-300";
          else if (line.startsWith("-") && !line.startsWith("---")) cls = "bg-rose-500/10 text-rose-300";
          else if (line.startsWith("@@")) cls = "text-cyan-300";
          else if (line.startsWith("diff --git")) cls = "font-semibold text-zinc-100";
          return (
            <div key={i} className={cls}>
              {line || " "}
            </div>
          );
        }
        const spans = parseAnsi(line);
        return (
          <div key={i}>
            {spans.length === 0
              ? " "
              : spans.map((sp, j) => (
                  <span key={j} className={sp.className || undefined}>
                    {sp.text}
                  </span>
                ))}
          </div>
        );
      })}
    </pre>
  );
}

function LivePTYView({ botId, cmd, nonce }: { botId: string; cmd: "shell" | "agy" | "claude" | "pi"; nonce: number }) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [status, setStatus] = useState<"connecting" | "connected" | "closed">("connecting");

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    setStatus("connecting");

    const term = new Terminal({
      cursorBlink: true,
      cursorStyle: "bar",
      fontSize: 12.5,
      lineHeight: 1.45,
      fontFamily: '"JetBrains Mono", "SF Mono", Menlo, Monaco, Consolas, monospace',
      theme: {
        background: "#0f1117",
        foreground: "#e6edf3",
        cursor: "#38bdf8",
        selectionBackground: "#264f78",
        black: "#161b22",
        red: "#f87171",
        green: "#34d399",
        yellow: "#fbbf24",
        blue: "#60a5fa",
        magenta: "#c084fc",
        cyan: "#22d3ee",
        white: "#e6edf3",
        brightBlack: "#6e7681",
        brightRed: "#fca5a5",
        brightGreen: "#6ee7b7",
        brightYellow: "#fde68a",
        brightBlue: "#93c5fd",
        brightMagenta: "#d8b4fe",
        brightCyan: "#67e8f9",
        brightWhite: "#ffffff",
      },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(el);
    fit.fit();
    term.focus();

    const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
    const wsUrl = `${proto}//${window.location.host}/api/bots/${botId}/pty?cmd=${cmd}&cols=${term.cols}&rows=${term.rows}`;
    const ws = new WebSocket(wsUrl);
    ws.binaryType = "arraybuffer";

    ws.onopen = () => {
      setStatus("connected");
      ws.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
    };
    ws.onmessage = (ev) => {
      if (ev.data instanceof ArrayBuffer) {
        term.write(new Uint8Array(ev.data));
      } else if (typeof ev.data === "string") {
        term.write(ev.data);
      }
    };
    ws.onclose = () => {
      setStatus("closed");
      term.write("\r\n\x1b[90m[PTY disconnected]\x1b[0m\r\n");
    };
    ws.onerror = () => {
      setStatus("closed");
    };

    const dataSub = term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(data);
      }
    });

    const ro = new ResizeObserver(() => {
      fit.fit();
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
      }
    });
    ro.observe(el);

    return () => {
      ro.disconnect();
      dataSub.dispose();
      ws.close();
      term.dispose();
    };
  }, [botId, cmd, nonce]);

  return (
    <div className="relative flex min-h-0 flex-1 flex-col bg-[#0f1117]">
      <div ref={containerRef} className="min-h-0 flex-1 px-2.5 py-2" />
      <div className="pointer-events-none absolute right-3 top-2 flex items-center gap-1.5 rounded bg-[#13161f]/90 px-2 py-0.5 font-mono text-[10px] text-[#7d8590]">
        <span
          className={`h-1.5 w-1.5 rounded-full ${
            status === "connected" ? "bg-emerald-400" : status === "connecting" ? "bg-amber-400 animate-pulse" : "bg-rose-400"
          }`}
        />
        <span>{status === "connected" ? `tmux:${cmd}` : status}</span>
      </div>
    </div>
  );
}

export function TerminalPane({
  botId,
  threadId,
}: {
  botId: string;
  threadId: string;
}) {
  const { data } = useThreadMessages(botId, threadId);
  const [termMode, setTermMode] = useState<"log" | "pty">("log");
  const [ptyCmd, setPtyCmd] = useState<"shell" | "agy" | "claude" | "pi">("shell");
  const [ptyNonce, setPtyNonce] = useState(0);
  const [manual, setManual] = useState<TermEntry[]>([]);
  const [clearedAt, setClearedAt] = useState(0);
  const [cmdInput, setCmdInput] = useState("");
  const [busy, setBusy] = useState(false);
  const [copiedId, setCopiedId] = useState("");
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
    return out.slice(clearedAt);
  }, [data?.messages, clearedAt]);

  const allEntries = useMemo(() => [...botEntries, ...manual], [botEntries, manual]);

  useEffect(() => {
    if (termMode === "log") {
      bottomRef.current?.scrollIntoView({ behavior: "auto" });
    }
  }, [allEntries.length, termMode]);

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

  function copyCmd(id: string, text: string) {
    void navigator.clipboard.writeText(text);
    setCopiedId(id);
    setTimeout(() => setCopiedId(""), 1200);
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden bg-[#0f1117] text-[#e6edf3]">
      <div className="flex h-9 shrink-0 items-center justify-between border-b border-[#1e222d] bg-[#13161f] px-4">
        <div className="flex items-center gap-3">
          <div className="flex items-center gap-2">
            <span className="h-2 w-2 rounded-full bg-emerald-400/90" />
            <span className="font-mono text-[11px] font-medium tracking-tight text-[#9aa5b1]">
              sbx &middot; /root
            </span>
          </div>
          <div className="flex items-center rounded-md border border-[#1e222d] bg-[#0f1117] p-0.5 text-[11px]">
            <button
              type="button"
              onClick={() => setTermMode("log")}
              className={`rounded px-2 py-0.5 transition-colors cursor-pointer ${
                termMode === "log" ? "bg-[#1e222d] text-[#e6edf3]" : "text-[#7d8590] hover:text-[#c9d1d9]"
              }`}
            >
              Log
            </button>
            <button
              type="button"
              onClick={() => setTermMode("pty")}
              className={`rounded px-2 py-0.5 transition-colors cursor-pointer ${
                termMode === "pty" ? "bg-[#1e222d] text-[#e6edf3]" : "text-[#7d8590] hover:text-[#c9d1d9]"
              }`}
            >
              Live PTY (tmux)
            </button>
          </div>
          {termMode === "pty" && (
            <div className="flex items-center gap-1 text-[11px]">
              {(["shell", "agy", "claude", "pi"] as const).map((m) => (
                <button
                  key={m}
                  type="button"
                  onClick={() => setPtyCmd(m)}
                  className={`rounded px-2 py-0.5 font-mono transition-colors cursor-pointer ${
                    ptyCmd === m
                      ? "bg-cyan-500/15 text-cyan-300"
                      : "text-[#7d8590] hover:bg-[#1e222d] hover:text-[#e6edf3]"
                  }`}
                >
                  {m}
                </button>
              ))}
            </div>
          )}
        </div>
        {termMode === "log" ? (
          <button
            type="button"
            title="Clear terminal view"
            onClick={() => {
              setClearedAt((prev) => prev + botEntries.length);
              setManual([]);
            }}
            className="flex h-6 items-center gap-1 rounded px-2 text-[11px] text-[#7d8590] hover:bg-[#1e222d] hover:text-[#e6edf3] cursor-pointer"
          >
            <Trash2 className="h-3 w-3" />
            <span>Clear</span>
          </button>
        ) : (
          <button
            type="button"
            title="Reconnect PTY"
            onClick={() => setPtyNonce((n) => n + 1)}
            className="flex h-6 items-center gap-1 rounded px-2 text-[11px] text-[#7d8590] hover:bg-[#1e222d] hover:text-[#e6edf3] cursor-pointer"
          >
            <RefreshCw className="h-3 w-3" />
            <span>Reconnect</span>
          </button>
        )}
      </div>

      {termMode === "pty" ? (
        <LivePTYView botId={botId} cmd={ptyCmd} nonce={ptyNonce} />
      ) : (
        <>
          <div
            className="flex-1 overflow-y-auto bg-[#0f1117] px-4 py-3.5 text-[12px] leading-[1.6] text-[#c9d1d9] space-y-4"
            style={{
              fontFamily: '"JetBrains Mono", "SF Mono", Menlo, Monaco, Consolas, monospace',
              fontVariantLigatures: "contextual",
            }}
          >
            {allEntries.length === 0 && (
              <div className="py-12 text-center text-[11.5px] text-[#6e7681]">
                MicroVM shell ready. Type a command below or switch to Live PTY (tmux).
              </div>
            )}
            {allEntries.map((entry) => (
              <div key={entry.id} className="group space-y-1.5">
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0 break-all text-[#e6edf3]">
                    <span className="mr-1.5 select-none text-cyan-400">❯</span>
                    <span>{entry.cmd}</span>
                  </div>
                  <div className="flex shrink-0 items-center gap-1.5">
                    {entry.running && (
                      <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-amber-400" />
                    )}
                    {!entry.running && entry.exitCode !== undefined && entry.exitCode !== 0 && (
                      <span className="rounded bg-rose-500/15 px-1.5 py-0.5 text-[10px] text-rose-300">
                        {entry.exitCode}
                      </span>
                    )}
                    <button
                      type="button"
                      title="Copy command"
                      onClick={() => copyCmd(entry.id, entry.cmd)}
                      className="opacity-0 transition-opacity group-hover:opacity-100 text-[#6e7681] hover:text-[#e6edf3] cursor-pointer"
                    >
                      {copiedId === entry.id ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
                    </button>
                  </div>
                </div>
                {entry.stdout && <AnsiOutput text={entry.stdout} />}
                {entry.stderr && <AnsiOutput text={entry.stderr} fallbackClass="text-rose-300" />}
              </div>
            ))}
            <div ref={bottomRef} />
          </div>

          <form
            onSubmit={handleRun}
            className="flex shrink-0 items-center gap-2 border-t border-[#1e222d] bg-[#13161f] px-3.5 py-2.5"
            style={{ fontFamily: '"JetBrains Mono", "SF Mono", Menlo, Monaco, Consolas, monospace' }}
          >
            <span className="select-none text-xs text-cyan-400">❯</span>
            <input
              value={cmdInput}
              onChange={(e) => setCmdInput(e.target.value)}
              placeholder="git status"
              className="h-6 min-w-0 flex-1 border-0 !bg-transparent text-[12px] text-[#e6edf3] placeholder:text-[#484f58] focus:outline-none"
            />
            <button
              type="submit"
              disabled={busy || !cmdInput.trim()}
              className="flex h-6 w-6 items-center justify-center rounded text-[#7d8590] hover:bg-[#1e222d] hover:text-[#e6edf3] disabled:opacity-30 cursor-pointer"
            >
              <CornerDownLeft className="h-3.5 w-3.5" />
            </button>
          </form>
        </>
      )}
    </div>
  );
}