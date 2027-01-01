import { useState, type FormEvent, type ReactNode } from "react";
import { useNavigate } from "react-router-dom";
import { Markdown } from "../components/Markdown";
import { TagInput } from "../components/TagInput";
import { Button, Choice, Empty, ErrorNote, Field, LinkButton, PageHeader, Waiting } from "../components/ui";
import { api, type ApiError, type NotebookDetail, type Revision, type Visibility } from "../lib/api";
import { useAction, useLoad, useTitle } from "../lib/hooks";
import { useUser } from "../lib/session";

interface Content {
  title: string;
  body: string;
  tags: string[];
}

const toSlug = (title: string) =>
  title.normalize("NFKD").toLowerCase().replace(/[^a-z0-9\s-]/g, "").trim().replace(/[\s-]+/g, "-").slice(0, 100).replace(/^-|-$/g, "");

const starter = "## When to use this\n\n\n## Steps\n1. \n\n## How to undo it\n";

export function NewRunbook() {
  const user = useUser();
  const navigate = useNavigate();
  const { run, busy, error } = useAction();
  const { data } = useLoad<{ teams: { id: number; name: string }[] }>("/teams");
  const [content, setContent] = useState<Content>({ title: "", body: starter, tags: [] });
  const [ownSlug, setOwnSlug] = useState<string>();
  const [visibility, setVisibility] = useState<Visibility>(user.teams.length > 0 ? "team" : "private");
  const [teamId, setTeamId] = useState(user.teams[0]?.teamId ?? 0);
  const slug = ownSlug ?? toSlug(content.title);
  useTitle("New runbook");

  function save(event: FormEvent) {
    event.preventDefault();
    void run(async () => {
      const { id } = await api.post<{ id: number }>("/notebooks", { ...content, slug, visibility, teamId });
      navigate(`/notebooks/${id}`);
    });
  }

  return (
    <>
      <PageHeader title="New runbook" intro="It starts as a draft. Nobody else reads it until a reviewer approves it." />
      <form onSubmit={save} className="grid max-w-4xl gap-6">
        <ContentFields content={content} onChange={setContent} error={error}>
          <div className="grid items-start gap-6 md:grid-cols-3">
            <Field label="Short address" hint="Filled in from the title" error={error?.fields.slug}>
              {(field) => <input {...field} className="input font-mono" value={slug} onChange={(event) => setOwnSlug(event.target.value)} />}
            </Field>
            <Field label="Who can read it" error={error?.fields.visibility}>
              {(field) => (
                <select {...field} className="input" value={visibility} onChange={(event) => setVisibility(event.target.value as Visibility)}>
                  <option value="team">One team</option>
                  <option value="public">Everyone</option>
                  <option value="private">Only me and the admins</option>
                </select>
              )}
            </Field>
            <Field label="Team" error={error?.fields.teamId}>
              {(field) => (
                <select {...field} className="input" value={teamId} onChange={(event) => setTeamId(Number(event.target.value))}>
                  {(visibility !== "team" || teamId === 0) && <option value={0}>No team</option>}
                  {data?.teams.map((team) => <option key={team.id} value={team.id}>{team.name}</option>)}
                </select>
              )}
            </Field>
          </div>
        </ContentFields>
        <div className="flex gap-2">
          <Button type="submit" kind="primary" disabled={busy}>Save draft</Button>
          <LinkButton to="/notebooks">Cancel</LinkButton>
        </div>
      </form>
    </>
  );
}

export function EditRunbook({ id }: { id: string }) {
  const { data, error } = useLoad<NotebookDetail>(`/notebooks/${id}`);
  useTitle("Edit draft");
  if (!data) return <Waiting error={error} />;
  if (!data.permissions.canEdit || !data.latestRevision) {
    return <Empty title="There is no draft to edit"><LinkButton to={`/notebooks/${id}`}>Back to the runbook</LinkButton></Empty>;
  }
  return <EditDraft detail={data} draft={data.latestRevision} />;
}

function EditDraft({ detail: { notebook }, draft }: { detail: NotebookDetail; draft: Revision }) {
  const navigate = useNavigate();
  const { run, busy, error } = useAction();
  const [content, setContent] = useState<Content>({ title: draft.title, body: draft.body, tags: draft.tags });
  const page = `/notebooks/${notebook.id}`;

  function save(event: FormEvent) {
    event.preventDefault();
    void run(async () => {
      await api.put(`${page}/draft`, content);
      navigate(page);
    });
  }

  return (
    <>
      <PageHeader title={`Edit version ${draft.versionNumber}`} />
      <form onSubmit={save} className="grid max-w-4xl gap-6">
        <ContentFields content={content} onChange={setContent} error={error} />
        <div className="flex gap-2">
          <Button type="submit" kind="primary" disabled={busy}>Save draft</Button>
          <LinkButton to={page}>Cancel</LinkButton>
        </div>
      </form>
    </>
  );
}

interface ContentFieldsProps {
  content: Content;
  onChange: (content: Content) => void;
  error?: ApiError;
  children?: ReactNode;
}

function ContentFields({ content, onChange, error, children }: ContentFieldsProps) {
  const [mode, setMode] = useState<"write" | "preview">("write");
  return (
    <>
      <Field label="Title" error={error?.fields.title}>
        {(field) => <input {...field} className="input text-base" maxLength={200} value={content.title} onChange={(event) => onChange({ ...content, title: event.target.value })} />}
      </Field>
      {children}
      <Field label="Tags" hint="Press Enter after each one" error={error?.fields.tags}>
        {(field) => <TagInput {...field} tags={content.tags} onChange={(tags) => onChange({ ...content, tags })} />}
      </Field>
      <div>
        <div className="mb-2 flex justify-end">
          <Choice label="Text view" value={mode} onChange={setMode} options={[{ value: "write", label: "Write" }, { value: "preview", label: "Preview" }]} />
        </div>
        {mode === "write" ? (
          <Field label="Text" hint="Markdown works here" error={error?.fields.body}>
            {(field) => <textarea {...field} className="input min-h-[26rem] font-mono text-[13px] leading-6" value={content.body} onChange={(event) => onChange({ ...content, body: event.target.value })} />}
          </Field>
        ) : (
          <div className="min-h-[26rem] rounded-md border border-line p-5"><Markdown>{content.body}</Markdown></div>
        )}
      </div>
      {error && Object.keys(error.fields).length === 0 && <ErrorNote error={error} />}
    </>
  );
}
