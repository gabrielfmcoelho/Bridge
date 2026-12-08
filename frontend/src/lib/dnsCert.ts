import type { DNSRecord } from "./types";

// ── TLS certificate state for DNS records ──────────────────────────────────
// Pure functions only — no React. Days-left is computed here at read time
// from the stored expiry, so the buckets stay correct between scans.
// matchesCertFilter MUST mirror the `cert` buckets in dnsWhere
// (internal/store/dns.go): the card view filters client-side, the table view
// server-side, and both have to show the same records.

type CertFields = Pick<DNSRecord, "has_https" | "cert_expires_at" | "cert_error" | "cert_checked_at" | "obs_redirect_error" | "proxy">;

// "redirect": the name's own certificate is fine, but it redirects to another
// host whose certificate isn't — the visitor still gets a browser warning.
export type CertState = "none" | "unscanned" | "unreachable" | "expired" | "critical" | "warning" | "untrusted" | "redirect" | "ok";

const DAY = 86_400_000;

export function certState(d: CertFields, now = Date.now()): CertState {
  if (!d.cert_checked_at) return d.obs_redirect_error ? "redirect" : d.has_https ? "unscanned" : "none";
  if (!d.cert_expires_at) return "unreachable";
  const ms = Date.parse(d.cert_expires_at) - now;
  if (ms < 0) return "expired";
  if (ms < 7 * DAY) return "critical";
  if (ms < 30 * DAY) return "warning";
  if (d.cert_error) return "untrusted";
  // Its own problems come first; a sound certificate still fails the visitor here.
  return d.obs_redirect_error ? "redirect" : "ok";
}

/** Badge / indicator tone for a state. */
export function certTone(state: CertState): "success" | "warning" | "danger" | "default" {
  switch (state) {
    case "ok": return "success";
    case "warning":
    case "untrusted":
    case "redirect": return "warning";
    case "critical":
    case "expired":
    case "unreachable": return "danger";
    default: return "default";
  }
}

export function certDaysLeft(expiresAt: string, now = Date.now()): number {
  return Math.floor((Date.parse(expiresAt) - now) / DAY);
}

/** Percent of the certificate's validity window (not_before → expires_at)
 *  still ahead, 0–100; null without both dates. */
export function certValidityPct(d: Pick<DNSRecord, "cert_not_before" | "cert_expires_at">, now = Date.now()): number | null {
  if (!d.cert_expires_at || !d.cert_not_before) return null;
  const end = Date.parse(d.cert_expires_at);
  const span = end - Date.parse(d.cert_not_before);
  return span > 0 ? Math.max(0, Math.min(100, Math.round(((end - now) / span) * 100))) : null;
}

function expiresWithin(d: CertFields, days: number, now: number): boolean {
  if (!d.cert_expires_at) return false;
  const exp = Date.parse(d.cert_expires_at);
  return exp >= now && exp < now + days * DAY;
}

/** A certificate problem the TLS-error count and filter take: the name's own
 *  or its redirect's. An sslip.io name spells an internal address, which no
 *  public CA signs, so its error is expected and left out — the card still
 *  shows it. Mirrors cert=error in dnsWhere and certError in dnsInsights. */
export function certFailing(d: CertFields): boolean {
  return (!!d.cert_error || !!d.obs_redirect_error) && d.proxy !== "sslip.io";
}

/** filter ∈ "" | expired | 7 | 30 | error | unscanned — "30" includes the 7-day ones. */
export function matchesCertFilter(d: CertFields, filter: string, now = Date.now()): boolean {
  switch (filter) {
    case "expired": return !!d.cert_expires_at && Date.parse(d.cert_expires_at) < now;
    case "7": return expiresWithin(d, 7, now);
    case "30": return expiresWithin(d, 30, now);
    case "error": return certFailing(d);
    case "unscanned": return d.has_https && !d.cert_checked_at;
    default: return true;
  }
}

/** Sort by expiry with records that have none last, in both directions. */
export function compareCertExpiry(a: CertFields, b: CertFields, dir: "asc" | "desc"): number {
  const x = a.cert_expires_at ? Date.parse(a.cert_expires_at) : null;
  const y = b.cert_expires_at ? Date.parse(b.cert_expires_at) : null;
  if (x === null || y === null) return x === y ? 0 : x === null ? 1 : -1;
  return dir === "desc" ? y - x : x - y;
}
