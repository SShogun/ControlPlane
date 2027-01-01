import type { Revision } from "../lib/api";

const dotStyles = {
  approved: "border-emerald-400",
  draft: "border-amber-400",
  submitted: "border-sky-400",
  rejected: "border-rose-400",
};

const statusWords = { approved: "approved", draft: "draft", submitted: "in review", rejected: "sent back" };

interface Props {
  revisions: Revision[];
  liveId: number;
  selectedId: number;
  onSelect: (id: number) => void;
}

/** Every version on one line, oldest first. The live one is filled. */
export function VersionTrack({ revisions, liveId, selectedId, onSelect }: Props) {
  return (
    <ol aria-label="Versions" className="flex overflow-x-auto pb-2">
      {revisions.toSorted((a, b) => a.versionNumber - b.versionNumber).map((revision, i) => {
        const live = revision.id === liveId;
        return (
          <li key={revision.id} className="relative shrink-0">
            {i > 0 && <span aria-hidden className="absolute top-[15px] right-1/2 h-px w-full bg-zinc-700" />}
            <button
              type="button"
              aria-pressed={revision.id === selectedId}
              onClick={() => onSelect(revision.id)}
              className="group relative flex w-24 flex-col items-center gap-1.5 rounded-md px-2 py-2 hover:bg-raised aria-pressed:text-zinc-50"
            >
              <span aria-hidden className="grid h-4 place-items-center">
                <span
                  className={`size-3.5 rounded-full border-2 ring-canvas group-aria-pressed:outline-2 group-aria-pressed:outline-offset-3 group-aria-pressed:outline-zinc-300 ${dotStyles[revision.status]} ${live ? "bg-emerald-400" : "bg-canvas"}`}
                />
              </span>
              <span className="font-medium">Version {revision.versionNumber}</span>
              <span className="text-xs text-zinc-400">{live ? "live" : statusWords[revision.status]}</span>
            </button>
          </li>
        );
      })}
    </ol>
  );
}
