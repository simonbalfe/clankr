import { useEffect, useState } from "react";
import { RefreshCw } from "lucide-react";
import { useTraces, useTraceSpans } from "../api/queries";
import type { OTelSpan } from "../api/types";
import { cn } from "../lib/utils";
import { SectionLabel } from "./shared";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";

function opBadgeVariant(operation: string): "default" | "secondary" | "outline" | "warning" {
  if (operation === "invoke_agent") return "default";
  if (operation === "chat") return "outline";
  if (operation === "execute_tool") return "warning";
  return "secondary";
}

function spanDepth(sp: OTelSpan, spans: OTelSpan[]): number {
  let depth = 0;
  let cur = sp.parent_span_id;
  while (cur && depth < 6) {
    const parent = spans.find((x) => x.span_id === cur);
    if (!parent) break;
    depth++;
    cur = parent.parent_span_id;
  }
  return depth;
}

function formatMs(ms: number): string {
  if (ms >= 1000) return `${(ms / 1000).toFixed(1)}s`;
  return `${ms}ms`;
}

function formatTokens(n: number): string {
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return `${n}`;
}

export function TracesView() {
  const { data: traces = [], refetch } = useTraces(true);
  const [selectedTraceId, setSelectedTraceId] = useState("");
  const activeTraceId = selectedTraceId || traces[0]?.trace_id || "";

  const { data: spans = [] } = useTraceSpans(activeTraceId);
  const [selectedSpanId, setSelectedSpanId] = useState("");

  useEffect(() => {
    setSelectedSpanId("");
  }, [activeTraceId]);

  const activeSpan = spans.find((x) => x.span_id === selectedSpanId) ?? spans[0] ?? null;

  return (
    <div className="grid min-h-0 flex-1 grid-cols-[minmax(200px,240px)_minmax(0,1fr)_minmax(240px,300px)] divide-x divide-zinc-200 overflow-hidden">
      <div className="overflow-y-auto bg-zinc-50/40 p-3">
        <SectionLabel
          right={
            <Button type="button" variant="outline" size="sm" onClick={() => refetch()}>
              <RefreshCw className="h-3 w-3" />
              <span>Refresh</span>
            </Button>
          }
        >
          OTel Traces ({traces.length})
        </SectionLabel>
        <div className="space-y-1">
          {traces.map((tr) => (
            <button
              type="button"
              key={tr.trace_id}
              onClick={() => setSelectedTraceId(tr.trace_id)}
              className={cn(
                "flex w-full flex-col rounded-md border px-2.5 py-2 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-900 cursor-pointer",
                tr.trace_id === activeTraceId
                  ? "border-zinc-900 bg-zinc-900 text-white"
                  : "border-zinc-200 bg-white text-zinc-900 hover:bg-zinc-50"
              )}
            >
              <div className="truncate text-xs font-semibold">{tr.agent_name || tr.root_name}</div>
              <div
                className={cn(
                  "mt-0.5 truncate font-mono text-[11px]",
                  tr.trace_id === activeTraceId ? "text-zinc-300" : "text-zinc-500"
                )}
              >
                {tr.span_count} {tr.span_count === 1 ? "span" : "spans"} &middot; {formatMs(tr.latency_ms)} &middot; {formatTokens(tr.input_tokens + tr.output_tokens)} tok
              </div>
            </button>
          ))}
          {traces.length === 0 && (
            <div className="py-10 text-center text-xs text-zinc-500">
              Send a message to capture OTel gen_ai.* traces.
            </div>
          )}
        </div>
      </div>

      <div className="overflow-y-auto p-3">
        <SectionLabel
          right={
            activeTraceId ? (
              <span className="font-mono text-[11px] text-zinc-400">{activeTraceId.slice(0, 11)}</span>
            ) : null
          }
        >
          Trace Waterfall
        </SectionLabel>
        <div className="space-y-1">
          {spans.map((sp) => (
            <button
              type="button"
              key={sp.span_id}
              onClick={() => setSelectedSpanId(sp.span_id)}
              style={{ paddingLeft: 10 + spanDepth(sp, spans) * 16 }}
              className={cn(
                "flex min-h-[38px] w-full items-center justify-between gap-2 rounded-md border pr-2.5 text-left text-xs transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-900 cursor-pointer",
                sp.span_id === activeSpan?.span_id
                  ? "border-zinc-900 bg-zinc-100 text-zinc-950"
                  : "border-zinc-200 bg-white text-zinc-800 hover:bg-zinc-50"
              )}
            >
              <div className="flex min-w-0 items-center gap-2">
                <Badge variant={opBadgeVariant(sp.operation)}>{sp.operation}</Badge>
                <span className="truncate font-medium">{sp.name}</span>
              </div>
              <Badge variant={sp.status === "ok" ? "success" : "destructive"}>{formatMs(sp.latency_ms)}</Badge>
            </button>
          ))}
        </div>
      </div>

      <div className="overflow-y-auto bg-zinc-50/40 p-3">
        {!activeSpan ? (
          <div className="py-10 text-center text-xs text-zinc-500">Select a span to inspect attributes.</div>
        ) : (
          <div className="space-y-3">
            <SectionLabel>Span Details</SectionLabel>
            <div className="space-y-1 rounded-md border border-zinc-200 bg-white p-3 text-xs">
              <div className="font-semibold text-zinc-900">{activeSpan.operation} / {activeSpan.name}</div>
              <div className="font-mono text-[11px] text-zinc-500">Trace: {activeSpan.trace_id}</div>
              <div className="font-mono text-[11px] text-zinc-600">
                {activeSpan.latency_ms}ms &middot; {activeSpan.input_tokens} in / {activeSpan.output_tokens} out
              </div>
              {activeSpan.error && <div className="pt-1 text-red-600">{activeSpan.error}</div>}
            </div>

            <SectionLabel>OTel gen_ai.* Attributes</SectionLabel>
            <pre className="max-h-56 overflow-auto rounded-md border border-zinc-200 bg-zinc-950 p-2.5 font-mono text-[11px] leading-relaxed text-zinc-100">
              {JSON.stringify(activeSpan.attributes, null, 2)}
            </pre>

            {activeSpan.input_json && (
              <>
                <SectionLabel>Input</SectionLabel>
                <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-words rounded-md border border-zinc-200 bg-white p-2.5 font-mono text-[11px] leading-relaxed text-zinc-800">
                  {activeSpan.input_json}
                </pre>
              </>
            )}
            {activeSpan.output_json && (
              <>
                <SectionLabel>Output</SectionLabel>
                <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-words rounded-md border border-zinc-200 bg-white p-2.5 font-mono text-[11px] leading-relaxed text-zinc-800">
                  {activeSpan.output_json}
                </pre>
              </>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
