import { Link } from "react-router-dom";
import { Empty, NeutralPill, PageHeader, Time, Waiting } from "../components/ui";
import type { Revision } from "../lib/api";
import { personName } from "../lib/format";
import { useLoad, useTitle } from "../lib/hooks";
import { useUser } from "../lib/session";

export function Approvals() {
  const user = useUser();
  const { data, error } = useLoad<{ revisions: Revision[] }>("/approvals");
  useTitle("Approvals");

  return (
    <>
      <PageHeader title="Approvals" intro="Versions waiting for a decision. Approving one makes it live." />
      {!data && <Waiting error={error} />}
      {data?.revisions.length === 0 && <Empty title="Nothing is waiting">New submissions from your teams show up here.</Empty>}
      {data && data.revisions.length > 0 && (
        <ul className="divide-y divide-line rounded-lg border border-line bg-card">
          {data.revisions.map((revision) => (
            <li key={revision.id} className="relative flex flex-wrap items-center justify-between gap-3 px-5 py-4 hover:bg-raised">
              <div className="min-w-0">
                <h2 className="text-base break-words"><Link to={`/approvals/${revision.id}`} className="after:absolute after:inset-0">{revision.title}</Link></h2>
                <p className="mt-1 text-zinc-400">
                  Version {revision.versionNumber} by {personName(revision.authorEmail)}{revision.teamName && `, ${revision.teamName}`}, submitted <Time at={revision.updatedAt} />
                </p>
              </div>
              {revision.authorId === user.id && <NeutralPill>Yours, needs someone else</NeutralPill>}
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
