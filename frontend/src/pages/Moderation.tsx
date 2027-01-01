import { useState } from "react";
import { Link } from "react-router-dom";
import { NoteDialog } from "../components/NoteDialog";
import { Button, Choice, Empty, ErrorNote, NeutralPill, PageHeader, Panel, Time, Waiting } from "../components/ui";
import { api, type Flag } from "../lib/api";
import { personName } from "../lib/format";
import { useLoad, useTitle } from "../lib/hooks";
import { useSession } from "../lib/session";

type Filter = "open" | "resolved" | "all";

export function Moderation() {
  const { refreshCounts } = useSession();
  const [filter, setFilter] = useState<Filter>("open");
  const [resolving, setResolving] = useState<Flag>();
  const { data, error, reload } = useLoad<{ flags: Flag[] }>(`/moderation/flags?status=${filter}`);
  useTitle("Moderation");

  async function resolve(flag: Flag, resolutionNote: string) {
    await api.post(`/moderation/flags/${flag.id}/resolve`, { resolutionNote });
    reload();
    refreshCounts();
  }

  return (
    <>
      <PageHeader title="Moderation" intro="Problems that readers reported in runbooks you look after." />
      <div className="mb-6">
        <Choice label="Flags shown" value={filter} onChange={setFilter} options={[{ value: "open", label: "Open" }, { value: "resolved", label: "Resolved" }, { value: "all", label: "All" }]} />
      </div>
      {data && <ErrorNote error={error} />}
      {!data && <Waiting error={error} />}
      {data?.flags.length === 0 && <Empty title={filter === "open" ? "No open flags" : "No flags here"} />}
      <ul className="grid gap-3">
        {data?.flags.map((flag) => (
          <li key={flag.id}>
            <Panel className="flex flex-wrap items-start justify-between gap-4 p-5">
              <div className="min-w-0 flex-1">
                <h2 className="text-base break-words"><Link to={`/notebooks/${flag.notebookId}`} className="hover:underline">{flag.notebookTitle}</Link></h2>
                <p className="mt-2 break-words text-zinc-200">{flag.reason}</p>
                <p className="mt-2 text-xs text-zinc-400">Reported by {personName(flag.reporterEmail)} <Time at={flag.createdAt} /></p>
                {flag.resolvedAt && (
                  <div className="mt-4 border-l-2 border-emerald-700 pl-3">
                    {flag.resolutionNote && <p className="break-words">{flag.resolutionNote}</p>}
                    <p className="text-xs text-zinc-400">Resolved by {personName(flag.resolvedByEmail)} <Time at={flag.resolvedAt} /></p>
                  </div>
                )}
              </div>
              {flag.resolvedAt ? <NeutralPill>Resolved</NeutralPill> : <Button onClick={() => setResolving(flag)}>Resolve</Button>}
            </Panel>
          </li>
        ))}
      </ul>
      {resolving && (
        <NoteDialog title="Resolve this flag" label="What was done about it?" field="resolutionNote" confirm="Resolve" onClose={() => setResolving(undefined)} onConfirm={(note) => resolve(resolving, note)} />
      )}
    </>
  );
}
