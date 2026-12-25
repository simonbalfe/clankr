import { useEffect, useState } from "react";
import { GitBranch, X } from "lucide-react";
import { useNamespaceRepos, useRepoNamespaces } from "../api/queries";
import { Input } from "./ui/input";
import { Select } from "./ui/select";

export function RepoPicker({
  value,
  onChange,
}: {
  value: string;
  onChange: (repo: string) => void;
}) {
  const initialNs = value.includes("/") ? value.split("/")[0] : "";
  const [ns, setNs] = useState(initialNs);
  const [filter, setFilter] = useState("");
  const { data: namespaces = [], isLoading: nsLoading } = useRepoNamespaces(true);
  const activeNs = ns || (namespaces.find((n) => n.namespace === "playground")?.namespace ?? namespaces[0]?.namespace ?? "");
  const { data: repos = [], isLoading: reposLoading } = useNamespaceRepos(activeNs);

  useEffect(() => {
    if (value.includes("/")) {
      setNs(value.split("/")[0]);
    }
  }, [value]);

  const filtered = filter.trim()
    ? repos.filter((r) => r.name.toLowerCase().includes(filter.trim().toLowerCase()))
    : repos;

  return (
    <div className="space-y-1.5 rounded-md border border-zinc-200 bg-zinc-50/70 p-2">
      <div className="flex items-center justify-between gap-2">
        <span className="flex items-center gap-1 text-[11px] font-medium text-zinc-600">
          <GitBranch className="h-3 w-3" />
          Repository
        </span>
        {value && (
          <button
            type="button"
            onClick={() => onChange("")}
            className="inline-flex items-center gap-0.5 text-[11px] text-zinc-500 hover:text-zinc-900"
          >
            <X className="h-3 w-3" />
            Clear
          </button>
        )}
      </div>

      <Select
        value={activeNs}
        onChange={(e) => {
          setNs(e.target.value);
          setFilter("");
        }}
        disabled={nsLoading || namespaces.length === 0}
      >
        {namespaces.length === 0 && <option value="">{nsLoading ? "Loading namespaces..." : "No namespaces"}</option>}
        {namespaces.map((n) => (
          <option key={n.namespace} value={n.namespace}>
            {n.namespace} ({n.repo_count})
          </option>
        ))}
      </Select>

      {repos.length > 8 && (
        <Input
          placeholder="Filter repos..."
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          className="h-7 text-xs bg-white"
        />
      )}

      <Select
        value={value}
        onChange={(e) => onChange(e.target.value)}
        disabled={reposLoading}
      >
        <option value="">{reposLoading ? "Loading repos..." : "No repository attached"}</option>
        {value && !filtered.some((r) => `${activeNs}/${r.name}` === value) && (
          <option value={value}>{value}</option>
        )}
        {filtered.map((r) => {
          const full = `${activeNs}/${r.name}`;
          return (
            <option key={full} value={full}>
              {r.name}
            </option>
          );
        })}
      </Select>
    </div>
  );
}
