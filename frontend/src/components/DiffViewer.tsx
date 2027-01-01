import { diffLines } from "diff";
import { useMemo, useState } from "react";
import { Choice } from "./ui";

interface Line {
  number: number;
  text: string;
}

/** One row of the side-by-side view. Changed rows have a side missing or two different texts. */
interface Row {
  before?: Line;
  after?: Line;
  changed: boolean;
}

function buildRows(before: string, after: string): Row[] {
  const rows: Row[] = [];
  let left = 1;
  let right = 1;
  let removed: Line[] = [];
  const endWithNewline = (text: string) => (text && !text.endsWith("\n") ? text + "\n" : text);

  const flush = (added: Line[] = []) => {
    for (let i = 0; i < Math.max(removed.length, added.length); i++) {
      rows.push({ before: removed[i], after: added[i], changed: true });
    }
    removed = [];
  };

  for (const part of diffLines(endWithNewline(before), endWithNewline(after))) {
    const lines = part.value.replace(/\n$/, "").split("\n");
    if (part.removed) {
      flush();
      removed = lines.map((text) => ({ number: left++, text }));
    } else if (part.added) {
      flush(lines.map((text) => ({ number: right++, text })));
    } else {
      flush();
      for (const text of lines) rows.push({ before: { number: left++, text }, after: { number: right++, text }, changed: false });
    }
  }
  flush();
  return rows;
}

const removedStyle = "bg-rose-950/60 text-rose-200";
const addedStyle = "bg-emerald-950/60 text-emerald-200";

function Cells({ line, mark, style }: { line?: Line; mark: string; style: string }) {
  return (
    <>
      <td className={`w-10 px-2 text-right align-top text-zinc-500 select-none ${line ? style : "bg-raised/40"}`}>{line?.number}</td>
      <td className={`px-2 break-words whitespace-pre-wrap ${line ? style : "bg-raised/40"}`}>
        {line && mark !== " " && <span className="sr-only">{mark === "+" ? "Added: " : "Removed: "}</span>}
        {line && <span aria-hidden className="mr-2 select-none">{mark}</span>}
        {line?.text}
      </td>
    </>
  );
}

function SplitRows({ rows }: { rows: Row[] }) {
  return rows.map((row, i) => (
    <tr key={i}>
      <Cells line={row.before} mark={row.changed ? "-" : " "} style={row.changed ? removedStyle : ""} />
      <Cells line={row.after} mark={row.changed ? "+" : " "} style={row.changed ? addedStyle : ""} />
    </tr>
  ));
}

function UnifiedRows({ rows }: { rows: Row[] }) {
  const lines: { line: Line; mark: string; style: string }[] = [];
  let added: typeof lines = [];
  for (const row of rows) {
    if (!row.changed) {
      lines.push(...added, { line: row.after!, mark: " ", style: "" });
      added = [];
      continue;
    }
    if (row.before) lines.push({ line: row.before, mark: "-", style: removedStyle });
    if (row.after) added.push({ line: row.after, mark: "+", style: addedStyle });
  }
  return [...lines, ...added].map((cells, i) => <tr key={i}><Cells {...cells} /></tr>);
}

export interface Version {
  label: string;
  title: string;
  body: string;
  tags: string[];
}

export function DiffViewer({ before, after }: { before: Version; after: Version }) {
  const [view, setView] = useState<"split" | "unified">(() => (window.innerWidth < 900 ? "unified" : "split"));
  const rows = useMemo(() => buildRows(before.body, after.body), [before.body, after.body]);
  const removed = rows.filter((row) => row.changed && row.before).length;
  const added = rows.filter((row) => row.changed && row.after).length;

  return (
    <section aria-label={`Changes from ${before.label} to ${after.label}`}>
      <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
        <p>
          {before.label} to {after.label}: <span className="text-emerald-300">{added} added</span>, <span className="text-rose-300">{removed} removed</span>
        </p>
        <Choice label="Diff layout" value={view} onChange={setView} options={[{ value: "split", label: "Side by side" }, { value: "unified", label: "Unified" }]} />
      </div>
      {before.title !== after.title && (
        <p className="mb-3">
          Title changed from <del className="rounded bg-rose-950/60 px-1 text-rose-200">{before.title}</del> to{" "}
          <ins className="rounded bg-emerald-950/60 px-1 text-emerald-200 no-underline">{after.title}</ins>
        </p>
      )}
      {before.tags.join() !== after.tags.join() && (
        <p className="mb-3">
          Tags changed from <del className="rounded bg-rose-950/60 px-1 text-rose-200">{before.tags.join(", ") || "none"}</del> to{" "}
          <ins className="rounded bg-emerald-950/60 px-1 text-emerald-200 no-underline">{after.tags.join(", ") || "none"}</ins>
        </p>
      )}
      {added + removed === 0 ? (
        <p className="rounded-md border border-line p-4 text-zinc-400">The text is the same in both versions.</p>
      ) : (
        <div className="overflow-x-auto rounded-md border border-line bg-canvas">
          <table className={`w-full table-fixed font-mono text-xs leading-6 ${view === "split" ? "min-w-[44rem]" : ""}`}>
            <colgroup>
              <col className="w-10" />
              <col />
              {view === "split" && <col className="w-10" />}
              {view === "split" && <col />}
            </colgroup>
            <tbody>{view === "split" ? <SplitRows rows={rows} /> : <UnifiedRows rows={rows} />}</tbody>
          </table>
        </div>
      )}
    </section>
  );
}
