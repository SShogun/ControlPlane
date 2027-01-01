import { LayoutGrid, List } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { Empty, ErrorNote, NeutralPill, NotebookStatus, PageHeader, Time, VisibilityPill, Waiting } from "../components/ui";
import type { Notebook } from "../lib/api";
import { personName } from "../lib/format";
import { useDebounced, useLoad, useTitle } from "../lib/hooks";

const statuses = [["", "Any status"], ["approved", "Live"], ["draft", "Draft"], ["submitted", "In review"], ["rejected", "Sent back"]];
const visibilities = [["", "Any audience"], ["public", "Everyone"], ["team", "A team"], ["private", "Only the owner"]];

/** The filters live in the address, so a filtered list can be shared and survives a reload. */
export function Runbooks() {
  const [params, setParams] = useSearchParams();
  const [query, setQuery] = useState(params.get("q") ?? "");
  const [table, setTable] = useState(false);
  const settled = useDebounced(query.trim());
  const { data, error } = useLoad<{ notebooks: Notebook[] }>(`/notebooks?${params}`);
  const teams = useLoad<{ teams: { id: number; name: string }[] }>("/teams").data?.teams ?? [];
  useTitle("Runbooks");

  function set(name: string, value: string) {
    setParams(
      (current) => {
        const next = new URLSearchParams(current);
        if (value) next.set(name, value);
        else next.delete(name);
        return next;
      },
      { replace: true },
    );
  }

  useEffect(() => {
    if (settled !== (params.get("q") ?? "")) set("q", settled);
  }, [settled]);

  const clear = () => {
    setQuery("");
    setParams({}, { replace: true });
  };
  const filters = [
    { name: "status", label: "Status", options: statuses },
    { name: "visibility", label: "Audience", options: visibilities },
    { name: "team_id", label: "Team", options: [["", "Any team"], ...teams.map((team) => [String(team.id), team.name])] },
  ];
  const tag = params.get("tag");

  return (
    <>
      <PageHeader title="Runbooks" />
      <div className="mb-6 flex flex-wrap items-center gap-2">
        <input type="search" aria-label="Search runbooks" placeholder="Search titles, text and tags" value={query} onChange={(event) => setQuery(event.target.value)} className="input sm:w-72" />
        {filters.map(({ name, label, options }) => (
          <select
            key={name}
            aria-label={label}
            value={params.get(name) ?? ""}
            onChange={(event) => set(name, event.target.value)}
            className={`min-h-9 rounded-full border bg-canvas px-3 ${params.get(name) ? "border-accent text-zinc-50" : "border-zinc-700 text-zinc-300"}`}
          >
            {options.map(([value, text]) => <option key={value} value={value}>{text}</option>)}
          </select>
        ))}
        {tag && <button type="button" onClick={() => set("tag", "")} className="min-h-9 rounded-full border border-accent px-3 text-zinc-50" aria-label={`Remove the tag filter ${tag}`}>#{tag} <span aria-hidden>×</span></button>}
        {params.size > 0 && <button type="button" onClick={clear} className="link px-2">Clear all</button>}
        <button type="button" aria-pressed={table} onClick={() => setTable(!table)} className="ml-auto inline-flex min-h-9 items-center gap-2 px-2 text-zinc-400 hover:text-zinc-100">
          {table ? <LayoutGrid size={16} aria-hidden /> : <List size={16} aria-hidden />}
          {table ? "Show cards" : "Show table"}
        </button>
      </div>

      {data && error && <ErrorNote error={error} />}
      {!data && <Waiting error={error} />}
      {data?.notebooks.length === 0 &&
        (params.size > 0 ? (
          <Empty title="No runbook matches"><button type="button" className="link" onClick={clear}>Clear the filters</button></Empty>
        ) : (
          <Empty title="No runbooks yet"><Link to="/notebooks/new" className="link">Write the first one</Link></Empty>
        ))}
      {data && data.notebooks.length > 0 && (table ? <Table notebooks={data.notebooks} /> : <Cards notebooks={data.notebooks} onTag={(name) => set("tag", name)} />)}
    </>
  );
}

function Cards({ notebooks, onTag }: { notebooks: Notebook[]; onTag: (name: string) => void }) {
  return (
    <ul className="grid gap-3 md:grid-cols-2">
      {notebooks.map((n) => (
        <li key={n.id} className="relative flex flex-col rounded-lg border border-line bg-card p-5 transition-colors hover:border-zinc-500">
          <div className="mb-3 flex items-start justify-between gap-3">
            <h2 className="min-w-0 text-base break-words">
              <Link to={`/notebooks/${n.id}`} className="after:absolute after:inset-0 after:rounded-lg">{n.title}</Link>
            </h2>
            <NotebookStatus notebook={n} />
          </div>
          <p className="mb-4 line-clamp-2 text-zinc-400">{n.content.replace(/[#*`>_]/g, "").replace(/\s+/g, " ")}</p>
          <div className="mt-auto flex flex-wrap items-center gap-x-3 gap-y-2 text-xs text-zinc-400">
            <VisibilityPill notebook={n} />
            {n.tags.map((tag) => <button key={tag.id} type="button" onClick={() => onTag(tag.name)} className="relative hover:text-zinc-100">#{tag.name}</button>)}
            <span className="ml-auto">{personName(n.ownerEmail)}, <Time at={n.updatedAt} /></span>
          </div>
        </li>
      ))}
    </ul>
  );
}

function Table({ notebooks }: { notebooks: Notebook[] }) {
  return (
    <div className="overflow-x-auto rounded-lg border border-line">
      <table className="w-full min-w-[48rem] text-left">
        <thead className="bg-card text-zinc-400">
          <tr>{["Runbook", "Status", "Audience", "Tags", "Owner", "Changed"].map((name) => <th key={name} scope="col" className="px-4 py-2.5 font-medium">{name}</th>)}</tr>
        </thead>
        <tbody className="divide-y divide-line">
          {notebooks.map((n) => (
            <tr key={n.id} className="hover:bg-card">
              <td className="px-4 py-3"><Link to={`/notebooks/${n.id}`} className="font-medium text-zinc-100 hover:underline">{n.title}</Link></td>
              <td className="px-4 py-3"><NotebookStatus notebook={n} /></td>
              <td className="px-4 py-3"><VisibilityPill notebook={n} /></td>
              <td className="px-4 py-3"><span className="flex flex-wrap gap-1">{n.tags.map((tag) => <NeutralPill key={tag.id}>{tag.name}</NeutralPill>)}</span></td>
              <td className="px-4 py-3">{personName(n.ownerEmail)}</td>
              <td className="px-4 py-3 text-zinc-400"><Time at={n.updatedAt} /></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
