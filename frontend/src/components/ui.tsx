import { useEffect, useId, useRef, type ButtonHTMLAttributes, type ReactNode } from "react";
import { Link } from "react-router-dom";
import type { ApiError, Notebook, RevisionStatus, Role } from "../lib/api";
import { fullTime, personName, timeAgo } from "../lib/format";

const buttonStyles = {
  primary: "bg-accent text-black font-semibold hover:bg-orange-400",
  plain: "border border-zinc-700 text-zinc-100 hover:bg-raised",
  danger: "border border-rose-800 text-rose-300 hover:bg-rose-950",
};

export const buttonClass = (kind: keyof typeof buttonStyles = "plain") =>
  `inline-flex min-h-9 items-center justify-center gap-2 rounded-md px-3.5 py-1.5 whitespace-nowrap transition-colors ${buttonStyles[kind]}`;

export function Button({ kind = "plain", className = "", ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { kind?: keyof typeof buttonStyles }) {
  return <button type="button" className={`${buttonClass(kind)} ${className}`} {...rest} />;
}

export function LinkButton({ to, kind, children }: { to: string; kind?: keyof typeof buttonStyles; children: ReactNode }) {
  return <Link to={to} className={buttonClass(kind)}>{children}</Link>;
}

const statusStyles: Record<RevisionStatus | "live", [string, string]> = {
  live: ["Live", "bg-emerald-950 text-emerald-300"],
  approved: ["Approved", "bg-emerald-950 text-emerald-300"],
  draft: ["Draft", "bg-amber-950 text-amber-300"],
  submitted: ["In review", "bg-sky-950 text-sky-300"],
  rejected: ["Sent back", "bg-rose-950 text-rose-300"],
};

function Pill({ style, children }: { style: string; children: ReactNode }) {
  return <span className={`inline-block rounded px-2 py-0.5 text-xs font-medium whitespace-nowrap ${style}`}>{children}</span>;
}

export function StatusPill({ status }: { status: RevisionStatus | "live" }) {
  const [label, style] = statusStyles[status];
  return <Pill style={style}>{label}</Pill>;
}

/** What readers get now, and what is being worked on next to it. */
export function NotebookStatus({ notebook }: { notebook: Notebook }) {
  const next = notebook.latestStatus;
  return (
    <span className="flex flex-wrap gap-1.5">
      {notebook.isPublished && <StatusPill status="live" />}
      {next && next !== "approved" && <StatusPill status={next} />}
    </span>
  );
}

export function NeutralPill({ children }: { children: ReactNode }) {
  return <Pill style="bg-raised text-zinc-300">{children}</Pill>;
}

export function VisibilityPill({ notebook }: { notebook: Pick<Notebook, "visibility" | "teamName"> }) {
  const label = { public: "Everyone", team: notebook.teamName || "Team", private: "Only the owner" }[notebook.visibility];
  return <NeutralPill>{label}</NeutralPill>;
}

export const roleNames: Record<Role, string> = { member: "Member", reviewer: "Reviewer", admin: "Admin" };

export function Time({ at }: { at: string }) {
  return <time dateTime={at} title={fullTime(at)} className="whitespace-nowrap">{timeAgo(at)}</time>;
}

export function PageHeader({ title, intro, actions }: { title: string; intro?: ReactNode; actions?: ReactNode }) {
  return (
    <header className="mb-8 flex flex-wrap items-start justify-between gap-4">
      <div className="min-w-0">
        <h1 className="text-2xl tracking-tight break-words">{title}</h1>
        {intro && <div className="mt-1.5 max-w-[70ch] text-zinc-400">{intro}</div>}
      </div>
      {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
    </header>
  );
}

export function Panel({ className = "", children }: { className?: string; children: ReactNode }) {
  return <div className={`rounded-lg border border-line bg-card ${className}`}>{children}</div>;
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="rounded-lg border border-dashed border-zinc-700 px-6 py-12 text-center">
      <p className="font-medium text-zinc-100">{title}</p>
      {children && <div className="mt-2 text-zinc-400">{children}</div>}
    </div>
  );
}

export function ErrorNote({ error }: { error?: ApiError }) {
  if (!error) return null;
  return <p role="alert" className="rounded-md border border-rose-900 bg-rose-950/50 px-3 py-2 text-rose-200">{error.message}</p>;
}

/** Something one person told another, with who said it. */
export function Quote({ from, children }: { from: string; children: string }) {
  return (
    <blockquote className="border-l-2 border-zinc-600 pl-3">
      <p className="break-words whitespace-pre-line text-zinc-200">{children}</p>
      <footer className="mt-1 text-xs text-zinc-400">{personName(from)}</footer>
    </blockquote>
  );
}

/** Stands in for a page until its data is there. */
export function Waiting({ error }: { error?: ApiError }) {
  if (!error) return <p role="status" className="py-12 text-center text-zinc-500">Loading</p>;
  if (error.status === 404) {
    return <Empty title="Nothing here that you can see">It may have been deleted, or it belongs to a team you are not in. <Link to="/notebooks" className="link">Browse runbooks</Link></Empty>;
  }
  return <ErrorNote error={error} />;
}

interface FieldProps {
  label: string;
  hint?: string;
  error?: string;
  children: (props: { id: string; "aria-invalid": boolean; "aria-describedby"?: string }) => ReactNode;
}

export function Field({ label, hint, error, children }: FieldProps) {
  const id = useId();
  const note = error ?? hint;
  return (
    <div>
      <label htmlFor={id} className="mb-1.5 block font-medium text-zinc-200">{label}</label>
      {children({ id, "aria-invalid": Boolean(error), "aria-describedby": note ? `${id}-note` : undefined })}
      {note && <p id={`${id}-note`} className={`mt-1.5 text-xs ${error ? "text-rose-300" : "text-zinc-500"}`}>{note}</p>}
    </div>
  );
}

/** A modal window. The browser keeps the focus inside and closes it on Escape. */
export function Dialog({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  useEffect(() => ref.current?.showModal(), []);
  return (
    <dialog ref={ref} aria-labelledby={titleId} onClose={onClose} className="w-[min(30rem,calc(100vw-2rem))] rounded-lg border border-zinc-700 bg-card p-6">
      <h2 id={titleId} className="mb-4 text-lg">{title}</h2>
      {children}
    </dialog>
  );
}

interface Tab<T extends string> {
  value: T;
  label: string;
}

/** A small row of choices where exactly one is on. */
export function Choice<T extends string>({ label, options, value, onChange }: { label: string; options: Tab<T>[]; value: T; onChange: (value: T) => void }) {
  return (
    <div role="group" aria-label={label} className="inline-flex max-w-full overflow-x-auto rounded-md border border-zinc-700 p-0.5">
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          aria-pressed={option.value === value}
          onClick={() => onChange(option.value)}
          className="rounded px-3 py-1 whitespace-nowrap text-zinc-400 hover:text-zinc-100 aria-pressed:bg-zinc-700 aria-pressed:text-zinc-50"
        >
          {option.label}
        </button>
      ))}
    </div>
  );
}
