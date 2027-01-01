import { createContext, use, useCallback, useEffect, useState, type ReactNode } from "react";
import { ApiError, api, getMeta, type Flag, type Meta, type Revision, type User } from "./api";

interface Counts {
  approvals: number;
  flags: number;
}

interface Session {
  meta: Meta;
  user: User | null;
  canReview: boolean;
  counts: Counts;
  refreshCounts: () => void;
  signIn: (email: string, password: string) => Promise<void>;
  signOut: () => Promise<void>;
}

const SessionContext = createContext<Session | null>(null);

export function useSession(): Session {
  const session = use(SessionContext);
  if (!session) throw new Error("useSession needs a SessionProvider");
  return session;
}

/** For screens behind the sign-in page, where there always is a user. */
export function useUser(): User {
  const { user } = useSession();
  if (!user) throw new Error("useUser needs a signed-in user");
  return user;
}

export function SessionProvider({ children }: { children: ReactNode }) {
  const [meta, setMeta] = useState<Meta>();
  const [user, setUser] = useState<User | null>();
  const [counts, setCounts] = useState<Counts>({ approvals: 0, flags: 0 });
  const [failure, setFailure] = useState("");
  const canReview = user?.role === "reviewer" || user?.role === "admin";

  useEffect(() => {
    // One after the other: two first requests at once would each set a CSRF cookie, and one token would go stale.
    async function start() {
      setMeta(await getMeta());
      try {
        setUser((await api.get<{ user: User }>("/auth/me")).user);
      } catch (error) {
        if (!(error instanceof ApiError && error.status === 401)) throw error;
        setUser(null);
      }
    }
    start().catch((error: Error) => setFailure(error.message));
    const forget = () => setUser(null);
    window.addEventListener("signed-out", forget);
    return () => window.removeEventListener("signed-out", forget);
  }, []);

  const refreshCounts = useCallback(() => {
    if (!canReview) return;
    Promise.all([api.get<{ revisions: Revision[] }>("/approvals"), api.get<{ flags: Flag[] }>("/moderation/flags")]).then(
      ([queue, open]) => setCounts({ approvals: queue.revisions.length, flags: open.flags.length }),
      () => {}, // The counters are a hint. The pages themselves report errors.
    );
  }, [canReview]);

  async function signIn(email: string, password: string) {
    const answer = await api.post<{ user: User }>("/auth/login", { email, password });
    setCounts({ approvals: 0, flags: 0 });
    setUser(answer.user);
  }

  async function signOut() {
    await api.post("/auth/logout");
    setUser(null);
  }

  if (failure) {
    return (
      <main className="grid min-h-screen place-content-center gap-4 p-6 text-center">
        <p role="alert">{failure}</p>
        <button className="link" onClick={() => location.reload()}>Try again</button>
      </main>
    );
  }
  if (!meta || user === undefined) return null;
  return <SessionContext value={{ meta, user, canReview, counts, refreshCounts, signIn, signOut }}>{children}</SessionContext>;
}
