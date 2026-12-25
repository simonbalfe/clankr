import { useCallback, useEffect, useRef, useState } from "react";
import { CornerDownLeft, Globe, RefreshCw, X } from "lucide-react";
import { api } from "../api/client";
import { ResizableRightPane } from "./resizable-pane";
import { Button } from "./ui/button";
import { Input } from "./ui/input";

type BrowserFrame = {
  image_base64: string;
  url: string;
  title: string;
  width: number;
  height: number;
};

export function BrowserPane({
  botId,
  onClose,
}: {
  botId: string;
  onClose: () => void;
}) {
  const [frame, setFrame] = useState<BrowserFrame | null>(null);
  const [urlInput, setUrlInput] = useState("");
  const [typeInput, setTypeInput] = useState("");
  const [live, setLive] = useState(true);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [ripple, setRipple] = useState<{ x: number; y: number } | null>(null);
  const viewportRef = useRef<HTMLDivElement | null>(null);
  const imgRef = useRef<HTMLImageElement | null>(null);
  const vpRef = useRef<{ w: number; h: number }>({ w: 800, h: 900 });
  const busyRef = useRef(false);

  const measureViewport = useCallback(() => {
    const el = viewportRef.current;
    if (!el) return vpRef.current;
    const rect = el.getBoundingClientRect();
    const w = Math.max(360, Math.round(rect.width));
    const h = Math.max(360, Math.round(rect.height));
    vpRef.current = { w, h };
    return { w, h };
  }, []);

  const fetchFrame = useCallback(async () => {
    if (busyRef.current) return;
    busyRef.current = true;
    const { w, h } = measureViewport();
    try {
      const next = await api<BrowserFrame>(`/api/bots/${botId}/browser/frame?w=${w}&h=${h}`);
      setFrame(next);
      setUrlInput((prev) => (prev ? prev : next.url || ""));
      setErr("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not load browser frame");
    } finally {
      busyRef.current = false;
    }
  }, [botId, measureViewport]);

  useEffect(() => {
    const el = viewportRef.current;
    if (!el) return;
    const ro = new ResizeObserver(() => {
      measureViewport();
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [measureViewport]);

  useEffect(() => {
    setFrame(null);
    setUrlInput("");
    setErr("");
    void fetchFrame();
  }, [botId, fetchFrame]);

  useEffect(() => {
    if (!live) return;
    const id = window.setInterval(() => {
      void fetchFrame();
    }, 1800);
    return () => window.clearInterval(id);
  }, [live, fetchFrame]);

  async function handleNavigate(e: React.FormEvent) {
    e.preventDefault();
    const target = urlInput.trim();
    if (!target) return;
    const { w, h } = measureViewport();
    setBusy(true);
    busyRef.current = true;
    setErr("");
    try {
      const next = await api<BrowserFrame>(`/api/bots/${botId}/browser/navigate`, {
        method: "POST",
        body: JSON.stringify({ url: target, width: w, height: h }),
      });
      setFrame(next);
      setUrlInput(next.url || target);
    } catch (e2) {
      setErr(e2 instanceof Error ? e2.message : "Navigation failed");
    } finally {
      setBusy(false);
      busyRef.current = false;
    }
  }

  async function handleImageClick(e: React.MouseEvent<HTMLImageElement>) {
    const img = imgRef.current;
    if (!img || !frame) return;
    const rect = img.getBoundingClientRect();
    const { w, h } = measureViewport();
    const rx = (e.clientX - rect.left) / rect.width;
    const ry = (e.clientY - rect.top) / rect.height;
    const x = Math.round(rx * (frame.width || w));
    const y = Math.round(ry * (frame.height || h));
    setRipple({ x: rx * 100, y: ry * 100 });
    setTimeout(() => setRipple(null), 350);

    setBusy(true);
    busyRef.current = true;
    try {
      const next = await api<BrowserFrame>(`/api/bots/${botId}/browser/click`, {
        method: "POST",
        body: JSON.stringify({ x, y, width: w, height: h }),
      });
      setFrame(next);
      if (next.url) setUrlInput(next.url);
    } catch (e2) {
      setErr(e2 instanceof Error ? e2.message : "Click failed");
    } finally {
      setBusy(false);
      busyRef.current = false;
    }
  }

  async function handleWheel(e: React.WheelEvent<HTMLDivElement>) {
    if (busyRef.current) return;
    const { w, h } = measureViewport();
    busyRef.current = true;
    try {
      const next = await api<BrowserFrame>(`/api/bots/${botId}/browser/scroll`, {
        method: "POST",
        body: JSON.stringify({ delta_y: Math.round(e.deltaY), width: w, height: h }),
      });
      setFrame(next);
    } finally {
      busyRef.current = false;
    }
  }

  async function handleSendText(e: React.FormEvent) {
    e.preventDefault();
    if (!typeInput) return;
    const text = typeInput;
    setTypeInput("");
    const { w, h } = measureViewport();
    setBusy(true);
    busyRef.current = true;
    try {
      const next = await api<BrowserFrame>(`/api/bots/${botId}/browser/input`, {
        method: "POST",
        body: JSON.stringify({ text, key: "Enter", width: w, height: h }),
      });
      setFrame(next);
      if (next.url) setUrlInput(next.url);
    } catch (e2) {
      setErr(e2 instanceof Error ? e2.message : "Input failed");
    } finally {
      setBusy(false);
      busyRef.current = false;
    }
  }

  async function sendKey(key: string) {
    const { w, h } = measureViewport();
    setBusy(true);
    busyRef.current = true;
    try {
      const next = await api<BrowserFrame>(`/api/bots/${botId}/browser/input`, {
        method: "POST",
        body: JSON.stringify({ key, width: w, height: h }),
      });
      setFrame(next);
      if (next.url) setUrlInput(next.url);
    } finally {
      setBusy(false);
      busyRef.current = false;
    }
  }

  return (
    <ResizableRightPane
      storageKey="browser"
      defaultWidth={Math.max(480, Math.round(window.innerWidth * 0.45))}
      minWidth={340}
      className="bg-white"
    >
      <div className="flex h-14 shrink-0 items-center gap-1.5 border-b border-zinc-200 bg-white px-2.5">
        <Globe className="h-4 w-4 shrink-0 text-zinc-500" />
        <form onSubmit={handleNavigate} className="flex min-w-0 flex-1 items-center gap-1.5">
          <Input
            value={urlInput}
            onChange={(e) => setUrlInput(e.target.value)}
            placeholder="https://example.com"
            className="h-8 min-w-0 flex-1 font-mono text-xs"
          />
          <Button type="submit" size="sm" variant="outline" className="shrink-0" disabled={busy}>
            Go
          </Button>
        </form>
        <Button
          type="button"
          size="icon"
          variant={live ? "default" : "outline"}
          className="shrink-0"
          title={live ? "Pause live stream" : "Resume live stream"}
          onClick={() => setLive((v) => !v)}
        >
          <RefreshCw className={`h-3.5 w-3.5 ${busy ? "animate-spin" : ""}`} />
        </Button>
        <Button type="button" size="icon" variant="ghost" className="shrink-0" title="Close Browser" onClick={onClose}>
          <X className="h-4 w-4" />
        </Button>
      </div>

      <div
        ref={viewportRef}
        className="relative flex-1 overflow-hidden bg-white"
        onWheel={handleWheel}
      >
        {frame?.image_base64 ? (
          <>
            <img
              ref={imgRef}
              src={`data:image/png;base64,${frame.image_base64}`}
              alt={frame.title || "Remote browser"}
              onClick={handleImageClick}
              className="block h-full w-full cursor-pointer select-none object-cover object-top"
              draggable={false}
            />
            {ripple && (
              <span
                className="pointer-events-none absolute h-5 w-5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-blue-500 bg-blue-500/20"
                style={{ left: `${ripple.x}%`, top: `${ripple.y}%` }}
              />
            )}
          </>
        ) : (
          <div className="flex h-full w-full items-center justify-center p-6 text-center text-xs text-zinc-500">
            {err ? (
              <span className="text-red-600">{err}</span>
            ) : (
              <span>Starting headless Chromium in this bot&apos;s sandbox...</span>
            )}
          </div>
        )}
      </div>

      <form onSubmit={handleSendText} className="flex shrink-0 items-center gap-1.5 border-t border-zinc-200 bg-white p-2">
        <Input
          value={typeInput}
          onChange={(e) => setTypeInput(e.target.value)}
          placeholder="Type into focused element and press Enter..."
          className="h-8 min-w-0 flex-1 text-xs"
        />
        <Button type="submit" size="sm" variant="outline" className="shrink-0" disabled={busy}>
          <CornerDownLeft className="h-3.5 w-3.5" />
        </Button>
        <Button type="button" size="sm" variant="outline" className="shrink-0" disabled={busy} onClick={() => void sendKey("Tab")}>
          Tab
        </Button>
        <Button type="button" size="sm" variant="outline" className="shrink-0" disabled={busy} onClick={() => void sendKey("Backspace")}>
          Del
        </Button>
      </form>
    </ResizableRightPane>
  );
}
