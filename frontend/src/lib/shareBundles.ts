import type { IssueStatus, IssuesSelector, ShareBundleItemView, ShareBundleView, ShareItemInput } from "./types";

export type BundleStatus = "live" | "revoked" | "archived" | "expired" | "exhausted";
export const BUNDLE_STATUSES: BundleStatus[] = ["live", "revoked", "archived", "expired", "exhausted"];

/** Why a link does or doesn't open, most decisive reason first (revoked beats expired). */
export function bundleStatus(
  b: Pick<ShareBundleView, "revoked_at" | "deleted_at" | "expires_at" | "max_views" | "view_count">,
  now: number = Date.now(),
): BundleStatus {
  if (b.revoked_at) return "revoked";
  if (b.deleted_at) return "archived";
  if (b.expires_at && new Date(b.expires_at).getTime() < now) return "expired";
  if (b.max_views != null && b.view_count >= b.max_views) return "exhausted";
  return "live";
}

export const ITEM_GROUPS = ["api", "wiki", "secret", "file", "backlog", "topology"] as const;
export type ItemGroup = (typeof ITEM_GROUPS)[number];

/** An item's group on the shares page: API docs, wiki pages/collections, secrets, files, project backlogs. */
export const itemGroup = (it: Pick<ShareBundleItemView, "type">): ItemGroup =>
  it.type === "api_doc" ? "api" : it.type === "secret" ? "secret" : it.type === "file" ? "file" : it.type === "issues" ? "backlog" : it.type === "topology" ? "topology" : "wiki";

/** Item labels by group, in a fixed order; empty groups are left out. label: how an item reads (a backlog adds its filter). */
export function groupItems(
  items: ShareBundleItemView[],
  label: (it: ShareBundleItemView) => string = (it) => it.label,
): { group: ItemGroup; labels: string[] }[] {
  return ITEM_GROUPS
    .map((group) => ({ group, labels: items.filter((it) => itemGroup(it) === group).map(label) }))
    .filter((g) => g.labels.length > 0);
}

/**
 * An item of a link as the replace-items request takes it, unchanged: an API
 * keeps its selector, a backlog its filter. Every item that stays on a link
 * goes back through here: one sent without its filter gets the default one.
 */
export function itemInput(it: ShareBundleItemView): ShareItemInput {
  const parsed = it.selector ? JSON.parse(it.selector) : undefined;
  return {
    type: it.type,
    ref_id: it.ref_id || undefined,
    ref_key: it.ref_key || undefined,
    ...(it.type === "issues" ? { issues: parsed ?? {} } : it.type === "topology" ? { topology: parsed ?? {} } : parsed ? { selector: parsed } : {}),
  };
}

/** A "topology" item's options read from its selector; unreadable = the defaults (no addresses), as on the server. */
export function parseTopologyOptions(selector?: string): { addresses: boolean } {
  try {
    return { addresses: (JSON.parse(selector || "{}") as { addresses?: unknown } | null)?.addresses === true };
  } catch {
    return { addresses: false };
  }
}

// The board's columns, in board order (components/issues/issueStatus.ts; this file imports no values, so Node can test it).
const BOARD: IssueStatus[] = ["backlog", "todo", "in_progress", "review", "done"];
// How a guest reads a backlog: what is moving first, what is finished last.
const READING_ORDER: IssueStatus[] = ["in_progress", "review", "todo", "backlog", "done"];

/** A backlog's items by status, in reading order; each group keeps the board's order and empty ones are left out. */
export function groupBacklog<T extends { status: string }>(issues: T[]): { status: IssueStatus; issues: T[] }[] {
  return READING_ORDER
    .map((status) => ({ status, issues: issues.filter((i) => i.status === status) }))
    .filter((g) => g.issues.length > 0);
}

/** A backlog item's filter with nothing left implicit. */
export interface IssuesFilter {
  statuses: IssueStatus[];
  assignees: boolean;
}

