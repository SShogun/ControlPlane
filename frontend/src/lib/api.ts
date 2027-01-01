export type Role = "member" | "reviewer" | "admin";
export type Visibility = "public" | "team" | "private";
export type RevisionStatus = "draft" | "submitted" | "approved" | "rejected";

export interface User {
  id: number;
  email: string;
  role: Role;
  teams: { teamId: number; teamName: string; role: Role }[];
}

export interface Meta {
  csrfToken: string;
  demoMode: boolean;
  env: string;
}

export interface Notebook {
  id: number;
  teamId: number;
  title: string;
  content: string;
  slug: string;
  visibility: Visibility;
  isPublished: boolean;
  currentPublishedRevisionId: number;
  createdAt: string;
  updatedAt: string;
  ownerId: number;
  ownerEmail: string;
  teamName: string;
  latestRevisionId: number;
  /** Empty when newer work exists that this person may not see. */
  latestStatus: RevisionStatus | "";
  openFlagCount: number;
  tags: { id: number; name: string }[];
}

export interface Revision {
  id: number;
  notebookId: number;
  authorId: number;
  title: string;
  body: string;
  status: RevisionStatus;
  reviewNote: string;
  createdAt: string;
  updatedAt: string;
  authorEmail: string;
  reviewerEmail: string;
  notebookTitle: string;
  notebookSlug: string;
  teamName: string;
  versionNumber: number;
  tags: string[];
  /** What the author told the reviewer. */
  message: string;
}

export interface NotebookDetail {
  notebook: Notebook;
  publishedRevision: Revision | null;
  latestRevision: Revision | null;
  permissions: { canEdit: boolean; canRevise: boolean; canDelete: boolean; canReview: boolean };
}

export interface AuditEvent {
  id: number;
  eventType: string;
  entityType: string;
  entityId: number;
  createdAt: string;
  actorEmail: string;
  details: string;
}

export interface Dashboard {
  totalNotebooks: number;
  publishedNotebooks: number;
  draftCount: number;
  submittedCount: number;
  openFlagCount: number;
  recentRevisions: Revision[];
  recentEvents: AuditEvent[];
}

export interface Flag {
  id: number;
  notebookId: number;
  notebookTitle: string;
  reason: string;
  reporterEmail: string;
  createdAt: string;
  resolvedAt: string | null;
  resolvedByEmail: string;
  resolutionNote: string;
}

export interface TeamRoster {
  id: number;
  name: string;
  members: { userId: number; email: string; role: Role }[];
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly fields: Record<string, string> = {},
  ) {
    super(message);
  }
}

let meta: Promise<Meta> | undefined;

export function getMeta(): Promise<Meta> {
  meta ??= request<Meta>("GET", "/meta").catch((error) => {
    meta = undefined;
    throw error;
  });
  return meta;
}

async function request<T>(method: string, path: string, body?: unknown, retry = true): Promise<T> {
  const headers: Record<string, string> = {};
  if (method !== "GET") headers["X-CSRF-Token"] = (await getMeta()).csrfToken;
  if (body !== undefined) headers["Content-Type"] = "application/json";

  const response = await fetch(`/api/v1${path}`, {
    method,
    headers,
    credentials: "include",
    body: body === undefined ? undefined : JSON.stringify(body),
  }).catch(() => {
    throw new ApiError(0, "offline", "The server did not answer. Check your connection and try again.");
  });
  if (response.status === 204) return undefined as T;

  const answer = await response.json().catch(() => null);
  if (response.ok && answer) return answer as T;
  if (answer?.error === "invalid_csrf_token" && retry) {
    meta = undefined;
    return request<T>(method, path, body, false);
  }
  if (response.status === 401 && path !== "/auth/login" && path !== "/auth/me") {
    window.dispatchEvent(new Event("signed-out"));
  }
  throw new ApiError(response.status, answer?.error ?? "internal", answer?.message ?? "The server sent an unexpected answer.", answer?.fields);
}

export const api = {
  get: <T>(path: string) => request<T>("GET", path),
  post: <T = void>(path: string, body: unknown = {}) => request<T>("POST", path, body),
  put: <T = void>(path: string, body: unknown) => request<T>("PUT", path, body),
  delete: (path: string) => request<void>("DELETE", path),
};
