/** The accounts that cmd/seed creates. Offered only when the server says it runs in demo mode. */
export const demoPassword = "password123";

export const demoPeople = [
  { email: "alice@example.com", name: "Alice", role: "Admin", does: "Manages teams and sees every runbook" },
  { email: "bob@example.com", name: "Bob", role: "Reviewer, Engineering", does: "Approves or sends back revisions" },
  { email: "charlie@example.com", name: "Charlie", role: "Member, Engineering", does: "Writes and revises runbooks" },
  { email: "diana@example.com", name: "Diana", role: "Member, Operations", does: "Works outside the Engineering team" },
];
