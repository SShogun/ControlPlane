import { useState, type FormEvent } from "react";
import { Button, Empty, ErrorNote, Field, NeutralPill, PageHeader, Panel, Waiting, roleNames } from "../components/ui";
import { api, type TeamRoster } from "../lib/api";
import { useAction, useLoad, useTitle } from "../lib/hooks";

export function Teams() {
  const { data, error, reload } = useLoad<{ teams: TeamRoster[] }>("/admin/teams");
  useTitle("Teams");
  if (!data) return <Waiting error={error} />;

  return (
    <>
      <PageHeader title="Teams" intro="Who works where, and who may review." />
      <div className="grid items-start gap-8 lg:grid-cols-[3fr_2fr]">
        <section aria-label="All teams" className="grid gap-3">
          <ErrorNote error={error} />
          {data.teams.length === 0 && <Empty title="No teams yet">Create the first one to add people to it.</Empty>}
          {data.teams.map((team) => <TeamCard key={team.id} team={team} />)}
        </section>
        <div className="grid gap-3">
          <NewTeam onDone={reload} />
          <NewMember teams={data.teams} onDone={reload} />
        </div>
      </div>
    </>
  );
}

function TeamCard({ team }: { team: TeamRoster }) {
  return (
    <Panel className="p-5">
      <h2 className="mb-3 text-base">{team.name}</h2>
      {team.members.length === 0 ? (
        <p className="text-zinc-400">Nobody is in this team yet.</p>
      ) : (
        <ul className="divide-y divide-line">
          {team.members.map((member) => (
            <li key={member.userId} className="flex items-center justify-between gap-3 py-2">
              <span className="min-w-0 break-words">{member.email}</span>
              <NeutralPill>{roleNames[member.role]}</NeutralPill>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}

function NewTeam({ onDone }: { onDone: () => void }) {
  const { run, busy, error } = useAction();
  const [name, setName] = useState("");

  function submit(event: FormEvent) {
    event.preventDefault();
    void run(async () => {
      await api.post("/admin/teams", { name });
      setName("");
      onDone();
    });
  }

  return (
    <Panel className="p-5">
      <form onSubmit={submit} className="grid gap-4">
        <h2 className="text-base">Create a team</h2>
        <Field label="Name" error={error?.code === "duplicate_team" ? error.message : error?.fields.name}>
          {(field) => <input {...field} className="input" maxLength={80} value={name} onChange={(event) => setName(event.target.value)} />}
        </Field>
        {error && error.code !== "duplicate_team" && !error.fields.name && <ErrorNote error={error} />}
        <Button type="submit" disabled={busy} className="justify-self-start">Create team</Button>
      </form>
    </Panel>
  );
}

const noMember = { email: "", password: "", teamId: 0, role: "member" };

function NewMember({ teams, onDone }: { teams: TeamRoster[]; onDone: () => void }) {
  const { run, busy, error } = useAction();
  const [member, setMember] = useState(noMember);
  const [added, setAdded] = useState("");
  const set = (change: Partial<typeof noMember>) => setMember({ ...member, ...change });

  function submit(event: FormEvent) {
    event.preventDefault();
    setAdded("");
    void run(async () => {
      await api.post("/admin/members", member);
      setAdded(member.email);
      setMember(noMember);
      onDone();
    });
  }

  const taken = error?.code === "duplicate_email";
  return (
    <Panel className="p-5">
      <form onSubmit={submit} noValidate className="grid gap-4">
        <h2 className="text-base">Add a person</h2>
        <Field label="Email" error={taken ? "This address already has an account. Nothing was changed." : error?.fields.email}>
          {(field) => <input {...field} className="input" type="email" autoComplete="off" value={member.email} onChange={(event) => set({ email: event.target.value })} />}
        </Field>
        <Field label="First password" hint="At least 8 characters" error={error?.fields.password}>
          {(field) => <input {...field} className="input" type="password" autoComplete="new-password" value={member.password} onChange={(event) => set({ password: event.target.value })} />}
        </Field>
        <div className="grid grid-cols-2 items-start gap-4">
          <Field label="Team" error={error?.fields.teamId}>
            {(field) => (
              <select {...field} className="input" value={member.teamId} onChange={(event) => set({ teamId: Number(event.target.value) })}>
                <option value={0}>Choose</option>
                {teams.map((team) => <option key={team.id} value={team.id}>{team.name}</option>)}
              </select>
            )}
          </Field>
          <Field label="Role" error={error?.fields.role}>
            {(field) => (
              <select {...field} className="input" value={member.role} onChange={(event) => set({ role: event.target.value })}>
                <option value="member">Member</option>
                <option value="reviewer">Reviewer</option>
              </select>
            )}
          </Field>
        </div>
        {error && !taken && Object.keys(error.fields).length === 0 && <ErrorNote error={error} />}
        {added && <p role="status" className="text-emerald-300">{added} can sign in now.</p>}
        <Button type="submit" disabled={busy} className="justify-self-start">Add person</Button>
      </form>
    </Panel>
  );
}
