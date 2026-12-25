import { useCallback, useEffect, useRef, useState } from "react";
import { CornerDownLeft, Globe, RefreshCw, X } from "lucide-react";
import { api } from "../api/client";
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
  const imgRef = useRef<HTMLImageElement | null>(null);
  const busyRef = useRef(false);

  const fetchFrame = useCallback(async () => {
    if (busyRef.current) return;
    busyRef.current = true;
    try {
      const next = await api<BrowserFrame>(`/api/bots/${botId}/browser/frame`);
      setFrame(next);
      setUrlInput((prev) => (prev ? prev : next.url || ""));
      setErr("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not load browser frame");
    } finally {
      busyRef.current = false;
    }
  }, [botId]);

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
    setBusy(true);
    busyRef.current = true;
    setErr("");
    try {
      const next = await api<BrowserFrame>(`/api/bots/${botId}/browser/navigate`, {
        method: "POST",
        body: JSON.stringify({ url: target }),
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
    const rx = (e.clientX - rect.left) / rect.width;
    const ry = (e.clientY - rect.top) / rect.height;
    const x = Math.round(rx * (frame.width || 1280));
    const y = Math.round(ry * (frame.height || 800));
    setRipple({ x: rx * 100, y: ry * 100 });
    setTimeout(() => setRipple(null), 400);

    setBusy(true);
    busyRef.current = true;
    try {
      const next = await api<BrowserFrame>(`/api/bots/${botId}/browser/click`, {
        method: "POST",
        body: JSON.stringify({ x, y }),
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
    busyRef.current = true;
    try {
      const next = await api<BrowserFrame>(`/api/bots/${botId}/browser/scroll`, {
        method: "POST",
        body: JSON.stringify({ delta_y: Math.round(e.deltaY) }),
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
    setBusy(true);
    busyRef.current = true;
    try {
      const next = await api<BrowserFrame>(`/api/bots/${botId}/browser/input`, {
        method: "POST",
        body: JSON.stringify({ text, key: "Enter" }),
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
    setBusy(true);
    busyRef.current = true;
    try {
      const next = await api<BrowserFrame>(`/api/bots/${botId}/browser/input`, {
        method: "POST",
        body: JSON.stringify({ key }),
      });
      setFrame(next);
      if (next.url) setUrlInput(next.url);
    } finally {
      setBusy(false);
      busyRef.current = false;
    }
  }

  return (
    <aside className="flex w-[44%] min-w-[360px] max-w-[760px] shrink-0 flex-col overflow-hidden border-l border-zinc-200 bg-zinc-50">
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
        className="relative flex flex-1 items-center justify-center overflow-auto bg-zinc-900 p-3"
        onWheel={handleWheel}
      >
        {frame?.image_base64 ? (
          <div className="relative w-full overflow-hidden rounded-md border border-zinc-700 bg-white shadow-sm">
            <img
              ref={imgRef}
              src={`data:image/jpeg;base64,${frame.image_base64}`}
              alt={frame.title || "Remote browser"}
              onClick={handleImageClick}
              className="block w-full cursor-crosshair select-none"
              draggable={false}
            />
            {ripple && (
              <span
                className="pointer-events-none absolute h-5 w-5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-blue-500 bg-blue-500/20"
                style={{ left: `${ripple.x}%`, top: `${ripple.y}%` }}
              />
            )}
          </div>
        ) : (
          <div className="max-w-sm text-center text-xs text-zinc-400">
            {err ? (
              <span className="text-red-400">{err}</span>
            ) : (
              <span>Starting headless Chromium in this bot&apos;s sandbox...</span>
            )}
          </div>
        )}
      </div>

      <form onSubmit={handleSendText} className="flex items-center gap-1.5 border-t border-zinc-200 bg-white p-2.5">
        <Input
          value={typeInput}
          onChange={(e) => setTypeInput(e.target.value)}
          placeholder="Type into focused element and press Enter..."
          className="h-8 text-xs"
        />
        <Button type="submit" size="sm" variant="outline" disabled={busy}>
          <CornerDownLeft className="h-3.5 w-3.5" />
        </Button>
        <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => void sendKey("Tab")}>
          Tab
        </Button>
        <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => void sendKey("Backspace")}>
          Del
        </Button>
      </form>
    </aside>
  );
}
