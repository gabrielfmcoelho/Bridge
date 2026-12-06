// Pure rules of the Atlas › Gateway page. No runtime imports: Node runs
// gatewayModel.test.ts directly.

export type Tone = "success" | "info" | "warning" | "accent";

const MODE_TONES: Record<string, Tone> = { token: "success", public: "info", passthrough: "warning", keycloak: "accent" };

/** Colour of a route's mode: an unknown mode reads like passthrough (nothing checks the caller). */
export function modeTone(mode: string): Tone {
  return MODE_TONES[mode] ?? "warning";
}

/** Who can reach a route: no hosts = it answers on every name the gateway serves. */
export function exposure(r: { hosts: string[]; internal: boolean }): "internal" | "public" | "all_hosts" {
  if (r.hosts.length === 0) return "all_hosts";
  return r.internal ? "internal" : "public";
}

// Worst last, as in internal/store/web_route.go.
const LINK_ORDER = ["linked", "no_service", "not_scanned", "unknown_host"] as const;
export type LinkStatus = (typeof LINK_ORDER)[number] | "none";

/** The worst status among the route's web_routes rows; "none" when it has none. */
export function routeLinkStatus(r: { links: { status: string }[] }): LinkStatus {
  let worst = -1;
  for (const l of r.links) worst = Math.max(worst, LINK_ORDER.indexOf(l.status as (typeof LINK_ORDER)[number]));
  return worst < 0 ? "none" : LINK_ORDER[worst];
}

/** Whether "APIs not behind the gateway" can be taken as fact: some gateway
 *  was found and every one had its routes read at its last scan. */
export function gapsReliable(gws: { error?: string; needs_rescan: boolean }[]): boolean {
  return gws.length > 0 && gws.every((g) => !g.error && !g.needs_rescan);
}

// A flagged door is a public one: ranks keep them first even if the rule widens.
const DOOR_RANK: Record<string, number> = { public: 1, not_probed: 2, internal: 3 };

/** Doors around a backend, worst first: flagged, then public, not probed, internal. */
export function sortDoors<T extends { flagged: boolean; exposure: string }>(doors: T[]): T[] {
  const rank = (d: T) => (d.flagged ? 0 : DOOR_RANK[d.exposure] ?? 4);
  return [...doors].sort((a, b) => rank(a) - rank(b));
}

/** The share of a backend's calls that skipped the gateway; null when it had none. */
export function directShare(t: { via_gateway: number; direct: number }): number | null {
  const all = t.via_gateway + t.direct;
  return all === 0 ? null : t.direct / all;
}
