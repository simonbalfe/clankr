import { useMemo, useState } from "react";
import { Check, Copy } from "lucide-react";
import { marked } from "marked";
import { useModels } from "../api/queries";
import { MODEL_SUGGESTIONS } from "../api/types";
import { cn } from "../lib/utils";
import { Input } from "./ui/input";
import { Select } from "./ui/select";
import { WidgetCard } from "./widget-frame";

marked.setOptions({ breaks: true, gfm: true });

type Segment = { kind: "md"; text: string } | { kind: "widget"; html: string };

function splitWidgets(text: string): Segment[] {
  const trimmed = text.trim();
  if (/^(<!doctype\s+html|<html[\s>])/i.test(trimmed)) {
    return [{ kind: "widget", html: trimmed }];
  }
  const re = /```(widget|html)\r?\n([\s\S]*?)```/gi;
  const out: Segment[] = [];
  let last = 0;
  let match: RegExpExecArray | null;
  while ((match = re.exec(text)) !== null) {
    const lang = match[1].toLowerCase();
    const body = match[2].trim();
    const looksLikeWidget =
      lang === "widget" ||
      (/<(div|section|form|table|svg|canvas|button|style|script|!doctype|html)\b/i.test(body) && body.length > 40);
    if (!looksLikeWidget) continue;
    if (match.index > last) {
      out.push({ kind: "md", text: text.slice(last, match.index) });
    }
    out.push({ kind: "widget", html: body });
    last = match.index + match[0].length;
  }
  if (last < text.length) {
    out.push({ kind: "md", text: text.slice(last) });
  }
  return out;
}

function tryPrettyJSON(text: string): string | null {
  const t = text.trim();
  if (!((t.startsWith("{") && t.endsWith("}")) || (t.startsWith("[") && t.endsWith("]")))) {
    return null;
  }
  try {
    return JSON.stringify(JSON.parse(t), null, 2);
  } catch {
    return null;
  }
}

function JSONBlock({ formatted }: { formatted: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="overflow-hidden rounded-xl border border-zinc-200 bg-zinc-50/80">
      <div className="flex items-center justify-between border-b border-zinc-200/80 px-3 py-1.5">
        <span className="font-mono text-[10px] font-semibold uppercase tracking-wider text-zinc-500">JSON</span>
        <button
          type="button"
          onClick={() => {
            void navigator.clipboard.writeText(formatted);
            setCopied(true);
            setTimeout(() => setCopied(false), 1200);
          }}
          className="inline-flex items-center gap-1 text-[11px] text-zinc-500 hover:text-zinc-900 cursor-pointer"
        >
          {copied ? <Check className="h-3 w-3 text-emerald-500" /> : <Copy className="h-3 w-3" />}
          <span>{copied ? "Copied" : "Copy"}</span>
        </button>
      </div>
      <pre className="max-h-96 overflow-auto px-3.5 py-2.5 font-mono text-[12px] leading-[1.6] text-zinc-800">
        {formatted}
      </pre>
    </div>
  );
}

export function Markdown({
  text,
  invert,
  activeArtifactHtml,
  onOpenArtifact,
}: {
  text: string;
  invert?: boolean;
  activeArtifactHtml?: string;
  onOpenArtifact?: (html: string, title: string) => void;
}) {
  const prettyJSON = useMemo(() => (!invert ? tryPrettyJSON(text || "") : null), [text, invert]);
  const segments = useMemo(() => splitWidgets(text || ""), [text]);
  const hasWidgets = segments.some((s) => s.kind === "widget");

  if (prettyJSON) {
    return <JSONBlock formatted={prettyJSON} />;
  }

  if (!hasWidgets) {
    const html = marked.parse(text || "") as string;
    return <div className={cn("md", invert && "md-invert")} dangerouslySetInnerHTML={{ __html: html }} />;
  }

  return (
    <div className="space-y-2">
      {segments.map((seg, idx) =>
        seg.kind === "widget" ? (
          <WidgetCard
            key={idx}
            html={seg.html}
            active={activeArtifactHtml === seg.html}
            onOpen={onOpenArtifact}
          />
        ) : (
          <div
            key={idx}
            className={cn("md", invert && "md-invert")}
            dangerouslySetInnerHTML={{ __html: marked.parse(seg.text) as string }}
          />
        )
      )}
    </div>
  );
}

export function BotMark({ name, active }: { name: string; active?: boolean }) {
  return (
    <div
      className={cn(
        "flex h-8 w-8 shrink-0 items-center justify-center rounded-md border font-mono text-[11px] font-semibold uppercase tracking-tight transition-colors",
        active ? "border-zinc-900 bg-zinc-900 text-white" : "border-zinc-200 bg-white text-zinc-700"
      )}
    >
      {name.slice(0, 2)}
    </div>
  );
}

export function SectionLabel({ children, right }: { children: React.ReactNode; right?: React.ReactNode }) {
  return (
    <div className="mb-2 mt-4 flex items-center justify-between first:mt-0">
      <span className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">{children}</span>
      {right}
    </div>
  );
}

export function ModelPicker({
  provider,
  value,
  onChange,
  searchable,
}: {
  provider: string;
  value: string;
  onChange: (model: string) => void;
  searchable?: boolean;
}) {
  const [filter, setFilter] = useState("");
  const { data: catalog } = useModels(provider);

  const options = useMemo(() => {
    const base = catalog && catalog.length > 0
      ? catalog
      : (MODEL_SUGGESTIONS[provider] ?? []).map((id) => ({ id, name: id }));
    const q = filter.trim().toLowerCase();
    return q ? base.filter((m) => m.id.toLowerCase().includes(q) || m.name.toLowerCase().includes(q)) : base;
  }, [catalog, provider, filter]);

  const hasCurrent = options.some((m) => m.id === value);

  return (
    <>
      {searchable && (
        <Input
          placeholder={`Filter ${(catalog ?? []).length || ""} models...`}
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
      )}
      <Select value={value} onChange={(e) => onChange(e.target.value)}>
        {!hasCurrent && value && <option value={value}>{value}</option>}
        {options.map((m) => (
          <option key={m.id} value={m.id}>
            {searchable && m.name !== m.id ? `${m.id} — ${m.name}` : m.id}
          </option>
        ))}
      </Select>
    </>
  );
}
