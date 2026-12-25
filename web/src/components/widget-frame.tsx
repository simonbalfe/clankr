import { useEffect, useId, useMemo, useState } from "react";
import { Code2, Eye, Maximize2, Minimize2 } from "lucide-react";
import { Button } from "./ui/button";

function buildSrcDoc(widgetId: string, html: string): string {
  const safeId = JSON.stringify(widgetId);
  const bridge = `<style>
    *, *::before, *::after { box-sizing: border-box; }
    html, body {
      margin: 0;
      padding: 12px;
      background: #ffffff;
      color: #09090b;
      font-family: "Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
      font-size: 13.5px;
      line-height: 1.5;
    }
    button {
      font-family: inherit;
      cursor: pointer;
    }
  </style>
  <script>
    (function() {
      var id = ${safeId};
      window.clankr = {
        send: function(text) {
          parent.postMessage({ type: "clankr:send", id: id, text: String(text || "") }, "*");
        }
      };
      function reportHeight() {
        var h = Math.max(document.documentElement.scrollHeight, document.body ? document.body.scrollHeight : 0);
        parent.postMessage({ type: "clankr:resize", id: id, height: h }, "*");
      }
      window.addEventListener("load", reportHeight);
      if (typeof ResizeObserver !== "undefined") {
        new ResizeObserver(reportHeight).observe(document.documentElement);
      }
      setTimeout(reportHeight, 50);
      setTimeout(reportHeight, 250);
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

export function WidgetFrame({
  html,
  onSend,
}: {
  html: string;
  onSend?: (text: string) => void;
}) {
  const widgetId = useId();
  const [mode, setMode] = useState<"preview" | "code">("preview");
  const [expanded, setExpanded] = useState(false);
  const [height, setHeight] = useState(220);

  const srcDoc = useMemo(() => buildSrcDoc(widgetId, html), [widgetId, html]);

  useEffect(() => {
    const onMessage = (e: MessageEvent) => {
      const data = e.data;
      if (!data || typeof data !== "object" || data.id !== widgetId) return;
      if (data.type === "clankr:resize" && typeof data.height === "number") {
        setHeight(Math.max(80, Math.min(data.height + 4, 560)));
      } else if (data.type === "clankr:send" && typeof data.text === "string" && data.text.trim()) {
        onSend?.(data.text.trim());
      }
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [widgetId, onSend]);

  return (
    <div className="my-2 min-w-[360px] overflow-hidden rounded-md border border-zinc-200 bg-white text-zinc-900">
      <div className="flex items-center justify-between border-b border-zinc-200 bg-zinc-50 px-2.5 py-1">
        <span className="font-mono text-[11px] font-medium text-zinc-500">widget</span>
        <div className="flex items-center gap-1">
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
          {mode === "preview" && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label={expanded ? "Shrink widget" : "Expand widget"}
              onClick={() => setExpanded((v) => !v)}
            >
              {expanded ? <Minimize2 className="h-3.5 w-3.5" /> : <Maximize2 className="h-3.5 w-3.5" />}
            </Button>
          )}
        </div>
      </div>

      {mode === "preview" ? (
        <iframe
          title="Interactive widget"
          sandbox="allow-scripts"
          srcDoc={srcDoc}
          style={{ height: expanded ? 620 : height }}
          className="block w-full border-0 bg-white"
        />
      ) : (
        <pre className="m-0 max-h-80 overflow-auto bg-zinc-950 p-3 font-mono text-xs leading-relaxed text-zinc-100">
          {html}
        </pre>
      )}
    </div>
  );
}
