import { useMemo, useState } from "react";
import { marked } from "marked";
import { useModels } from "../api/queries";
import { MODEL_SUGGESTIONS } from "../api/types";
import { cn } from "../lib/utils";
import { Input } from "./ui/input";
import { Select } from "./ui/select";

marked.setOptions({ breaks: true, gfm: true });

export function Markdown({ text, invert }: { text: string; invert?: boolean }) {
  const html = useMemo(() => marked.parse(text || "") as string, [text]);
  return <div className={cn("md", invert && "md-invert")} dangerouslySetInnerHTML={{ __html: html }} />;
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
