import type { ReactNode } from "react";
import { Navigate, Route, Routes, useParams } from "react-router-dom";
import { Shell } from "./components/Shell";
import { Empty } from "./components/ui";
import { useSession } from "./lib/session";
import { Approvals } from "./pages/Approvals";
import { Audit } from "./pages/Audit";
import { Dashboard } from "./pages/Dashboard";
import { Moderation } from "./pages/Moderation";
import { Review } from "./pages/Review";
import { EditRunbook, NewRunbook } from "./pages/RunbookForm";
import { Runbook } from "./pages/Runbook";
import { Runbooks } from "./pages/Runbooks";
import { SignIn } from "./pages/SignIn";
import { Teams } from "./pages/Teams";

/** Starts a page afresh when the address names another item. */
function PerItem({ page: Page }: { page: (props: { id: string }) => ReactNode }) {
  const { id = "" } = useParams();
  return <Page key={id} id={id} />;
}

export function App() {
  const { user, canReview } = useSession();
  if (!user) return <SignIn />;

  const reviewers = (page: ReactNode) => (canReview ? page : <NotForYou />);
  const admins = (page: ReactNode) => (user.role === "admin" ? page : <NotForYou />);
  return (
    <Routes>
      <Route key={user.id} element={<Shell />}>
        <Route path="/" element={<Navigate to="/dashboard" replace />} />
        <Route path="/login" element={<Navigate to="/dashboard" replace />} />
        <Route path="/dashboard" element={<Dashboard />} />
        <Route path="/notebooks" element={<Runbooks />} />
        <Route path="/notebooks/new" element={<NewRunbook />} />
        <Route path="/notebooks/:id" element={<PerItem page={Runbook} />} />
        <Route path="/notebooks/:id/edit" element={<PerItem page={EditRunbook} />} />
        <Route path="/approvals" element={reviewers(<Approvals />)} />
        <Route path="/approvals/:id" element={reviewers(<PerItem page={Review} />)} />
        <Route path="/moderation" element={reviewers(<Moderation />)} />
        <Route path="/admin/teams" element={admins(<Teams />)} />
        <Route path="/admin/audit" element={admins(<Audit />)} />
        <Route path="*" element={<Empty title="This page does not exist">Check the address, or pick a page from the menu.</Empty>} />
      </Route>
    </Routes>
  );
}

function NotForYou() {
  return <Empty title="Your role does not open this page">Ask an admin if you need it.</Empty>;
}
