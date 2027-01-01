import { BookOpen, Plus, type LucideIcon } from "lucide-react";
import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { useNavigate } from "react-router-dom";
import type { Notebook } from "../lib/api";
import { useDebounced, useLoad } from "../lib/hooks";
import type { Page } from "./Shell";
import { ErrorNote } from "./ui";

interface Entry {
  to: string;
  label: string;
  note: string;
  icon: LucideIcon;
}

export function CommandPalette({ pages, onClose }: { pages: Page[]; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const navigate = useNavigate();
  const search = useDebounced(query.trim(), 200);
  const { data, error } = useLoad<{ notebooks: Notebook[] }>(`/notebooks?q=${encodeURIComponent(search)}`);

  useEffect(() => dialog.current?.showModal(), []);

  const destinations = [...pages, { to: "/notebooks/new", label: "New runbook", icon: Plus }];
  const entries: Entry[] = [
    ...(data?.notebooks ?? []).slice(0, 8).map((n) => ({ to: `/notebooks/${n.id}`, label: n.title, note: n.teamName || "Runbook", icon: BookOpen })),
    ...destinations.filter((page) => page.label.toLowerCase().includes(query.trim().toLowerCase())).map((page) => ({ ...page, note: "Page" })),
  ];
  const selected = Math.min(active, entries.length - 1);

  function open(entry?: Entry) {
    if (!entry) return;
    onClose();
    navigate(entry.to);
  }

  function onKeyDown(event: KeyboardEvent) {
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (step && entries.length > 0) {
      event.preventDefault();
      const next = (selected + step + entries.length) % entries.length;
      setActive(next);
      document.getElementById(`palette-${next}`)?.scrollIntoView({ block: "nearest" });
    }
    if (event.key === "Enter") {
      event.preventDefault();
      open(entries[selected]);
    }
  }

  return (
    <dialog
      ref={dialog}
      aria-label="Find a runbook or page"
      onClose={onClose}
      onClick={(event) => event.target === dialog.current && onClose()}
      className="mt-[12vh] w-[min(36rem,calc(100vw-2rem))] overflow-hidden rounded-lg border border-zinc-700 bg-card p-0"
    >
      <input
        autoFocus
        role="combobox"
        aria-expanded="true"
        aria-controls="palette-list"
        aria-activedescendant={selected >= 0 ? `palette-${selected}` : undefined}
        aria-label="Search"
        placeholder="Find a runbook or page"
        value={query}
        onChange={(event) => {
          setQuery(event.target.value);
          setActive(0);
        }}
        onKeyDown={onKeyDown}
        className="w-full border-b border-line bg-transparent px-4 py-3.5 text-base text-zinc-100 outline-none placeholder:text-zinc-500"
      />
      <ErrorNote error={error} />
      <ul id="palette-list" role="listbox" aria-label="Results" className="max-h-80 overflow-y-auto p-2">
        {entries.map(({ to, label, note, icon: Icon }, i) => (
          <li
            key={to}
            id={`palette-${i}`}
            role="option"
            aria-selected={i === selected}
            onMouseMove={() => setActive(i)}
            onClick={() => open(entries[i])}
            className="flex cursor-pointer items-center gap-3 rounded-md px-3 py-2.5 aria-selected:bg-raised aria-selected:text-zinc-50"
          >
            <Icon size={16} aria-hidden className="shrink-0 text-zinc-500" />
            <span className="truncate">{label}</span>
            <span className="ml-auto shrink-0 text-xs text-zinc-500">{note}</span>
          </li>
        ))}
      </ul>
      {entries.length === 0 && <p className="px-4 pb-6 text-center text-zinc-400">Nothing matches "{query}".</p>}
    </dialog>
  );
}
