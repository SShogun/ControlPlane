import { useState, type FormEvent } from "react";
import { Button, ErrorNote, Field } from "../components/ui";
import { demoPassword, demoPeople } from "../lib/demo";
import { useAction, useTitle } from "../lib/hooks";
import { useSession } from "../lib/session";

const steps = [
  { dot: "border-amber-400", title: "Draft", text: "An author writes the change. Only they and the admins see it." },
  { dot: "border-sky-400", title: "Review", text: "A reviewer on the team compares it with the live version, line by line." },
  { dot: "border-emerald-400 bg-emerald-400", title: "Live", text: "Once approved, it replaces the old version. The old one stays in the history." },
];

export function SignIn() {
  const { meta, signIn } = useSession();
  const { run, busy, error } = useAction();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  useTitle("Sign in");

  function submit(event: FormEvent) {
    event.preventDefault();
    void run(() => signIn(email, password));
  }

  return (
    <div className="grid min-h-screen lg:grid-cols-[1.1fr_1fr]">
      <section className="order-last flex flex-col justify-center border-line bg-card px-6 py-12 max-lg:border-t lg:order-first lg:border-r lg:px-16">
        <h2 className="max-w-[18ch] text-3xl leading-tight tracking-tight lg:text-4xl">Runbooks that someone checked before you needed them</h2>
        <ol className="mt-10 max-w-md">
          {steps.map((step, i) => (
            <li key={step.title} className="relative flex gap-4 pb-8 last:pb-0">
              {i < steps.length - 1 && <span aria-hidden className="absolute top-3 left-[7px] h-full w-px bg-zinc-700" />}
              <span aria-hidden className={`relative mt-1 size-[15px] shrink-0 rounded-full border-2 bg-card ${step.dot}`} />
              <div>
                <h3>{step.title}</h3>
                <p className="mt-1 text-zinc-400">{step.text}</p>
              </div>
            </li>
          ))}
        </ol>
      </section>

      <main className="flex flex-col justify-center px-6 py-12 lg:px-16">
        <div className="w-full max-w-sm">
          <p className="mb-8 flex items-center gap-2.5 text-base font-semibold text-zinc-50">
            <img src="/favicon.svg" alt="" className="size-7" />ControlPlane
          </p>
          <h1 className="mb-6 text-2xl tracking-tight">Sign in</h1>
          <form onSubmit={submit} className="grid gap-4">
            <Field label="Email">
              {(field) => <input {...field} className="input" type="email" autoComplete="username" required value={email} onChange={(event) => setEmail(event.target.value)} />}
            </Field>
            <Field label="Password">
              {(field) => <input {...field} className="input" type="password" autoComplete="current-password" required value={password} onChange={(event) => setPassword(event.target.value)} />}
            </Field>
            <ErrorNote error={error} />
            <Button type="submit" kind="primary" disabled={busy}>Sign in</Button>
          </form>

          {meta.demoMode && (
            <section className="mt-10">
              <h2 className="mb-3 text-base">Or try the demo as</h2>
              <ul className="divide-y divide-line rounded-lg border border-line">
                {demoPeople.map((person) => (
                  <li key={person.email}>
                    <button type="button" disabled={busy} onClick={() => run(() => signIn(person.email, demoPassword))} className="w-full px-4 py-3 text-left hover:bg-card">
                      <span className="font-medium text-zinc-100">{person.name}</span> <span className="text-zinc-400">({person.role})</span>
                      <span className="mt-0.5 block text-xs text-zinc-400">{person.does}</span>
                    </button>
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
      </main>
    </div>
  );
}
