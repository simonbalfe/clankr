import { useEffect, useId, useMemo, useState } from "react";
import { Code2, Eye, LayoutTemplate, X } from "lucide-react";
import { cn } from "../lib/utils";
import { ResizableRightPane } from "./resizable-pane";
import { Button } from "./ui/button";

export function extractWidgetTitle(html: string): string {
  const titleMatch = html.match(/<title[^>]*>([^<]+)<\/title>/i);
  if (titleMatch && titleMatch[1].trim()) return titleMatch[1].trim();
  const hMatch = html.match(/<h[12][^>]*>([^<]+)<\/h[12]>/i);
  if (hMatch && hMatch[1].trim()) return hMatch[1].trim();
  return "Interactive Artifact";
}

function buildSrcDoc(widgetId: string, html: string): string {
  const safeId = JSON.stringify(widgetId);
  const bridge = `<style>
    *, *::before, *::after { box-sizing: border-box; }
    html, body {
      margin: 0;
      padding: 16px;
      background: #ffffff;
      color: #09090b;
      font-family: "Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
      font-size: 13.5px;
      line-height: 1.5;
    }
    button { font-family: inherit; cursor: pointer; }
  </style>
  <script>
    (function() {
      var id = ${safeId};
      window.clankr = {
        send: function(text) {
          parent.postMessage({ type: "clankr:send", id: id, text: String(text || "") }, "*");
        }
      };
    })();
  </script>`;

  if (/<html[\s>]/i.test(html)) {
    if (/<head[\s>]/i.test(html)) {
      return html.replace(/<head([^>]*)>/i, `<head$1>${bridge}`);
    }
    return html.replace(/<html([^>]*)>/i, `<html$1><head>${bridge}</head>`);
  }
  return `<!DOCTYPE html><html><head><meta charset="utf-8" />${bridge}</head><body>${html}</body></html>`;
}

export function WidgetCard({
  html,
  active,
  onOpen,
}: {
  html: string;
  active?: boolean;
  onOpen?: (html: string, title: string) => void;
}) {
  const title = useMemo(() => extractWidgetTitle(html), [html]);
  return (
    <button
      type="button"
      onClick={() => onOpen?.(html, title)}
      className={cn(
        "my-1.5 flex w-full min-w-[260px] items-center justify-between gap-3 rounded-md border px-3 py-2.5 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-900 cursor-pointer",
        active
          ? "border-zinc-900 bg-zinc-900 text-white"
          : "border-zinc-200 bg-white text-zinc-900 hover:bg-zinc-50"
      )}
    >
      <div className="flex min-w-0 items-center gap-2.5">
        <div
          className={cn(
            "flex h-8 w-8 shrink-0 items-center justify-center rounded-md border",
            active ? "border-zinc-700 bg-zinc-800 text-white" : "border-zinc-200 bg-zinc-50 text-zinc-700"
          )}
        >
          <LayoutTemplate className="h-4 w-4" />
        </div>
        <div className="min-w-0">
          <div className="truncate text-xs font-semibold">{title}</div>
          <div className={cn("text-[11px]", active ? "text-zinc-300" : "text-zinc-500")}>
            {active ? "Open on side" : "Click to open artifact"}
          </div>
        </div>
      </div>
      <span
        className={cn(
          "shrink-0 rounded px-2 py-1 text-[11px] font-medium",
          active ? "bg-zinc-800 text-zinc-200" : "bg-zinc-100 text-zinc-700"
        )}
      >
        {active ? "Hide" : "Open"}
      </span>
    </button>
  );
}

export function ArtifactPane({
  title,
  html,
  onClose,
  onSend,
}: {
  title: string;
  html: string;
  onClose: () => void;
  onSend?: (text: string) => void;
}) {
  const widgetId = useId();
  const [mode, setMode] = useState<"preview" | "code">("preview");
  const srcDoc = useMemo(() => buildSrcDoc(widgetId, html), [widgetId, html]);

  useEffect(() => {
    const onMessage = (e: MessageEvent) => {
      const data = e.data;
      if (!data || typeof data !== "object" || data.id !== widgetId) return;
      if (data.type === "clankr:send" && typeof data.text === "string" && data.text.trim()) {
        onSend?.(data.text.trim());
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("message", onMessage);
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("message", onMessage);
      window.removeEventListener("keydown", onKey);
    };
  }, [widgetId, onSend, onClose]);

  return (
    <ResizableRightPane
      storageKey="artifact"
      defaultWidth={Math.max(440, Math.round(window.innerWidth * 0.44))}
      minWidth={340}
      className="bg-white"
    >
      <div className="flex h-14 shrink-0 items-center justify-between gap-2 border-b border-zinc-200 px-3">
        <div className="flex min-w-0 items-center gap-2">
          <div className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-zinc-200 bg-zinc-50 text-zinc-700">
            <LayoutTemplate className="h-3.5 w-3.5" />
          </div>
          <span className="truncate text-xs font-semibold text-zinc-900">{title}</span>
        </div>
        <div className="flex shrink-0 items-center gap-1">
          <Button
            type="button"
            variant={mode === "preview" ? "secondary" : "ghost"}
            size="sm"
            onClick={() => setMode("preview")}
          >
            <Eye className="h-3.5 w-3.5" />
            <span>Preview</span>
          </Button>
          <Button
            type="button"
            variant={mode === "code" ? "secondary" : "ghost"}
            size="sm"
            onClick={() => setMode("code")}
          >
            <Code2 className="h-3.5 w-3.5" />
            <span>Code</span>
          </Button>
          <Button type="button" variant="ghost" size="icon" aria-label="Close artifact" onClick={onClose}>
            <X className="h-4 w-4" />
          </Button>
        </div>
      </div>

      <div className="min-h-0 flex-1 overflow-hidden">
        {mode === "preview" ? (
          <iframe
            title={title}
            sandbox="allow-scripts"
            srcDoc={srcDoc}
            className="block h-full w-full border-0 bg-white"
          />
        ) : (
          <pre className="m-0 h-full overflow-auto bg-zinc-950 p-4 font-mono text-xs leading-relaxed text-zinc-100">
            {html}
          </pre>
        )}
      </div>
    </ResizableRightPane>
  );
}
