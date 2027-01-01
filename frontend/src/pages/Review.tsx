import { useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { DiffViewer } from "../components/DiffViewer";
import { Markdown } from "../components/Markdown";
import { Button, Choice, Empty, ErrorNote, Field, NeutralPill, PageHeader, Panel, Quote, Time, Waiting } from "../components/ui";
import { api, type Revision } from "../lib/api";
import { personName } from "../lib/format";
import { useAction, useLoad, useTitle } from "../lib/hooks";

interface Submission {
  revision: Revision;
  publishedRevision: Revision | null;
  canApprove: boolean;
}

export function Review({ id }: { id: string }) {
  const { data, error } = useLoad<Submission>(`/approvals/${id}`);
  const [view, setView] = useState<"changes" | "text">("changes");
  useTitle("Review");
  if (error?.code === "invalid_transition") return <Empty title="This version was already decided"><Link to="/approvals" className="link">Back to approvals</Link></Empty>;
  if (!data) return <Waiting error={error} />;

  const { revision, publishedRevision: live, canApprove } = data;
  return (
    <>
      <PageHeader
        title={revision.title}
        intro={
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            {!live && <NeutralPill>First publication</NeutralPill>}
            <span>Version {revision.versionNumber} by {personName(revision.authorEmail)}{revision.teamName && `, ${revision.teamName}`}, submitted <Time at={revision.updatedAt} /></span>
            <Link to={`/notebooks/${revision.notebookId}`} className="link">Open the runbook</Link>
          </div>
        }
      />
      {revision.message && <div className="mb-6"><Quote from={revision.authorEmail}>{revision.message}</Quote></div>}
      {live && (
        <div className="mb-5">
          <Choice label="View" value={view} onChange={setView} options={[{ value: "changes", label: "Changes" }, { value: "text", label: "Full text" }]} />
        </div>
      )}
      {live && view === "changes" ? (
        <DiffViewer
          before={{ label: `live version ${live.versionNumber}`, title: live.title, body: live.body, tags: live.tags }}
          after={{ label: `version ${revision.versionNumber}`, title: revision.title, body: revision.body, tags: revision.tags }}
        />
      ) : (
        <Markdown>{revision.body}</Markdown>
      )}
      <div className="mt-10">
        {canApprove ? (
          <Decision id={revision.id} />
        ) : (
          <p className="rounded-md border border-amber-800 bg-amber-950/40 px-4 py-3 text-amber-200">You wrote or edited this version, so someone else has to review it.</p>
        )}
      </div>
    </>
  );
}

function Decision({ id }: { id: number }) {
  const navigate = useNavigate();
  const { run, busy, error } = useAction();
  const [note, setNote] = useState("");
  const [missing, setMissing] = useState(false);

  function decide(choice: "approve" | "reject") {
    const incomplete = choice === "reject" && note.trim() === "";
    setMissing(incomplete);
    if (incomplete) return;
    void run(async () => {
      await api.post(`/approvals/${id}/${choice}`, { note });
      navigate("/approvals");
    });
  }

  function approve(event: FormEvent) {
    event.preventDefault();
    decide("approve");
  }

  return (
    <Panel className="max-w-2xl p-5">
      <form onSubmit={approve} className="grid gap-4">
        <h2 className="text-lg">Your decision</h2>
        <Field
          label="Note to the author"
          hint="Needed when you send it back"
          error={missing ? "Tell the author what to change before you send it back." : error?.fields.note}
        >
          {(field) => <textarea {...field} rows={3} maxLength={2000} className="input" value={note} onChange={(event) => setNote(event.target.value)} />}
        </Field>
        {!error?.fields.note && <ErrorNote error={error} />}
        <div className="flex flex-wrap gap-2">
          <Button type="submit" kind="primary" disabled={busy}>Approve and make live</Button>
          <Button kind="danger" disabled={busy} onClick={() => decide("reject")}>Send back</Button>
        </div>
      </form>
    </Panel>
  );
}
