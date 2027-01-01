import { BookOpen, ClipboardCheck, Flag, History, LayoutDashboard, LogOut, Menu, PanelLeftClose, PanelLeftOpen, Plus, Search, Users, type LucideIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, NavLink, Outlet, useLocation, useNavigate } from "react-router-dom";
import { demoPassword, demoPeople } from "../lib/demo";
import { personName } from "../lib/format";
import { useAction } from "../lib/hooks";
import { useSession, useUser } from "../lib/session";
import { CommandPalette } from "./CommandPalette";
import { ErrorNote, LinkButton, roleNames } from "./ui";

export interface Page {
  to: string;
  label: string;
  icon: LucideIcon;
  count?: number;
}

function usePages(): Page[] {
  const user = useUser();
  const { canReview, counts } = useSession();
  return [
    { to: "/dashboard", label: "Dashboard", icon: LayoutDashboard },
    { to: "/notebooks", label: "Runbooks", icon: BookOpen },
    ...(canReview
      ? [
          { to: "/approvals", label: "Approvals", icon: ClipboardCheck, count: counts.approvals },
          { to: "/moderation", label: "Moderation", icon: Flag, count: counts.flags },
        ]
      : []),
    ...(user.role === "admin"
      ? [
          { to: "/admin/teams", label: "Teams", icon: Users },
          { to: "/admin/audit", label: "Audit log", icon: History },
        ]
      : []),
  ];
}

export function Shell() {
  const { refreshCounts, signOut } = useSession();
  const user = useUser();
  const pages = usePages();
  const { pathname } = useLocation();
  const leaving = useAction();
  const [narrow, setNarrow] = useState(false);
  const [menuOpen, setMenuOpen] = useState(false);
  const [searching, setSearching] = useState(false);

  useEffect(() => {
    refreshCounts();
    setMenuOpen(false);
    window.scrollTo(0, 0);
  }, [pathname, refreshCounts]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setSearching(true);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const wide = narrow ? "lg:hidden" : "";
  return (
    <div className="lg:flex">
      <a href="#content" className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:bg-card focus:p-2">Skip to content</a>
      <aside
        className={`${menuOpen ? "flex" : "hidden"} fixed inset-x-0 top-14 bottom-0 z-20 flex-col border-line bg-canvas p-3 lg:sticky lg:top-0 lg:flex lg:h-screen lg:shrink-0 lg:border-r ${narrow ? "lg:w-16" : "lg:w-60"}`}
      >
        <Link to="/dashboard" className={`mb-5 hidden h-9 items-center gap-2.5 px-2 font-semibold text-zinc-50 lg:flex`}>
          <img src="/favicon.svg" alt="" className="size-6" />
          <span className={wide}>ControlPlane</span>
        </Link>
        <nav aria-label="Main" className="grid gap-1">
          {pages.map(({ to, label, icon: Icon, count }) => (
            <NavLink
              key={to}
              to={to}
              title={narrow ? label : undefined}
              className={({ isActive }) => `flex min-h-10 items-center gap-3 rounded-md px-2.5 ${isActive ? "bg-raised text-zinc-50" : "text-zinc-400 hover:text-zinc-100"}`}
            >
              <Icon size={18} aria-hidden className="shrink-0" />
              <span className={narrow ? "lg:sr-only" : ""}>{label}</span>
              {Boolean(count) && (
                <span className={`ml-auto rounded bg-accent px-1.5 text-xs font-semibold text-black tabular-nums ${wide}`}>
                  {count}<span className="sr-only"> waiting</span>
                </span>
              )}
            </NavLink>
          ))}
        </nav>
        <div className="mt-auto grid gap-2 border-t border-line pt-3">
          <div className={`px-2.5 ${wide}`}>
            <p className="truncate text-zinc-100" title={user.email}>{user.email}</p>
            <p className="text-xs text-zinc-400">
              {roleNames[user.role]}{user.teams.length > 0 && `, ${user.teams.map((team) => team.teamName).join(" and ")}`}
            </p>
          </div>
          <button type="button" disabled={leaving.busy} onClick={() => leaving.run(signOut)} title="Sign out" className="flex min-h-10 items-center gap-3 rounded-md px-2.5 text-zinc-400 hover:text-zinc-100">
            <LogOut size={18} aria-hidden className="shrink-0" />
            <span className={narrow ? "lg:sr-only" : ""}>Sign out</span>
          </button>
          <ErrorNote error={leaving.error} />
          <button
            type="button"
            aria-expanded={!narrow}
            onClick={() => setNarrow(!narrow)}
            title={narrow ? "Widen the menu" : "Narrow the menu"}
            className="hidden min-h-10 items-center gap-3 rounded-md px-2.5 text-zinc-400 hover:text-zinc-100 lg:flex"
          >
            {narrow ? <PanelLeftOpen size={18} aria-hidden /> : <PanelLeftClose size={18} aria-hidden />}
            <span className={narrow ? "lg:sr-only" : ""}>{narrow ? "Widen the menu" : "Narrow the menu"}</span>
          </button>
        </div>
      </aside>

      <div className="min-w-0 flex-1">
        <div className="sticky top-0 z-10 flex h-14 items-center gap-2 border-b border-line bg-canvas px-4 lg:px-8">
          <button type="button" aria-label="Menu" aria-expanded={menuOpen} onClick={() => setMenuOpen(!menuOpen)} className="-ml-1 p-2 lg:hidden">
            <Menu size={20} aria-hidden />
          </button>
          <button type="button" onClick={() => setSearching(true)} className="flex min-h-9 min-w-0 flex-1 items-center gap-2.5 rounded-md border border-zinc-700 px-3 text-zinc-400 hover:text-zinc-100 sm:max-w-sm">
            <Search size={16} aria-hidden className="shrink-0" />
            <span className="truncate">Find a runbook or page</span>
            <kbd className="ml-auto hidden font-sans text-xs text-zinc-500 sm:block">Ctrl K</kbd>
          </button>
          <div className="ml-auto flex items-center gap-2">
            <PersonaSwitcher />
            <LinkButton to="/notebooks/new" kind="primary">
              <Plus size={16} aria-hidden />
              <span className="max-sm:sr-only">New runbook</span>
            </LinkButton>
          </div>
        </div>
        <main id="content" tabIndex={-1} className="mx-auto max-w-6xl px-4 py-8 outline-none lg:px-8">
          <Outlet />
        </main>
      </div>
      {searching && <CommandPalette pages={pages} onClose={() => setSearching(false)} />}
    </div>
  );
}

function PersonaSwitcher() {
  const { meta, signIn } = useSession();
  const user = useUser();
  const navigate = useNavigate();
  const { run, busy, error } = useAction();
  if (!meta.demoMode) return null;

  function switchTo(email: string) {
    void run(async () => {
      await signIn(email, demoPassword);
      navigate("/dashboard");
    });
  }

  const known = demoPeople.some((person) => person.email === user.email);
  return (
    <>
      <label className="flex items-center gap-2 text-zinc-400">
        <span className="max-md:sr-only">Demo as</span>
        <select value={user.email} disabled={busy} onChange={(event) => switchTo(event.target.value)} className="min-h-9 rounded-md border border-zinc-700 bg-canvas px-2 text-zinc-100">
          {!known && <option value={user.email}>{personName(user.email)}</option>}
          {demoPeople.map((person) => <option key={person.email} value={person.email}>{person.name}</option>)}
        </select>
      </label>
      {error && <div className="fixed top-16 right-4 z-30 max-w-xs bg-canvas"><ErrorNote error={error} /></div>}
    </>
  );
}
