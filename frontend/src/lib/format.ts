import type { AuditEvent } from "./api";

const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
const relative = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });

export const fullTime = (iso: string) => dateTime.format(new Date(iso));

export function timeAgo(iso: string): string {
  const minutes = Math.round((Date.parse(iso) - Date.now()) / 60_000);
  if (minutes > -60) return relative.format(Math.min(minutes, 0), "minute");
  if (minutes > -60 * 24) return relative.format(Math.round(minutes / 60), "hour");
  if (minutes > -60 * 24 * 30) return relative.format(Math.round(minutes / 60 / 24), "day");
  return fullTime(iso);
}

/** charlie@example.com becomes Charlie. */
export function personName(email: string): string {
  const name = email.split("@")[0];
  return name ? name[0].toUpperCase() + name.slice(1) : "Someone";
}

export const eventNames: Record<string, string> = {
  draft_created: "started a draft",
  draft_updated: "edited a draft",
  draft_deleted: "deleted a draft",
  notebook_deleted: "deleted a runbook",
  revision_submitted: "submitted a revision",
  revision_approved: "published a revision",
  revision_rejected: "sent a revision back",
  moderation_flag_created: "flagged a runbook",
  moderation_flag_resolved: "resolved a flag",
  team_created: "created a team",
  member_onboarded: "added a member",
  user_login: "signed in",
  user_logout: "signed out",
};

export const describeEvent = (event: AuditEvent) => eventNames[event.eventType] ?? event.eventType.replaceAll("_", " ");
