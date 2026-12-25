import { useEffect, useRef, useState } from "react";
import { cn } from "../lib/utils";

export function ResizableRightPane({
  storageKey,
  defaultWidth,
  minWidth = 280,
  maxWidthRatio = 0.72,
  className,
  children,
}: {
  storageKey: string;
  defaultWidth: number;
  minWidth?: number;
  maxWidthRatio?: number;
  className?: string;
  children: React.ReactNode;
}) {
  const [width, setWidth] = useState(() => {
    const raw = localStorage.getItem(`clankr-pane-${storageKey}`);
    const parsed = raw ? Number(raw) : NaN;
    return Number.isFinite(parsed) && parsed >= minWidth ? parsed : defaultWidth;
  });
  const [dragging, setDragging] = useState(false);
  const draggingRef = useRef(false);

  useEffect(() => {
    if (!dragging) return;
    const onMove = (e: MouseEvent) => {
      if (!draggingRef.current) return;
      const maxW = Math.max(minWidth, Math.floor(window.innerWidth * maxWidthRatio));
      const next = Math.max(minWidth, Math.min(maxW, window.innerWidth - e.clientX));
      setWidth(next);
      localStorage.setItem(`clankr-pane-${storageKey}`, String(next));
    };
    const onUp = () => {
      draggingRef.current = false;
      setDragging(false);
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
    return () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
  }, [dragging, minWidth, maxWidthRatio, storageKey]);

  function startDrag(e: React.MouseEvent) {
    e.preventDefault();
    draggingRef.current = true;
    setDragging(true);
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";
  }

  return (
    <aside
      style={{ width }}
      className={cn(
        "relative flex shrink-0 flex-col overflow-hidden border-l border-zinc-200",
        className
      )}
    >
      <div
        role="separator"
        aria-orientation="vertical"
        aria-label="Resize panel"
        onMouseDown={startDrag}
        className={cn(
          "absolute bottom-0 left-0 top-0 z-30 w-1.5 -translate-x-1/2 cursor-col-resize transition-colors",
          dragging ? "bg-zinc-500/60" : "hover:bg-zinc-400/50"
        )}
      />
      {dragging && <div className="fixed inset-0 z-20 cursor-col-resize" />}
      {children}
    </aside>
  );
}