/** An "issues" item's filter read from its selector, columns in board order. None named = every column but done, as the server reads it. */
export function parseIssuesFilter(selector?: string): IssuesFilter {
  let raw: IssuesSelector = {};
  try {
    raw = (JSON.parse(selector || "{}") as IssuesSelector | null) ?? {};
  } catch {
    // unreadable: the defaults, as on the server
  }
  const named = BOARD.filter((s) => Array.isArray(raw.statuses) && raw.statuses.includes(s));
  return { statuses: named.length ? named : BOARD.slice(0, -1), assignees: raw.assignees === true };
}

/** A backlog filter in a few words: "A Fazer, Em Progresso · com responsáveis". */
export function issuesFilterSummary(f: IssuesFilter, statusLabel: Record<string, string>, withAssignees: string): string {
  const columns = f.statuses.map((s) => statusLabel[s] ?? s).join(", ");
  return f.assignees ? `${columns} · ${withAssignees}` : columns;
}

/** A YYYY-MM-DD day as a local date: new Date("2026-12-15") is UTC midnight, which is still the 14th in Brazil. */
export const localDay = (day: string): Date => new Date(`${day}T00:00:00`);

/** Who the link is for, as one line: contact name and/or free text. */
export function recipientText(b: Pick<ShareBundleView, "recipient_name" | "recipient_label">): string {
  return [b.recipient_name, b.recipient_label].filter(Boolean).join(" · ");
}

export type DeliveryState = "sent" | "opened" | "received" | "expired" | "revoked";

/**
 * Where a link that collects files stands. One that delivered stays
 * "received" after it expires: the list is read to see who still owes files.
 */
export function deliveryState(
  b: Parameters<typeof bundleStatus>[0] & Pick<ShareBundleView, "submission_count">,
  now: number = Date.now(),
): DeliveryState {
  const st = bundleStatus(b, now);
  if (st === "revoked" || st === "archived") return "revoked";
  if (b.submission_count > 0) return "received";
  if (st !== "live") return "expired";
  return b.view_count > 0 ? "opened" : "sent";
}

/** The later of the guest's last opening and last file, if any. */
export function lastActivity(b: Pick<ShareBundleView, "last_access_at" | "last_submission_at">): string | undefined {
  const times = [b.last_access_at, b.last_submission_at].filter((x): x is string => !!x);
  return times.sort((x, y) => Date.parse(y) - Date.parse(x))[0];
}

/** 40960 → "40 KB". Decimal steps of 1024, like a file manager. */
export function fileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 ** 2) return `${Math.round(bytes / 1024)} KB`;
  return `${(bytes / 1024 ** 2).toFixed(1).replace(/\.0$/, "")} MB`;
}

/** A file's short fingerprint: the first 12 hex characters of its SHA-256. */
export const fingerprint = (sha256: string): string => sha256.slice(0, 12);

const UPLOAD_CODES = ["not_xlsx", "has_macros", "has_external_links", "too_large", "limit_reached"];
const UPLOAD_STATUS: Record<number, string> = { 401: "passphrase", 404: "gone", 413: "too_large", 429: "busy", 503: "storage" };

/** The message key (under share.files.error) of a refused upload or download: its code, else its status. */
export function fileErrorKey(e: { status?: number; code?: string }): string {
  const k = e.code && UPLOAD_CODES.includes(e.code) ? e.code : UPLOAD_STATUS[e.status ?? 0] ?? "failed";
  return `share.files.error.${k}`;
}

/** Why a file can't be sent on this link, before any request (the server checks again); "" when it can. */
export function uploadPrecheck(f: { name: string; size: number }, maxBytes?: number): string {
  if (!/\.xlsx$/i.test(f.name)) return fileErrorKey({ code: "not_xlsx" });
  if (maxBytes && f.size > maxBytes) return fileErrorKey({ code: "too_large" });
  return "";
}
