import { useState, type ReactNode } from "react";
import { Link, useNavigate } from "react-router-dom";
import { DiffViewer, type Version } from "../components/DiffViewer";
import { Markdown } from "../components/Markdown";
import { NoteDialog } from "../components/NoteDialog";
import { Button, Choice, Dialog, ErrorNote, LinkButton, NotebookStatus, PageHeader, Panel, Quote, StatusPill, Time, VisibilityPill, Waiting } from "../components/ui";
import { VersionTrack } from "../components/VersionTrack";
import { api, type NotebookDetail, type Revision } from "../lib/api";
import { personName } from "../lib/format";
import { useAction, useLoad, useTitle } from "../lib/hooks";
import { useSession, useUser } from "../lib/session";

export function Runbook({ id }: { id: string }) {
  const path = `/notebooks/${id}`;
  const detail = useLoad<NotebookDetail>(path);
  const history = useLoad<{ revisions: Revision[] }>(`${path}/revisions`);
  const [tab, setTab] = useState<"read" | "history">("read");
  useTitle(detail.data?.notebook.title ?? "Runbook");
  if (!detail.data || detail.error) return <Waiting error={detail.error} />;

  const { notebook } = detail.data;
  function reload() {
    detail.reload();
    history.reload();
  }

  return (
    <>
      <PageHeader
        title={notebook.title}
        intro={
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            <NotebookStatus notebook={notebook} />
            <VisibilityPill notebook={notebook} />
            <span>{personName(notebook.ownerEmail)}{notebook.teamName && `, ${notebook.teamName}`}</span>
            <span>Changed <Time at={notebook.updatedAt} /></span>
            {notebook.tags.map((tag) => <Link key={tag.id} to={`/notebooks?tag=${encodeURIComponent(tag.name)}`} className="hover:text-zinc-100">#{tag.name}</Link>)}
          </div>
        }
        actions={<Actions detail={detail.data} onChange={reload} />}
      />
      <div className="mb-6">
        <Choice label="View" value={tab} onChange={setTab} options={[{ value: "read", label: "Read" }, { value: "history", label: "History and changes" }]} />
      </div>
      {tab === "read" && <Read detail={detail.data} />}
      {tab === "history" && (history.data ? <History detail={detail.data} revisions={history.data.revisions} /> : <Waiting error={history.error} />)}
    </>
  );
}

function Read({ detail: { publishedRevision: live, latestRevision: latest } }: { detail: NotebookDetail }) {
  const newer = latest && latest.id !== live?.id ? latest : null;
  const [showNewer, setShowNewer] = useState(!live);
  const shown = (showNewer && newer) || live || latest;
  if (!shown) return null;

  return (
    <>
      {newer && (
        <Panel className="mb-6 flex flex-wrap items-center justify-between gap-3 px-4 py-3">
          <p>{newerNote(newer, Boolean(live))}</p>
          {live && (
            <Choice
              label="Version shown"
              value={showNewer ? "newer" : "live"}
              onChange={(value) => setShowNewer(value === "newer")}
              options={[{ value: "live", label: "Live version" }, { value: "newer", label: `Version ${newer.versionNumber}` }]}
            />
          )}
        </Panel>
      )}
      <article>{shown.body ? <Markdown>{shown.body}</Markdown> : <p className="text-zinc-400">This version has no text yet.</p>}</article>
    </>
  );
}

function newerNote(newer: Revision, hasLive: boolean): ReactNode {
  const name = `Version ${newer.versionNumber}`;
  const readers = hasLive ? "Readers still see the live version." : "Nothing is live yet.";
  if (newer.status === "rejected") return <>{name} was sent back by {personName(newer.reviewerEmail)}: <q>{newer.reviewNote}</q></>;
  if (newer.status === "submitted") return `${name} is waiting for a review. ${readers}`;
  return `${name} is a draft. ${readers}`;
}

const versionOf = (revision: Revision): Version => ({ label: `version ${revision.versionNumber}`, title: revision.title, body: revision.body, tags: revision.tags });

function History({ detail, revisions }: { detail: NotebookDetail; revisions: Revision[] }) {
  const navigate = useNavigate();
  const { run, busy, error } = useAction();
  const { notebook, permissions } = detail;
  const [selectedId, setSelectedId] = useState(revisions[0]?.id);
  const selected = revisions.find((revision) => revision.id === selectedId) ?? revisions[0];
  const [baseId, setBaseId] = useState<number>();
  if (!selected) return <p className="text-zinc-400">There are no versions to show.</p>;

  const older = revisions.filter((revision) => revision.versionNumber < selected.versionNumber);
  const base = revisions.find((revision) => revision.id === baseId && revision.id !== selected.id) ?? older[0];
  const isLive = selected.id === notebook.currentPublishedRevisionId;

  function rollBack() {
    void run(async () => {
      await api.post(`/notebooks/${notebook.id}/revise`, { sourceRevisionId: selected.id });
      navigate(`/notebooks/${notebook.id}/edit`);
    });
  }

  return (
    <>
      <VersionTrack revisions={revisions} liveId={notebook.currentPublishedRevisionId} selectedId={selected.id} onSelect={setSelectedId} />
      <Panel className="my-6 p-5">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 className="flex items-center gap-2.5 text-base">Version {selected.versionNumber} <StatusPill status={isLive ? "live" : selected.status} /></h2>
            <p className="mt-1.5 text-zinc-400">
              Written by {personName(selected.authorEmail)} <Time at={selected.createdAt} />
              {selected.reviewerEmail && `, reviewed by ${personName(selected.reviewerEmail)}`}
            </p>
          </div>
          {permissions.canRevise && !isLive && <Button disabled={busy} onClick={rollBack}>Start a draft from this version</Button>}
        </div>
        {(selected.message || selected.reviewNote) && (
          <div className="mt-4 grid gap-4">
            {selected.message && <Quote from={selected.authorEmail}>{selected.message}</Quote>}
            {selected.reviewNote && <Quote from={selected.reviewerEmail}>{selected.reviewNote}</Quote>}
          </div>
        )}
        <ErrorNote error={error} />
      </Panel>

      {base ? (
        <>
          <label className="mb-4 flex items-center gap-2">
            Compare with
            <select value={base.id} onChange={(event) => setBaseId(Number(event.target.value))} className="min-h-9 rounded-md border border-zinc-700 bg-canvas px-2 text-zinc-100">
              {revisions.filter((revision) => revision.id !== selected.id).map((revision) => <option key={revision.id} value={revision.id}>Version {revision.versionNumber}</option>)}
            </select>
          </label>
          <DiffViewer before={versionOf(base)} after={versionOf(selected)} />
        </>
      ) : (
        <Markdown>{selected.body}</Markdown>
      )}
    </>
  );
}

function Actions({ detail, onChange }: { detail: NotebookDetail; onChange: () => void }) {
  const navigate = useNavigate();
  const { refreshCounts } = useSession();
  const isAdmin = useUser().role === "admin";
  const { run, busy, error } = useAction();
  const [asking, setAsking] = useState<"submit" | "flag" | "delete">();
  const { notebook, latestRevision, permissions } = detail;
  const path = `/notebooks/${notebook.id}`;
  const close = () => setAsking(undefined);
  // An admin deletes the whole runbook. An owner takes back only the unpublished version of a live one.
  const draftOnly = notebook.isPublished && !isAdmin;
  const discard = notebook.latestStatus === "submitted" ? "Withdraw submission" : "Discard draft";

  function startDraft() {
    void run(async () => {
      await api.post(`${path}/revise`, { sourceRevisionId: latestRevision?.id ?? 0 });
      navigate(`${path}/edit`);
    });
  }

  function remove() {
    void run(async () => {
      await api.delete(path);
      if (!draftOnly) return navigate("/notebooks");
      close();
      onChange();
    });
  }

  return (
    <>
      {permissions.canReview && latestRevision && <LinkButton to={`/approvals/${latestRevision.id}`} kind="primary">Review version {latestRevision.versionNumber}</LinkButton>}
      {permissions.canEdit && <Button kind="primary" onClick={() => setAsking("submit")}>Submit for review</Button>}
      {permissions.canEdit && <LinkButton to={`${path}/edit`}>Edit draft</LinkButton>}
      {permissions.canRevise && <Button disabled={busy} onClick={startDraft}>{notebook.latestStatus === "rejected" ? "Revise" : "Start a new draft"}</Button>}
      <Button onClick={() => setAsking("flag")}>Flag a problem</Button>
      {permissions.canDelete && <Button kind="danger" onClick={() => setAsking("delete")}>{draftOnly ? discard : "Delete"}</Button>}
      {!asking && error && <div className="w-full"><ErrorNote error={error} /></div>}

      {asking === "submit" && (
        <NoteDialog title="Submit for review" label="Message to the reviewer" field="message" confirm="Submit for review" onClose={close}
          onConfirm={async (message) => {
            await api.post(`${path}/submit`, { message });
            onChange();
            refreshCounts();
          }}
        />
      )}
      {asking === "flag" && (
        <NoteDialog title="Flag a problem" label="What is wrong with this runbook?" field="reason" required confirm="Flag it" onClose={close}
          onConfirm={async (reason) => {
            await api.post(`${path}/flags`, { reason });
            onChange();
            refreshCounts();
          }}
        />
      )}
      {asking === "delete" && (
        <Dialog title={draftOnly ? `${discard}?` : `Delete "${notebook.title}"?`} onClose={close}>
          <p className="mb-5">
            {draftOnly ? "The live version stays as it is. The text of the unpublished version is lost." : "The runbook and all its versions are removed for everyone. This cannot be undone."}
          </p>
          <ErrorNote error={error} />
          <div className="mt-4 flex justify-end gap-2">
            <Button onClick={close}>Cancel</Button>
            <Button kind="danger" disabled={busy} onClick={remove}>{draftOnly ? discard : "Delete"}</Button>
          </div>
        </Dialog>
      )}
    </>
  );
}
