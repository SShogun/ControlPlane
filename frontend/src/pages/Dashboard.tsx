import { Link, useNavigate } from "react-router-dom";
import { Button, Empty, ErrorNote, LinkButton, PageHeader, Panel, Quote, StatusPill, Time, Waiting } from "../components/ui";
import { api, type AuditEvent, type Dashboard as Summary, type Revision } from "../lib/api";
import { describeEvent, personName } from "../lib/format";
import { useAction, useLoad, useTitle } from "../lib/hooks";
import { useUser } from "../lib/session";

export function Dashboard() {
  const user = useUser();
  const { data, error } = useLoad<Summary>("/dashboard");
  useTitle("Dashboard");
  if (!data) return <Waiting error={error} />;

  const figures = [
    { label: "Runbooks you can see", value: data.totalNotebooks, to: "/notebooks" },
    { label: "Live", value: data.publishedNotebooks, to: "/notebooks?status=approved" },
    { label: "Drafts", value: data.draftCount, to: "/notebooks?status=draft" },
    { label: "In review", value: data.submittedCount, to: "/notebooks?status=submitted" },
  ];
  const active = data.recentRevisions.filter((revision) => revision.status !== "approved");

  return (
    <>
      <PageHeader title={`Hello, ${personName(user.email)}`} />
      <ul className="mb-10 grid grid-cols-2 gap-3 lg:grid-cols-4">
        {figures.map(({ label, value, to }) => (
          <li key={label}>
            <Link to={to} className="block rounded-lg border border-line bg-card px-5 py-4 transition-colors hover:border-zinc-500">
              <span className="block text-3xl font-semibold tracking-tight text-zinc-50 tabular-nums">{value}</span>
              <span className="text-zinc-400">{label}</span>
            </Link>
          </li>
        ))}
      </ul>

      <div className="grid gap-10 lg:grid-cols-[3fr_2fr]">
        <section>
          <h2 className="mb-4 text-lg">My active work</h2>
          {active.length === 0 ? (
            <Empty title="You have no open drafts"><Link to="/notebooks/new" className="link">Write a runbook</Link></Empty>
          ) : (
            <ul className="grid gap-3">{active.map((revision) => <li key={revision.id}><WorkCard revision={revision} /></li>)}</ul>
          )}
        </section>
        <section>
          <h2 className="mb-4 text-lg">Recent activity</h2>
          {data.recentEvents.length === 0 ? <p className="text-zinc-400">Nothing has happened yet.</p> : <Activity events={data.recentEvents} />}
        </section>
      </div>
    </>
  );
}

function WorkCard({ revision }: { revision: Revision }) {
  const navigate = useNavigate();
  const { run, busy, error } = useAction();
  const notebook = `/notebooks/${revision.notebookId}`;

  function revise() {
    void run(async () => {
      await api.post(`${notebook}/revise`, { sourceRevisionId: revision.id });
      navigate(`${notebook}/edit`);
    });
  }

  return (
    <Panel className="p-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <Link to={notebook} className="font-medium text-zinc-50 hover:underline">{revision.title}</Link>
          <p className="mt-1 text-xs text-zinc-400">Version {revision.versionNumber}, changed <Time at={revision.updatedAt} /></p>
        </div>
        <StatusPill status={revision.status} />
      </div>
      {revision.status === "rejected" && revision.reviewNote && <div className="mt-4"><Quote from={revision.reviewerEmail}>{revision.reviewNote}</Quote></div>}
      <div className="mt-4 grid justify-items-start gap-3">
        {revision.status === "draft" && <LinkButton to={`${notebook}/edit`}>Continue writing</LinkButton>}
        {revision.status === "rejected" && <Button disabled={busy} onClick={revise}>Revise and resubmit</Button>}
        {revision.status === "submitted" && <p className="text-zinc-400">Waiting for a reviewer.</p>}
        <ErrorNote error={error} />
      </div>
    </Panel>
  );
}

function Activity({ events }: { events: AuditEvent[] }) {
  return (
    <ol>
      {events.map((event) => (
        <li key={event.id} className="relative border-l border-zinc-700 pb-5 pl-5 last:pb-0">
          <span aria-hidden className="absolute top-1.5 -left-[4.5px] size-2 rounded-full bg-zinc-500" />
          <p><span className="text-zinc-100">{personName(event.actorEmail)}</span> {describeEvent(event)}</p>
          <p className="text-xs text-zinc-500"><Time at={event.createdAt} /></p>
        </li>
      ))}
    </ol>
  );
}
