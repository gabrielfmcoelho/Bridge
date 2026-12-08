// Mock transport layer — catch-all dispatcher for every /mock/api/* request.
//
// Mounted at /mock (not /api/mock): next.config.ts rewrites "/api/:path*" to
// the Go backend BEFORE dynamic routes resolve, so anything under /api/mock
// would be silently proxied away instead of hitting this file. Do not move
// this route under src/app/api/.
//
// This file is disposable — it (and everything under src/mocks/ and
// src/app/mock/) is deleted the day the real Go backend lands, and the one
// line in src/lib/api.ts that points at it reverts. Favor obviousness over
// cleverness here; nothing here is meant to outlive this phase.
import { NextRequest } from "next/server";
import { canTransition } from "@/lib/requests";
import { extractJSON, coerceToSchema, coercePriority } from "@/lib/aiDraft";
import type {
  Offering, ServiceRequest, RequestEvent, RequestStatus, CatalogHit, AssetGrantsInput,
  Host, Service, DNSRecord, DNSProxyAlias, Project, ApiCatalog, ExternalTool, Database, OSUpdateRun, OSUpdateResult, ReleaseReport, RiskWarning, WebRoute,
  Gateway, GatewayRoute, GatewayGaps, Backend, BackendTraffic, Door,
  VulnFinding, DependencyDetail, DependencyGroup,
  ShareBundleView, ShareBundleAccessEntry, ShareFile, ShareSubmission, SubmissionReceipt, SubmissionStatus,
  ShareItemInput, IssuesSelector, BundleBacklog, BundleTopology,
} from "@/lib/types";
import {
  db, resetDB, currentUser, switchUser, requestVisible, abilitiesForRequest,
  hydrateRequest, paginate, projectResponsible, projectVisible,
} from "@/mocks/db";
import { sharedBacklog, backlogStatusesValid } from "@/mocks/scope";

export const dynamic = "force-dynamic";

// Single named constant so latency can be dialed to 0 for fast test runs.
const LATENCY_MS = 150;
const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

const mockOSRuns: OSUpdateRun[] = [];
// Background scans: the run as created, when it started, when it was cancelled.
const mockScans: { run: OSUpdateRun; started: number; cancelled?: number }[] = [];
const MOCK_SCAN_HOST_MS = 2000;

/** A scan run as of now: each host takes MOCK_SCAN_HOST_MS, concurrency at a
 * time; one in seven fails; a cancel skips the hosts not started by then. */
function scanView(m: (typeof mockScans)[number]): OSUpdateRun {
  const elapsed = Date.now() - m.started;
  const results = (m.run.results ?? []).map((x, i): OSUpdateResult => {
    const start = Math.floor(i / m.run.concurrency) * MOCK_SCAN_HOST_MS;
    if (m.cancelled !== undefined && start >= m.cancelled - m.started) return { ...x, status: "skipped", reason: "cancelled" };
    if (elapsed < start) return x;
    if (elapsed < start + MOCK_SCAN_HOST_MS) return { ...x, status: "running" };
    return x.host_id % 7 === 0
      ? { ...x, status: "failed", reason: "SSH connect: dial tcp 10.0.0.9:22: i/o timeout" }
      : { ...x, status: "success", os_after: x.os_before,
        output: JSON.stringify({ scan_saved: true, web_dns: { names: 2, created: 0, linked: 1, service_links: 1, unresolved: 0, trashed: 0 } }) };
  });
  const counts: OSUpdateRun["counts"] = {};
  for (const x of results) counts[x.status] = (counts[x.status] ?? 0) + 1;
  const busy = results.some((x) => x.status === "pending" || x.status === "running");
  return { ...m.run, results, counts, status: busy ? "running" : m.cancelled !== undefined ? "cancelled" : "done" };
}
// Host backup profiles (host id → own paths; absent list = inherit).
// Web routes for dev:mock: srv-sga-web01's nginx fronting portal.sead.pi.gov.br,
// one route per status the UI shows.
function mockWebRoutes(): WebRoute[] {
  const proxy = db.hosts.find((h) => h.id === 2);
  if (!proxy) return [];
  const row = (path: string, target: string, port: number, status: WebRoute["status"], hostId?: number, serviceId?: number): WebRoute => {
    const h = db.hosts.find((x) => x.id === hostId);
    const s = db.services.find((x) => x.id === serviceId);
    return {
      proxy_host_id: proxy.id, proxy_host_slug: proxy.oficial_slug, proxy_host_name: proxy.nickname,
      server_name: "portal.sead.pi.gov.br", dns_id: 1, domain: "portal.sead.pi.gov.br", path, target,
      target_addr: target.replace(/^\w+:\/\//, "").split(":")[0], target_port: port,
      target_host_id: h?.id, target_host_slug: h?.oficial_slug, target_host_name: h?.nickname,
      target_service_id: s?.id, target_service_name: s?.nickname, status,
    };
  };
  return [
    row("/api", "10.0.0.15:8080", 8080, "linked", 5, 3),
    row("/bi", "10.0.0.99:8080", 8080, "unknown_host"),
    row("/metrics", "http://10.0.0.18:9090", 9090, "no_service", 3),
    row("/relatorios", "10.0.0.16:8180", 8180, "not_scanned", 4),
  ];
}

// The gateway's route reading in the mock: POST /mock/api/__gateway
// {"state": "needs_rescan" | "error"} makes its routes unread, {"state": "ok"} reads them.
// ponytail: module memory, not reset by __reset.
let mockGatewayState: "ok" | "needs_rescan" | "error" = "ok";

// The SEAD gateway as its latest scan reads it: a token route fronting the
// Gestor API, its public openapi.json, a passthrough, a hand-made route with no
// hosts and Keycloak's token endpoint, one link status each.
function mockGateways(): Gateway[] {
  const gw = db.hosts.find((h) => h.id === 6);
  if (!gw) return [];
  if (mockGatewayState !== "ok") {
    return [{
      host_id: gw.id, host_slug: gw.oficial_slug, host_name: gw.nickname, address: gw.hostname,
      scanned_at: new Date(Date.now() - 3 * 3_600_000).toISOString(), version: "3.13.0", routes: [],
      needs_rescan: mockGatewayState === "needs_rescan", error: mockGatewayState === "error" ? "Control API did not answer" : undefined,
    }];
  }
  const api = db.apiCatalogs.find((a) => a.id === 3);
  const link = (serverName: string, path: string, target: string, status: WebRoute["status"], hostId?: number, serviceId?: number): WebRoute => {
    const h = db.hosts.find((x) => x.id === hostId);
    const s = db.services.find((x) => x.id === serviceId);
    const [addr, port] = target.replace(/^\w+:\/\//, "").split(":");
    return {
      proxy_host_id: gw.id, proxy_host_slug: gw.oficial_slug, proxy_host_name: gw.nickname, server_name: serverName, path, target,
      target_addr: addr, target_port: Number(port), target_host_id: h?.id, target_host_slug: h?.oficial_slug, target_host_name: h?.nickname,
      target_service_id: s?.id, target_service_name: s?.nickname, status,
    };
  };
  const route = (o: Partial<GatewayRoute> & Pick<GatewayRoute, "id" | "uris" | "path" | "mode" | "targets">): GatewayRoute => ({
    hosts: ["api.sead.pi.gov.br"], plugins: [], managed: true, internal: false, links: [], ...o,
  });
  const gestor = "http://api-gestor.10.0.122.91.sslip.io:80";
  return [{
    host_id: gw.id, host_slug: gw.oficial_slug, host_name: gw.nickname, address: gw.hostname,
    scanned_at: new Date(Date.now() - 3 * 3_600_000).toISOString(), version: "3.13.0", needs_rescan: false,
    routes: [
      route({ id: "gestor", name: "gestor", uris: ["/gestor", "/gestor/*"], path: "/gestor", mode: "token", targets: [gestor],
        plugins: ["openid-connect", "proxy-rewrite"], api_id: api?.id, api_name: api?.name,
        links: [link("api.sead.pi.gov.br", "/gestor/*", gestor, "linked", 5, 3)] }),
      route({ id: "gestor-openapi", uris: ["/gestor/openapi.json"], path: "/gestor/openapi.json", mode: "public", targets: [gestor],
        plugins: ["proxy-rewrite"], links: [link("api.sead.pi.gov.br", "/gestor/openapi.json", gestor, "linked", 5, 3)] }),
      route({ id: "bridge", name: "bridge", uris: ["/bridge/*"], path: "/bridge", mode: "passthrough", targets: ["http://10.0.122.95:8080"],
        plugins: ["proxy-rewrite"], links: [link("api.sead.pi.gov.br", "/bridge/*", "http://10.0.122.95:8080", "no_service", 4)] }),
      route({ id: "512779934476911347", uris: ["/legado/*"], path: "/legado", mode: "passthrough", hosts: [], managed: false,
        targets: ["http://10.0.0.99:8080"], links: [link("", "/legado/*", "http://10.0.0.99:8080", "unknown_host")] }),
      route({ id: "realm-token", name: "realm-token", uris: ["/realms/apis/protocol/openid-connect/token"], hosts: ["10.0.122.89"], internal: true,
        path: "/realms/apis/protocol/openid-connect/token", mode: "keycloak", targets: ["http://keycloak:8080"], plugins: ["limit-count"] }),
      route({ id: "portal", name: "portal", uris: ["/portal/*"], path: "/portal", mode: "passthrough", targets: ["http://srv-sga-web01.exemplo.internal:8080"],
        plugins: ["proxy-rewrite"], links: [link("api.sead.pi.gov.br", "/portal/*", "http://srv-sga-web01.exemplo.internal:8080", "linked", 2, 2)] }),
    ],
  }];
}

// The doors around each mock backend (service.LoadBypass), by target service:
// every kind and exposure once.
const MOCK_DOORS: Record<number, Door[]> = {
  3: [
    { kind: "dns", name: "chamados.sead.pi.gov.br", exposure: "public", flagged: true, dns_id: 2 },
    { kind: "proxy", name: "gestor.sead.pi.gov.br", exposure: "not_probed", flagged: false, proxy_host_id: 99, proxy_host_name: "SAPDEV-API-KONG01", proxy_service_name: "kong" },
    { kind: "origin", name: "api-gestor.10.0.122.91.sslip.io", exposure: "internal", flagged: false },
  ],
  2: [
    { kind: "dns", name: "portal.sead.pi.gov.br", exposure: "public", flagged: true, dns_id: 1 },
    { kind: "catalog", name: "servidor.pi.gov.br", exposure: "not_probed", flagged: false, url: "https://servidor.pi.gov.br/api/v1" },
  ],
};

// One backend per route and target service; a route the scan linked to no service has none.
function mockBypass(): Backend[] {
  return mockGateways().flatMap((g) => g.routes).map((r) => {
    const l = r.links.find((x) => x.target_service_id);
    const base = { route_id: r.id, path: r.path, mode: r.mode };
    return l?.target_service_id
      ? { ...base, target_host_id: l.target_host_id, target_service_id: l.target_service_id, target_service_name: l.target_service_name, doors: MOCK_DOORS[l.target_service_id] ?? [] }
      : { ...base, doors: [], reason: "target_not_resolved" as const };
  });
}

// SigNoz in the mock: POST /mock/api/__signoz {"enabled": false} turns it off.
// ponytail: module memory, not reset by __reset.
let mockSignoz = true;

// Traffic per distinct target service (service.LoadTraffic), k = days in the window.
// chamados-api's host runs a traced Traefik; the portal's (legacy) does not.
function mockTraffic(k: number): BackendTraffic[] {
  const web = db.hosts.find((h) => h.id === 2);
  const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString();
  return [
    { route_id: "gestor", path: "/gestor", target_service_id: 3, domains: ["chamados.sead.pi.gov.br"], observed: true, via_gateway: 120 * k, direct: 30 * k,
      callers: [
        { addr: "203.0.113.24", count: 18 * k, last_seen: ago(12), paths: ["/chamados", "/chamados/1042"] },
        { addr: web?.hostname ?? "", count: 12 * k, last_seen: ago(95), paths: ["/chamados/abertos"], host_id: web?.id, host_slug: web?.oficial_slug, host_name: web?.nickname },
      ] },
    { route_id: "portal", path: "/portal", target_service_id: 2, domains: ["portal.sead.pi.gov.br"], observed: false, via_gateway: 0, direct: 0, callers: [] },
  ];
}

const mockProfiles = new Map<number, { include?: string[]; exclude?: string[] }>();
// Pinned SSH host keys by host id: the first two hosts share a cloned template's key.
const mockHostKeys = new Map<number, { fingerprint: string; key_type: string; pinned_at: string }>([
  [1, { fingerprint: "SHA256:q0dBV3Kp6T7Yx1o9mN2cZ8uR4eF5sH7jL0aW3vX9bQk", key_type: "ecdsa-sha2-nistp256", pinned_at: "2026-11-10T14:02:00Z" }],
  [2, { fingerprint: "SHA256:q0dBV3Kp6T7Yx1o9mN2cZ8uR4eF5sH7jL0aW3vX9bQk", key_type: "ecdsa-sha2-nistp256", pinned_at: "2026-11-11T09:30:00Z" }],
  [3, { fingerprint: "SHA256:Zt4hE1yW8pQ2nB6vK0cM5sJ9xR3aL7uD1fG4oT8iVw0", key_type: "ssh-ed25519", pinned_at: "2026-11-12T18:45:00Z" }],
]);
const MOCK_BACKUP_DEFAULTS = { prefix: "bridge/os-backups", include: ["/"], exclude: ["/tmp", "/var/cache", "/var/lib/docker"], retention_days: 30 };
// A scan with what the backup preview reads: filesystems, a host database,
// containers and a big file.
// SAPASP-CONCURSO before its release: what the scan's release probe found.
const MOCK_RISK_WARNINGS: RiskWarning[] = [
  { code: "foreign_packages", count: 2, detail: "libssl1.1 1.1.1f-1ubuntu2.20, php8.2-cli 8.2.6-1+ubuntu18.04.1+deb.sury.org+1" },
  { code: "modified_conffiles", count: 1, detail: "/etc/proftpd/proftpd.conf" },
  { code: "php_handler_missing", count: 1, detail: "/home/sasc/fcgi-bin/php7.2.fcgi → /usr/bin/php-cgi7.2" },
  { code: "vhost_port_unlistened", count: 1, detail: "sasc.example.gov.br:444" },
];
// What the mock release (which fails like run #8 did) leaves behind, and
// what the repair after it does.
const mockReport = (kind: OSUpdateRun["kind"]): ReleaseReport => {
  const release = kind === "release";
  return {
    ...(release ? {
      warnings_before: MOCK_RISK_WARNINGS,
      dpkg_errors: ["proftpd-core: installed proftpd-core package post-installation script subprocess returned error exit status 1"],
      new_failed_units: ["fail2ban.service", "logrotate.service"],
      stopped_services: ["fail2ban.service"],
      new_dist_files: ["/etc/proftpd/modules.conf.ucf-dist", "/etc/proftpd/proftpd.conf.ucf-dist"],
      lost_php_handlers: ["/home/sasc/fcgi-bin/php7.2.fcgi → /usr/bin/php-cgi7.2"],
    } : {}),
    sites: [
      { name: "portal.example.gov.br", before: 200, after: 200 },
      { name: "sasc.example.gov.br", before: 302, after: release ? 200 : 302, ...(release ? { error: "Deprecated", broken: true } : {}) },
      ...(release ? [{ name: "concurso.example.gov.br", before: 200, after: 0, broken: true }] : []),
    ],
    ...(kind === "repair" ? {
      unit_restarts: [{ unit: "fail2ban.service", ok: true }, { unit: "logrotate.service", ok: false }],
      dist_files: [{ path: "/etc/proftpd/modules.conf.ucf-dist", changed: 4 }, { path: "/etc/proftpd/proftpd.conf.ucf-dist", changed: 12 }],
    } : {}),
  };
};
// A host whose latest release or repair run is a (failed) release: its scan
// shows what the release left, so the Manutenção tab offers a repair.
const brokenByRelease = (hostId: number) =>
  mockOSRuns.find((r) => (r.kind === "release" || r.kind === "repair") && r.results?.some((x) => x.host_id === hostId))?.kind === "release";
const MOCK_BROKEN = { dpkg_broken: ["proftpd-core"], failed_units: ["fail2ban.service", "logrotate.service", "user@1000.service"],
  pending_dist_files: ["/etc/proftpd/modules.conf.ucf-dist", "/etc/proftpd/proftpd.conf.ucf-dist"] };
const MOCK_BROKEN_WARNINGS: RiskWarning[] = [
  { code: "dpkg_broken", count: 1, detail: "proftpd-core" },
  { code: "pending_dist_files", count: 2, detail: MOCK_BROKEN.pending_dist_files.join(", ") },
  { code: "failed_units", count: 3, detail: MOCK_BROKEN.failed_units.join(", ") },
];
const mockScan = (h: { id: number; nickname: string; os?: { pretty?: string; arch?: string } }) => JSON.stringify({
  os: h.os?.pretty ?? "", kernel: "6.8.0-45-generic", arch: h.os?.arch ?? "x86_64",
  filesystems: [
    { mount: "/", device: "/dev/sda1", fstype: "ext4", size_bytes: 53_687_091_200, used_bytes: 21_474_836_480, avail_bytes: 32_212_254_720, used_pct: 40 },
    { mount: "/data", device: "/dev/sdb1", fstype: "ext4", size_bytes: 214_748_364_800, used_bytes: 128_849_018_880, avail_bytes: 85_899_345_920, used_pct: 60, errors: 7419, errors_since: 1755572400 },
    { mount: "/mnt/arquivos", device: "nas:/arquivos", fstype: "nfs4", size_bytes: 0, used_bytes: 0, avail_bytes: 0, used_pct: 0, network: true },
  ],
  service_inventory: [{ name: "postgresql", label: "PostgreSQL", kind: "database", host_running: true }],
  parsed_containers: [{ id: "a1", name: "web", image: "nginx:1.25", status: "Up 3 days", ports: "80/tcp" }],
  // srv-sga-web01 runs a Kong node (the web routes fixture's proxy).
  web_servers: h.nickname !== "srv-sga-web01" ? undefined : [{ kind: "kong",
    kong: { prefix: "/usr/local/kong", version: "2.8.1", database: "postgres", db_host: "10.0.0.30", db_port: 5432, db_reachable: true,
      connections_active: 17, total_requests: 482113, proxy_ports: [80, 443], admin_ports: [8001, 8444], services: 4, routes: 4,
      upstreams: [{ name: "chamados-upstream", targets: [{ target: "10.0.0.15:8080", health: "HEALTHY" }, { target: "10.0.0.16:8080", health: "UNHEALTHY" }] }] },
    sites: [{ names: ["portal.sead.pi.gov.br"], listen: [80, 443], tls: true,
      locations: [{ path: "/api", proxy: ["http://10.0.0.15:8080", "http://10.0.0.16:8080"] }, { path: "/bi", proxy: ["http://10.0.0.99:8080"] }] }] },
    { kind: "nginx", sites: [{ names: ["intranet.sead.pi.gov.br"], listen: [8080], root: "/var/www/intranet/public" }] }],
  // Deep facts of a background scan: the portal's traffic and the intranet's code
  // ride on their site rows; the retired site's traffic keeps its own card.
  deep_facts: h.nickname !== "srv-sga-web01" ? undefined : {
    sites: [
      { site: "portal.sead.pi.gov.br", server: "nginx", requests: 96_420, days: 30, per_day: 3214, status_2xx: 90_100, status_3xx: 3_200, status_4xx: 2_900, status_5xx: 220, human: 71_000, bot: 25_420 },
      { site: "legado.sead.pi.gov.br", server: "nginx", requests: 0 },
    ],
    code: [{ docroot: "/var/www/intranet", apps: [{ framework: "laravel", version: "10.48" }], newest_mtime: 1_760_623_643 }],
    patch: { manager: "apt", last_index_update: 1_794_961_885, auto_updates: "unattended-upgrades", auto_updates_on: true, upgradable: 111 },
  },
  resource_top: { top_disk: [{ path: "/data/dumps/full.sql", size_bytes: 3_221_225_472 }] },
  release_risks: { foreign_count: 2, foreign_packages: ["libssl1.1 1.1.1f-1ubuntu2.20", "php8.2-cli 8.2.6-1+ubuntu18.04.1+deb.sury.org+1"],
    modified_conffiles: ["/etc/proftpd/proftpd.conf"], apache_listen: [80, 443],
    php_handlers: [{ source: "/etc/apache2/sites-enabled/sasc.conf:5", dir: "/home/sasc/public_html", kind: "fcgi",
      target: "/home/sasc/fcgi-bin/php7.2.fcgi", runs: "/usr/bin/php-cgi7.2", version: "7.2", state: "missing" }],
    ...(brokenByRelease(h.id) ? { ...MOCK_BROKEN, warnings: [...MOCK_BROKEN_WARNINGS, ...MOCK_RISK_WARNINGS] } : { warnings: MOCK_RISK_WARNINGS }) },
});
const profileView = (hostId: number) => {
  const p = mockProfiles.get(hostId) ?? {};
  return { profile: { host_id: hostId, include: p.include ?? null, exclude: p.exclude ?? null },
    defaults: MOCK_BACKUP_DEFAULTS,
    effective: { include: p.include ?? MOCK_BACKUP_DEFAULTS.include, exclude: p.exclude ?? MOCK_BACKUP_DEFAULTS.exclude } };
};

// The Vulnerabilidades tab of one host (srv-ntgd-backup01, id 4): software
// with CVEs on the host and in a container, an end-of-life OS, and findings
// from the scanners. Just enough to read the tab; nothing is editable.
const MOCK_VULN_HOST = 4;
const mockNow = new Date().toISOString();
const mkFinding = (o: Partial<VulnFinding> & Pick<VulnFinding, "id" | "source" | "title" | "severity">): VulnFinding => ({
  cve: "", cvss: null, cwe: "", scanner: o.source, target: "srv-ntgd-backup01", vm_hint: "", evidence: "", risk: "", remediation: "",
  reference: "", known_exploited: false, status: "open", status_note: "", status_by: null, issue_id: null, glpi_ticket_id: null,
  glpi_ticket_url: "", first_seen_at: mockNow, last_seen_at: mockNow, resolved_at: null, links: [], ...o,
});
const mkDep = (o: Partial<DependencyDetail> & Pick<DependencyDetail, "id" | "kind" | "name" | "version">): DependencyDetail => ({
  host_id: MOCK_VULN_HOST, host_nickname: "srv-ntgd-backup01", host_slug: "srv-ntgd-backup01", service_id: null, container: "", image: "", image_id: "",
  version_source: "package", lookup: "", ecosystem: "", lookup_name: o.name, lookup_version: o.version, eol_product: "", cve_count: o.vulns?.length ?? 0,
  max_severity: o.vulns?.[0]?.severity ?? "", eol: false, eol_date: "", evaluated_at: mockNow, first_seen_at: mockNow, last_seen_at: mockNow,
  vulns: [], findings: [], ...o,
});
const NGINX_CVE = { id: "CVE-2021-23017", severity: "critical" as const, cvss: 9.4, summary: "Off-by-one in the nginx resolver lets a forged DNS answer overwrite memory.", fixed: "1.20.1", source: "nvd" as const };
const MOCK_DEPS: DependencyDetail[] = [
  mkDep({ id: 9001, kind: "package", name: "openssl", version: "1.1.1-1ubuntu2.1~18.04.23", lookup: "osv", ecosystem: "Ubuntu:18.04",
    vulns: [
      { id: "CVE-2023-0286", osv_id: "UBUNTU-CVE-2023-0286", severity: "high", cvss: 7.4, summary: "X.400 address type confusion in X.509 GeneralName.", fixed: "1.1.1-1ubuntu2.1~18.04.21+esm1", source: "osv" },
      { id: "CVE-2022-4304", osv_id: "UBUNTU-CVE-2022-4304", severity: "medium", cvss: 5.9, summary: "Timing oracle in RSA decryption.", fixed: "1.1.1-1ubuntu2.1~18.04.21+esm1", source: "osv" },
    ],
    findings: [
      mkFinding({ id: 9101, source: "inventory", title: "CVE-2023-0286 openssl 1.1.1-1ubuntu2.1~18.04.23", severity: "high", cve: "CVE-2023-0286" }),
      mkFinding({ id: 9102, source: "inventory", title: "CVE-2022-4304 openssl 1.1.1-1ubuntu2.1~18.04.23", severity: "medium", cve: "CVE-2022-4304", status: "accepted" }),
    ] }),
  mkDep({ id: 9002, kind: "runtime", name: "nginx", version: "1.14.0", version_source: "probe", lookup: "nvd", vulns: [NGINX_CVE],
    findings: [mkFinding({ id: 9103, source: "inventory", title: "CVE-2021-23017 nginx 1.14.0", severity: "critical", cve: "CVE-2021-23017" })] }),
  mkDep({ id: 9003, kind: "runtime", name: "nginx", version: "1.14.0", version_source: "image_env", lookup: "nvd", container: "proxy", image: "nginx:1.14", vulns: [NGINX_CVE],
    findings: [mkFinding({ id: 9104, source: "inventory", title: "CVE-2021-23017 nginx 1.14.0", severity: "critical", cve: "CVE-2021-23017", target: "srv-ntgd-backup01 · proxy" })] }),
  // Four installations of one version: past the "open them all" limit of the list.
  ...[9006, 9007].map((id, i) => mkDep({ id, kind: "runtime", name: "nginx", version: "1.14.0", version_source: "image_env", lookup: "nvd",
    container: `proxy-${i + 2}`, image: "nginx:1.14", vulns: [NGINX_CVE],
    findings: [mkFinding({ id: id + 100, source: "inventory", title: "CVE-2021-23017 nginx 1.14.0", severity: "critical", cve: "CVE-2021-23017", target: `srv-ntgd-backup01 · proxy-${i + 2}`, status: i ? "accepted" : "open" })] })),
  mkDep({ id: 9004, kind: "os", name: "ubuntu", version: "18.04", version_source: "os_release", eol: true, eol_date: "2023-05-31", eol_product: "ubuntu" }),
  mkDep({ id: 9005, kind: "package", name: "bash", version: "4.4.18-2ubuntu1.3", lookup: "osv", ecosystem: "Ubuntu:18.04" }),
];
const MOCK_FINDINGS: VulnFinding[] = [
  ...MOCK_DEPS.flatMap((d) => d.findings),
  mkFinding({ id: 9201, source: "etipi", title: "Cabeçalho X-Frame-Options ausente", severity: "medium", scanner: "zap", target: "https://backup.exemplo.pi.gov.br", via: "dns:backup.exemplo.pi.gov.br" }),
  mkFinding({ id: 9202, source: "wazuh", title: "CVE-2024-6387 openssh-server", severity: "high", cve: "CVE-2024-6387", scanner: "wazuh", known_exploited: true }),
  mkFinding({ id: 9203, source: "etipi", title: "TLS 1.0 habilitado", severity: "low", scanner: "nmap", target: "backup.exemplo.pi.gov.br:443", status: "resolved", resolved_at: mockNow }),
];
const SEVERITY_ORDER = ["", "info", "low", "medium", "high", "critical"];

function json(body: unknown, status = 200): Response {
  return Response.json(body, { status });
}

function notFound(error: string): Response {
  return json({ error }, 404);
}

async function readJSON<T>(request: NextRequest): Promise<T> {
  return (await request.json().catch(() => ({}))) as T;
}

// ── Share files (templates out, workbooks back) ─────────────────────────
type MockBundle = (typeof db.shareBundles)[number];

/** A bundle as the API lists it: no token or passphrase, its received files counted. */
// eslint-disable-next-line @typescript-eslint/no-unused-vars
function bundleView({ token, passphrase, ...b }: MockBundle): ShareBundleView {
  const received = db.shareSubmissions.filter((s) => s.bundle_id === b.id).map((s) => s.received_at).sort();
  return { ...b, submission_count: received.length, last_submission_at: received.at(-1) };
}

/** What the guest sees of a file it sent: never its status. */
const receipt = ({ id, filename, size_bytes, sha256, note, received_at }: ShareSubmission): SubmissionReceipt =>
  ({ id, filename, size_bytes, sha256, note, received_at });

const nextId = (rows: { id: number }[]) => Math.max(0, ...rows.map((r) => r.id)) + 1;

/** A stored file as a download. ponytail: the mock keeps no content, so a stub goes out under the real name. */
const attachment = (name: string) => new Response(`mock: ${name}\n`, {
  headers: { "Content-Type": "application/octet-stream", "Content-Disposition": `attachment; filename="${name}"`, "Cache-Control": "no-store" },
});

const sha256Hex = async (f: File) =>
  Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256", await f.arrayBuffer())), (x) => x.toString(16).padStart(2, "0")).join("");

function logShare(bundle_id: number, action: ShareBundleAccessEntry["action"], detail: string, who: { actor_name?: string; remote_ip?: string; used_passphrase?: boolean }) {
  db.shareAccessLog.push({ bundle_id, accessed_at: new Date().toISOString(), remote_ip: who.remote_ip ?? "", user_agent: "", used_passphrase: !!who.used_passphrase, action, detail, actor_name: who.actor_name });
}

// ── A project's backlog on a share link ─────────────────────────────────
const BAD_STATUSES = "statuses must be backlog, todo, in_progress, review or done";

/** A project's board as a link with this filter shows it; null when the project is gone.
 *  ponytail: no 500-item cap here (truncated is never set) — the seeded board has nine. */
function backlogOf(projectId: number, sel: IssuesSelector): BundleBacklog | null {
  const project = db.projects.find((x) => x.id === projectId);
  return project ? { project: project.name, issues: sharedBacklog(db.issues, db.users, projectId, sel) } : null;
}

/** An "issues" item as a link stores it — the project's name as its label, the
 *  filter as its selector — or the refusal: 404 for a project the persona
 *  can't see, 400 for a column the board doesn't have. */
function backlogItem(i: ShareItemInput): MockBundle["items"][number] | Response {
  const project = db.projects.find((x) => x.id === i.ref_id);
  if (!project || !projectVisible(project.id)) return notFound("share bundle item not found");
  if (!backlogStatusesValid(i.issues?.statuses)) return json({ error: BAD_STATUSES }, 400);
  return { type: "issues", ref_id: project.id, label: project.name, selector: JSON.stringify(i.issues ?? {}) };
}

// A "topology" item as the mock stores it, like backlogItem.
function topologyItem(i: ShareItemInput): MockBundle["items"][number] | Response {
  const project = db.projects.find((x) => x.id === i.ref_id);
  if (!project || !projectVisible(project.id)) return notFound("share bundle item not found");
  return { type: "topology", ref_id: project.id, label: project.name, selector: JSON.stringify(i.topology ?? {}) };
}

// What a link shows of a project's topology. ponytail: the project and its
// services on one stand-in host — the mock has no graph; names and relations
// only, the address when asked, as the real read.
function topologyOf(projectId: number, addresses: boolean): BundleTopology | null {
  const project = db.projects.find((x) => x.id === projectId);
  if (!project) return null;
  const services = db.services.filter((sv) => sv.project_id === projectId);
  const nodes: BundleTopology["nodes"] = [{ id: `project-${projectId}`, type: "project", label: project.name, status: project.situacao, data: {} }];
  const edges: BundleTopology["edges"] = [];
  if (services.length) nodes.push({ id: "host-1", type: "host", label: "vm-apps-01", status: "active", data: { proxy: "Novo", ...(addresses ? { hostname: "10.0.100.58" } : {}) } });
  for (const sv of services) {
    nodes.push({ id: `service-${sv.id}`, type: "service", label: sv.nickname, data: { manager: "Coolify" } });
    edges.push({ source: `service-${sv.id}`, target: `project-${projectId}`, label: "part of" }, { source: `service-${sv.id}`, target: "host-1", label: "runs on" });
  }
  return { project_id: projectId, project: project.name, nodes, edges };
}

// Wrong passphrases per bundle: the tenth locks the link for 15 minutes (429).
// ponytail: module memory, not reset by __reset.
const mockPassFails = new Map<number, { n: number; until: number }>();

// ── CatalogHit builders (GET /api/catalog/search) ───────────────────────

function textMatch(q: string, fields: (string | null | undefined)[]): boolean {
  if (!q) return true;
  const needle = q.toLowerCase();
  return fields.some((f) => (f ?? "").toLowerCase().includes(needle));
}

const offeringHit = (o: Offering): CatalogHit => ({
  kind: "offering", asset_type: "", id: o.id, name: o.name, description: o.description,
  href: `/catalog/${o.slug}`, slug: o.slug,
});
// Which entidade owns each discovery fixture. The real backend derives this
// from asset_entidades grants; the fixtures carry no grants, so the projection
// is stated here instead of left blank — knowing that pg-prod-01 belongs to
// SEAD-PI is exactly what tells a user whether it is *their* duplicate.
//
// ponytail: display-only. The mock does NOT scope discovery results by
// entidade — every persona sees all 25 assets. B7 must apply VisibleExpr per
// UNION branch; this map only proves the column has somewhere to come from.
const ASSET_ENTIDADE: Record<string, string> = {
  "host:1": "SEAD-PI", "host:2": "SGA", "host:3": "ETIPI", "host:4": "NTGD", "host:5": "SGI",
  "service:1": "SEAD-PI", "service:2": "SEAD-PI", "service:3": "SGI", "service:4": "ETIPI",
  "service:5": "ETIPI", "service:6": "SEAD-PI", "service:7": "SGI", "service:8": "SEAD-PI",
  "service:9": "ETIPI", "service:10": "ETIPI",
  "dns:1": "SEAD-PI", "dns:2": "SGI", "dns:3": "GovPI", "dns:4": "SEAD-PI",
  "project:1": "SEAD-PI", "project:2": "SGI", "project:3": "ETIPI",
  "api_catalog:1": "SEAD-PI", "api_catalog:2": "SGI",
  "tool:1": "ETIPI",
};
const entidadeOf = (assetType: string, id: number) => ASSET_ENTIDADE[`${assetType}:${id}`];

// `detail` is the one type-specific fact each asset contributes to the shared
// discovery table — the FQDN for a host, stack and port for a service, spec
// version for an API. Everything else about the row is type-agnostic.
const hostHit = (h: Host): CatalogHit => ({
  kind: "asset", asset_type: "host", id: h.id, name: h.nickname, description: h.description,
  detail: h.hostname,
  entidade_name: entidadeOf("host", h.id),
  href: `/hosts/${h.oficial_slug}`,
});
const serviceHit = (s: Service): CatalogHit => ({
  kind: "asset", asset_type: "service", id: s.id, name: s.nickname, description: s.description,
  detail: [s.technology_stack, s.port && `:${s.port}`].filter(Boolean).join(" · "),
  entidade_name: entidadeOf("service", s.id),
  href: `/services/${s.id}`,
});
const dnsHit = (d: DNSRecord): CatalogHit => ({
  kind: "asset", asset_type: "dns", id: d.id, name: d.domain, description: d.observacoes,
  detail: d.has_https ? "HTTPS" : "HTTP",
  entidade_name: entidadeOf("dns", d.id),
  href: `/dns/${d.id}`,
});
const projectHit = (p: Project): CatalogHit => ({
  kind: "asset", asset_type: "project", id: p.id, name: p.name, description: p.description,
  detail: p.setor_responsavel,
  entidade_name: entidadeOf("project", p.id),
  href: `/projects/${p.id}`,
});
const apiCatalogHit = (a: ApiCatalog): CatalogHit => ({
  kind: "asset", asset_type: "api_catalog", id: a.id, name: a.name, description: a.description,
  detail: a.spec_version,
  entidade_name: entidadeOf("api_catalog", a.id),
  href: `/atlas/apis/${a.id}`,
});
const toolHit = (t: ExternalTool): CatalogHit => ({
  kind: "asset", asset_type: "tool", id: t.id, name: t.name, description: t.description,
  detail: t.url ? new URL(t.url).host : "",
  entidade_name: entidadeOf("tool", t.id),
  href: "/tools",
});

// Sorting runs over the whole matched set, before paginate() slices it — a
// table that reorders only the rows already on screen tells the user something
// false about the rest. B7's UNION ALL needs the same ORDER BY.
const HIT_SORT_FIELDS: Record<string, (h: CatalogHit) => string> = {
  name: (h) => h.name,
  asset_type: (h) => h.asset_type,
  detail: (h) => h.detail ?? "",
  entidade_name: (h) => h.entidade_name ?? "",
};

function sortHits(hits: CatalogHit[], sort: string | null, dir: string | null): CatalogHit[] {
  const get = sort ? HIT_SORT_FIELDS[sort] : undefined;
  if (!get) return hits;
  const sorted = [...hits].sort((a, b) => get(a).localeCompare(get(b), "pt-BR", { sensitivity: "base" }));
  return dir === "desc" ? sorted.reverse() : sorted;
}

function searchCatalog(q: string, kind: string): CatalogHit[] {
  const hits: CatalogHit[] = [];
  // Assets are pushed FIRST, before offerings. paginate() slices this flat
  // array, so whichever group leads is the one guaranteed a place on page 1 —
  // and the page exists to show you what already runs before you request a
  // duplicate. A broad query matching every offering must not be able to push
  // pg-prod-01 onto page 2. This mirrors the constraint the plan puts on B7's
  // UNION ALL; the client re-groups for display either way (CatalogSearch.tsx:95).
  //
  // The catalog page asks for each group by kind in its own request, so it
  // never depends on how one mixed page happens to be sliced.
  if (kind !== "offering") {
    hits.push(...db.hosts.filter((h) => textMatch(q, [h.nickname, h.hostname, h.description])).map(hostHit));
    hits.push(...db.services.filter((s) => textMatch(q, [s.nickname, s.description, s.technology_stack])).map(serviceHit));
    hits.push(...db.dns.filter((d) => textMatch(q, [d.domain, d.observacoes])).map(dnsHit));
    hits.push(...db.projects.filter((p) => textMatch(q, [p.name, p.description])).map(projectHit));
    hits.push(...db.apiCatalogs.filter((a) => textMatch(q, [a.name, a.description, a.title])).map(apiCatalogHit));
    hits.push(...db.tools.filter((t) => textMatch(q, [t.name, t.description])).map(toolHit));
  }
  if (kind !== "asset") {
    hits.push(...liveOfferings().filter((o) => o.is_active && textMatch(q, [o.name, o.description, o.category])).map(offeringHit));
  }
  return hits;
}

// ── Request bodies (only what our handlers actually read) ──────────────

type OfferingBody = Partial<Offering> & AssetGrantsInput;
interface CreateRequestBody { offering_id: number; title: string; priority?: string; requester_entidade_id?: number; contact_name?: string; contact_phone?: string; form_data?: Record<string, unknown> }
interface PatchRequestBody { title?: string; priority?: string; form_data?: Record<string, unknown> }
interface TransitionBody {
  to: RequestStatus; note?: string; assignee_user_id?: number;
  fulfilled_asset_type?: string; fulfilled_asset_id?: number;
}
interface CommentBody { body: string }
interface SwitchUserBody { role: "admin" | "editor" | "viewer"; entidade_slug: string }

// GET /api/tags — closes a gap task A4 had to work around (see task-a5-brief.md):
// tagsAPI.list (src/lib/api.ts:716) does `Array.isArray(data) ? data : []`, so
// this must return a bare array, never the {data,meta} list envelope. Static,
// plausible-per-entity-type set; no seed data backs it (no form/inventory
// record actually stores a tags list to read from yet).
const TAGS_BY_TYPE: Record<string, string[]> = {
  host: ["produção", "homologação", "desenvolvimento", "crítico", "monitorado"],
  service: ["api", "banco-de-dados", "cache", "mensageria", "autenticação"],
  dns: ["público", "interno", "cdn", "e-mail"],
  project: ["prioritário", "legado", "modernização"],
};
const ALL_TAGS = Array.from(new Set(Object.values(TAGS_BY_TYPE).flat()));

// ── Offering writes ───────────────────────────────────────────────────────
// Stands in for B5's ~60 lines of server validation and B3's ResolveGrants:
// only known columns are copied (a stray `id` or `created_at` in the body must
// not land), grant inputs are lifted into `entidades`, and the same checks the
// Go handler will make return the same 400/409 so the UI's error path is real.

const REQUEST_TYPES = ["vm", "service", "dns", "api_token", "feature", "account", "support"];
const GLPI_MODES = ["inherit", "never", "always"];

const liveOfferings = () => db.offerings.filter((o) => !o.deleted_at);

/** Same convention as entidades: an empty slug is derived server-side. */
function slugify(name: string): string {
  return name.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
}

function pickDNS(body: Partial<DNSRecord>): Partial<DNSRecord> {
  const keys = ["domain", "has_https", "situacao", "observacoes", "tags", "host_ids", "service_ids", "project_ids"] as const;
  return Object.fromEntries(keys.filter((k) => body[k] !== undefined).map((k) => [k, body[k]]));
}

function pickOffering(body: OfferingBody): Partial<Offering> {
  const out: Partial<Offering> = {};
  for (const k of ["slug", "name", "category", "description", "request_type", "templates", "use_cases",
    "form_schema", "approver_entidade_id", "glpi_mode", "is_active", "sort_order"] as const) {
    if (body[k] !== undefined) (out as Record<string, unknown>)[k] = body[k];
  }
  if (body.creator_entidade_id !== undefined || body.responsible_entidade_ids !== undefined || body.is_global !== undefined) {
    out.entidades = {
      creator_entidade_id: body.creator_entidade_id ?? null,
      responsible_entidade_ids: body.responsible_entidade_ids ?? [],
      is_global: body.is_global ?? false,
    };
  }
  return out;
}

let mockRoutines = { enabled: false, time: "04:00", timezone: "America/Fortaleza", sync_coolify: true, scan_dns: true, scan_hosts: true, last_day: "", last_result: "" };

// ── DNS proxy aliases ─────────────────────────────────────────────────────
// ponytail: module state, not in db — a mock reset keeps the edited list.
let mockProxyAliases: DNSProxyAlias[] = [
  { target: "200.23.153.234", alias: "Antigo" },
  { target: "10.0.100.58", alias: "Novo" },
  { target: "200.23.153.160", alias: "Novo" },
];
// The backend's rule: "sslip.io" for an sslip.io name, else the alias of an
// internal target, else of an external one, else "outros" when there is a
// target at all.
function withProxy(d: DNSRecord): DNSRecord {
  if (/\.sslip\.io\.?(:\d+)?$/i.test(d.domain)) return { ...d, proxy: "sslip.io" };
  const aliasOf = (targets?: string) => mockProxyAliases.find((a) => (targets ?? "").toLowerCase().split(", ").includes(a.target))?.alias;
  return { ...d, proxy: aliasOf(d.obs_target) ?? aliasOf(d.ext_target) ?? (d.ext_target || d.obs_target ? "outros" : "") };
}

// ── DNS certificate scan ──────────────────────────────────────────────────
// Fakes a probe, varied by id so one scan shows every tier: id%3 → 1 valid
// (90d), 2 expiring in 5d, 0 expired. Dates are relative to now; the seed stays
// unscanned so the "Not scanned" state is what a fresh mock shows.
function mockCertScan(d: DNSRecord): DNSRecord {
  const DAY = 86_400_000;
  const now = Date.now();
  const left = [-3, 90, 5][d.id % 3];
  const iso = (ms: number) => new Date(now + ms).toISOString();
  return Object.assign(d, {
    cert_not_before: iso((left - 90) * DAY),
    cert_expires_at: iso(left * DAY),
    cert_issuer: "R11",
    cert_subject: d.domain,
    cert_sans: `${d.domain}, www.${d.domain}`,
    cert_error: left < 0 ? "x509: certificate has expired or is not yet valid" : "",
    cert_checked_at: iso(0),
    // Observation varies on the same id%3: online, no content, offline.
    obs_record_type: "A",
    // Inside view: the new proxy's internal address, or a backend. Outside
    // (what `sshcm dns-external-scan` would post): old proxy, new proxy, an
    // address no alias claims.
    obs_target: ["10.0.122.94", "10.0.100.58", "10.0.122.78"][d.id % 3],
    ext_target: ["200.23.153.234", "200.23.153.160", "200.23.153.236"][d.id % 3],
    ext_observed_at: iso(0),
    obs_http_status: [0, 301, 404][d.id % 3],
    obs_https_status: [0, 200, 503][d.id % 3],
    obs_status: (["offline", "online", "no_content"] as const)[d.id % 3],
    observed_at: iso(0),
  });
}

function validateOffering(o: Offering): Response | null {
  if (!o.name.trim()) return json({ error: "name is required" }, 400);
  if (!REQUEST_TYPES.includes(o.request_type)) return json({ error: `invalid request_type: ${o.request_type}` }, 400);
  if (!GLPI_MODES.includes(o.glpi_mode)) return json({ error: `invalid glpi_mode: ${o.glpi_mode}` }, 400);
  if (!Array.isArray(o.form_schema?.fields)) return json({ error: "form_schema.fields must be an array" }, 400);
  if (liveOfferings().some((x) => x.slug === o.slug && x.id !== o.id)) return json({ error: `slug already in use: ${o.slug}` }, 409);
  return null;
}


// ── AI assist ─────────────────────────────────────────────────────────────
// Bridge already ships an OpenAI-compatible LLM client (internal/integrations/
// llm) whose base URL, model and encrypted API key live in app settings. So the
// mock does NOT hold a key or pick a provider — it forwards to the real Go
// backend and reuses whatever the admin configured. If Go is down or the LLM is
// unconfigured this degrades to 503 and the UI simply hides the affordance.
//
// ponytail: prompt-building and JSON coercion live here because at cutover they
// move to a Go handler verbatim; the browser only ever sends free text.
const GO_API = process.env.API_URL || "http://localhost:8080";

async function goFetch(path: string, init: RequestInit, request: NextRequest): Promise<Response> {
  return fetch(`${GO_API}${path}`, {
    ...init,
    headers: { "Content-Type": "application/json", cookie: request.headers.get("cookie") ?? "", ...(init.headers ?? {}) },
  });
}

// ── Dispatcher ───────────────────────────────────────────────────────────

async function dispatch(method: string, request: NextRequest, segs: string[]): Promise<Response> {
  await delay(LATENCY_MS);
  const p = segs.join("/");
  const qs = request.nextUrl.searchParams;

  // Mock-internal test hooks. Reachable only under this route; nothing under
  // src/components or src/lib may reference them.
  if (method === "POST" && p === "__reset") {
    resetDB();
    return json({ status: "ok" });
  }
  if (method === "POST" && p === "__gateway") {
    const state = (await readJSON<{ state?: string }>(request)).state;
    mockGatewayState = state === "needs_rescan" || state === "error" ? state : "ok";
    return json({ state: mockGatewayState });
  }
  if (method === "POST" && p === "__signoz") {
    mockSignoz = (await readJSON<{ enabled?: boolean }>(request)).enabled !== false;
    return json({ enabled: mockSignoz });
  }
  if (method === "POST" && p === "__user") {
    const body = await readJSON<SwitchUserBody>(request);
    try {
      return json(switchUser(body));
    } catch (err) {
      return json({ error: err instanceof Error ? err.message : "mock: invalid persona" }, 400);
    }
  }

  // ── Shell (mandatory: PageShell redirects to /login without these) ────
  if (method === "GET" && p === "auth/status") {
    return json({
      setup_required: false,
      authenticated: true,
      providers: [{ name: "local", type: "direct", label: "Local", icon: "key", color: "#6366f1" }],
    });
  }
  if (method === "GET" && p === "auth/me") {
    return json(currentUser());
  }
  if (p === "auth/me/home") {
    if (method === "GET") return json(db.homePrefs[currentUser().id] ?? {});
    if (method === "PUT") {
      const body = await readJSON<unknown>(request);
      if (!body || typeof body !== "object" || Array.isArray(body)) return json({ error: "home preferences must be a JSON object" }, 400);
      db.homePrefs[currentUser().id] = body;
      return json(body);
    }
  }
  // Settings › Rotinas. ponytail: module memory; "run now" only stamps an outcome.
  if (p === "settings/routines" || p === "settings/routines/run") {
    if (currentUser().role !== "admin") return json({ error: "forbidden" }, 403);
    if (method === "PUT") {
      const body = await readJSON<Partial<typeof mockRoutines>>(request);
      if (body.time !== undefined && !/^([01]\d|2[0-3]):[0-5]\d$/.test(body.time)) return json({ error: "time must be HH:MM" }, 400);
      mockRoutines = { ...mockRoutines, ...body, last_day: mockRoutines.last_day, last_result: mockRoutines.last_result };
    }
    if (method === "POST") {
      mockRoutines.last_result = `${new Date().toISOString()} DNS: ${db.dns.length} observed; hosts: scan run #1 started over ${db.hosts.length}`;
      return json({ status: "started" }, 202);
    }
    return json(mockRoutines);
  }
  if (method === "GET" && p === "settings/appearance") {
    return json({ app_name: "Bridge", app_color: "#6366f1", app_logo: "" });
  }
  if (method === "GET" && segs[0] === "enums" && segs.length === 2) {
    return json(paginate(db.enums[segs[1]] ?? [], qs.get("page"), qs.get("per_page")));
  }
  if (method === "GET" && p === "entidades") {
    return json(paginate(db.entidades, qs.get("page"), qs.get("per_page")));
  }
  if (method === "GET" && p === "tags") {
    const type = qs.get("type");
    return json(type ? (TAGS_BY_TYPE[type] ?? []) : ALL_TAGS);
  }

  // ── Contacts + share bundles (the /shares page) ─────────────────────
  // Mirrors internal/vault/bundle.go: admins see and act on every bundle, the
  // rest only on their own (others 404); reveal/revoke-all are admin-only.
  // ponytail: create resolves file and backlog items only (other types keep
  // their id as the label) — enough for the project's "Novo envio" and
  // "Compartilhar backlog"; the other share forms talk to the real backend.
  // Edit (details, items, validity) is mocked so /shares can be exercised.
  if (method === "GET" && p === "contacts") return json(paginate(db.contacts, qs.get("page"), qs.get("per_page")));
  // Public routes of the /share/{token} guest page. The passphrase rides
  // percent-encoded in X-Share-Passphrase, never in the URL.
  if (segs[0] === "share-bundle" && segs.length >= 2) {
    const b = db.shareBundles.find((x) => x.token === segs[1]);
    if (!b || b.revoked_at || b.deleted_at) return notFound("share bundle not found");
    const guest = { remote_ip: "127.0.0.1", used_passphrase: !!b.passphrase };
    const fails = mockPassFails.get(b.id) ?? { n: 0, until: 0 };
    if (fails.until > Date.now()) {
      return Response.json({ error: "too many requests; try again later" }, { status: 429, headers: { "Retry-After": String(Math.ceil((fails.until - Date.now()) / 1000)) } });
    }
    const pass = decodeURIComponent(request.headers.get("x-share-passphrase") ?? "");
    if (b.passphrase && pass !== b.passphrase) {
      // ponytail: only a typed passphrase counts here; the real API also counts the page's first, empty try.
      if (pass) {
        mockPassFails.set(b.id, ++fails.n >= 10 ? { n: 0, until: Date.now() + 15 * 60_000 } : fails);
        logShare(b.id, "denied", "passphrase", { remote_ip: guest.remote_ip });
      }
      return json({ error: "passphrase required or incorrect" }, 401);
    }
    const files = b.items.filter((it) => it.type === "file").flatMap((it) => db.shareFiles.filter((f) => f.id === it.ref_id));
    if (method === "GET" && segs[2] === "files" && segs.length === 4) {
      const f = files.find((x) => x.id === Number(segs[3]));
      if (!f) return notFound("share bundle not found");
      logShare(b.id, "file_download", f.filename, guest);
      return attachment(f.filename);
    }
    if (segs[2] === "submissions" && segs.length === 3) {
      const sent = db.shareSubmissions.filter((s) => s.bundle_id === b.id);
      if (method === "GET") {
        return json(paginate(sent.sort((x, y) => y.received_at.localeCompare(x.received_at)).map(receipt), qs.get("page"), qs.get("per_page")));
      }
      if (method === "POST") {
        if (!b.accepts_uploads) return notFound("share bundle not found");
        const form = await request.formData();
        const file = form.get("file");
        if (!(file instanceof File)) return json({ error: "missing file" }, 400);
        const refuse = (status: number, code: string, error: string) => json({ error, code }, status);
        if (file.size > b.upload_max_bytes) return refuse(413, "too_large", "file too large");
        // ponytail: no workbook is parsed here — the file's name stands in for
        // its content ("macro" and "vinculo" in it trigger those refusals).
        if (!/\.xlsx$/i.test(file.name)) return refuse(400, "not_xlsx", "only .xlsx workbooks are accepted");
        if (/macro/i.test(file.name)) return refuse(400, "has_macros", "the workbook contains macros");
        if (/vinculo/i.test(file.name)) return refuse(400, "has_external_links", "the workbook links to other files");
        if (sent.length >= b.upload_max_files) return refuse(409, "limit_reached", "this link has received all the files it accepts");
        const now = Date.now();
        const row: (typeof sent)[number] = {
          bundle_id: b.id, id: nextId(db.shareSubmissions), filename: file.name, size_bytes: file.size, sha256: await sha256Hex(file),
          note: String(form.get("note") ?? "").trim().slice(0, 500), received_at: new Date(now).toISOString(), remote_ip: guest.remote_ip,
          status: "received", status_note: "", purge_after: new Date(now + 60 * 86_400_000).toISOString(), purged: false,
        };
        db.shareSubmissions.push(row);
        logShare(b.id, "upload", row.filename, guest);
        return json(receipt(row), 201);
      }
    }
    if (method !== "GET" || segs.length !== 2) return notFound("share bundle not found");
    // The redeem itself. ponytail: resolves secret items (each as a Keycloak
    // API key with its scopes), files and backlogs (read now, like the real
    // one); api docs and wiki stay empty here.
    const secrets = b.items.filter((it) => it.type === "secret").map((it) => ({
      name: it.label,
      type: "api_key",
      payload: JSON.stringify({ value: "mock-client-secret", client_id: it.label }),
      key: {
        client_id: it.label,
        api_name: "API Servidores",
        api_base_url: "https://gateway.sead.pi.gov.br/servidores",
        rate_limit_per_minute: 60,
        token_url: "https://gateway.sead.pi.gov.br/realms/apis/protocol/openid-connect/token",
        scopes: [
          { name: "servidores:cadastro", kind: "route", description: "Dados cadastrais dos servidores (/api/cadastro)." },
          { name: "servidores:lotacao", kind: "route", description: "Lotação e vínculo atual." },
          { name: "servidores:demo", kind: "modifier", description: "Anonimiza CPF e nome nas respostas." },
          { name: "servidores:legado" },
        ],
      },
    }));
    return json({
      title: b.title, description: b.description, secrets, api_docs: [], wiki: [],
      files: files.map((f) => ({ id: f.id, name: f.filename, size_bytes: f.size_bytes })),
      backlogs: b.items.filter((it) => it.type === "issues").flatMap((it) => backlogOf(it.ref_id, JSON.parse(it.selector || "{}")) ?? []),
      topologies: b.items.filter((it) => it.type === "topology").flatMap((it) => topologyOf(it.ref_id, JSON.parse(it.selector || "{}").addresses === true) ?? []),
      accepts_uploads: b.accepts_uploads, upload_max_files: b.upload_max_files || undefined, upload_max_bytes: b.upload_max_bytes || undefined,
    });
  }
  // Files kept for share links: a project's template set, for editors on its
  // responsible side (404 for the rest). ponytail: project files only — the
  // real API also keeps a caller's own project-less files.
  if (segs[0] === "share-files") {
    const actor = currentUser();
    if (actor.role === "viewer") return json({ error: "forbidden" }, 403);
    if (method === "POST" && segs.length === 1) {
      const form = await request.formData();
      const file = form.get("file");
      const projectId = Number(form.get("project_id") ?? 0);
      if (!(file instanceof File) || !file.name || !file.size) return json({ error: "the file needs a name and some content" }, 400);
      if (file.size > 20 << 20) return json({ error: "file too large" }, 400);
      if (!projectResponsible(projectId)) return notFound("project not found");
      const row: ShareFile = {
        id: nextId(db.shareFiles), project_id: projectId, filename: file.name, size_bytes: file.size, sha256: await sha256Hex(file),
        content_type: file.type, created_by_name: actor.display_name, created_at: new Date().toISOString(),
      };
      db.shareFiles.push(row);
      return json(row, 201);
    }
    if (method === "GET" && segs.length === 1) {
      const projectId = Number(qs.get("project_id") ?? 0);
      if (!projectResponsible(projectId)) return notFound("project not found");
      return json(paginate(db.shareFiles.filter((f) => f.project_id === projectId), qs.get("page"), qs.get("per_page")));
    }
    const f = db.shareFiles.find((x) => x.id === Number(segs[1]) && x.project_id != null && projectResponsible(x.project_id));
    if (!f) return notFound("share file not found");
    if (method === "GET" && segs[2] === "download") return attachment(f.filename);
    if (method === "DELETE" && segs.length === 2) {
      db.shareFiles.splice(db.shareFiles.indexOf(f), 1);
      // The file drops out of every link that carried it.
      for (const b of db.shareBundles) b.items = b.items.filter((it) => !(it.type === "file" && it.ref_id === f.id));
      return new Response(null, { status: 204 });
    }
  }
  // The owner's preview of a project's backlog: what a link with this filter
  // shows a guest right now. Any role that sees the project (404 otherwise).
  if (method === "GET" && segs[0] === "projects" && segs.length === 3 && segs[2] === "share-backlog") {
    const projectId = Number(segs[1]);
    const sel: IssuesSelector = { statuses: (qs.get("statuses") ?? "").split(",").filter(Boolean), assignees: ["true", "1"].includes(qs.get("assignees") ?? "") };
    if (!backlogStatusesValid(sel.statuses)) return json({ error: BAD_STATUSES }, 400);
    const backlog = projectVisible(projectId) ? backlogOf(projectId, sel) : null;
    return backlog ? json(backlog) : notFound("project not found");
  }
  // The owner's preview of a project's topology on a share link.
  if (method === "GET" && segs[0] === "projects" && segs.length === 3 && segs[2] === "share-topology") {
    const projectId = Number(segs[1]);
    const topology = projectVisible(projectId) ? topologyOf(projectId, ["true", "1"].includes(qs.get("addresses") ?? "")) : null;
    return topology ? json(topology) : notFound("project not found");
  }
  // The project's board itself (its Acompanhamento tab). ponytail: read-only — the board's writes are not mocked.
  if (method === "GET" && segs[0] === "projects" && segs.length === 3 && segs[2] === "issues") {
    return json(paginate(db.issues.filter((i) => i.project_id === Number(segs[1])), qs.get("page"), qs.get("per_page")));
  }
  // Every link tied to the project, whoever created it — for its responsible side only.
  if (method === "GET" && segs[0] === "projects" && segs.length === 3 && segs[2] === "share-bundles") {
    const projectId = Number(segs[1]);
    if (!projectResponsible(projectId)) return notFound("project not found");
    return json(paginate(db.shareBundles.filter((b) => b.project_id === projectId).map(bundleView), qs.get("page"), qs.get("per_page")));
  }
  if (segs[0] === "share-bundles") {
    const actor = currentUser();
    const admin = actor.role === "admin";
    const mine = db.shareBundles.filter((b) => admin || b.created_by === actor.id);
    if (method === "GET" && segs.length === 1) return json(paginate(mine.map(bundleView), qs.get("page"), qs.get("per_page")));
    if (method === "POST" && segs.length === 1) {
      const body = await readJSON<{
        title?: string; description?: string; ttl_seconds?: number; passphrase?: string; recipient_contact_id?: number | null; recipient_label?: string;
        accepts_uploads?: boolean; upload_max_files?: number; upload_max_bytes?: number; project_id?: number;
        items?: ShareItemInput[];
      }>(request);
      const items = body.items ?? [];
      if (!items.length && !body.accepts_uploads) return json({ error: "a share bundle must contain at least one item" }, 400);
      if (body.accepts_uploads && actor.role === "viewer") return json({ error: "forbidden" }, 403);
      if (body.project_id != null && !projectResponsible(body.project_id)) return notFound("project not found");
      const stored: MockBundle["items"] = [];
      for (const i of items) {
        const item = i.type === "issues" ? backlogItem(i) : i.type === "topology" ? topologyItem(i) : {
          type: i.type, ref_id: i.ref_id ?? 0, ref_key: i.ref_key,
          label: (i.type === "file" && db.shareFiles.find((f) => f.id === i.ref_id)?.filename) || i.ref_key || `#${i.ref_id}`,
        };
        if (item instanceof Response) return item;
        stored.push(item);
      }
      // A link that accepts files always has a passphrase: generated when none
      // is sent, and answered this once (four groups of four, like the real one).
      const generated = body.accepts_uploads && !body.passphrase ? "k7mq-x2wd-9rtn-b4hp" : "";
      const passphrase = body.passphrase || generated;
      const contact = db.contacts.find((c) => c.id === body.recipient_contact_id);
      const id = nextId(db.shareBundles);
      const ttl = body.ttl_seconds ?? 86400;
      const row: MockBundle = {
        id, title: body.title?.trim() ?? "", description: body.description ?? "", created_at: new Date().toISOString(),
        expires_at: ttl < 0 ? null : new Date(Date.now() + ttl * 1000).toISOString(), max_views: null, view_count: 0,
        created_by: actor.id, created_by_name: actor.display_name, revoked_at: null, deleted_at: null, has_passphrase: !!passphrase, recoverable: true,
        recipient_contact_id: contact?.id ?? null, recipient_name: contact?.name ?? "", recipient_label: body.recipient_label?.trim() ?? "",
        accepts_uploads: !!body.accepts_uploads, upload_max_files: body.accepts_uploads ? body.upload_max_files || 10 : 0,
        upload_max_bytes: body.accepts_uploads ? body.upload_max_bytes || 5 << 20 : 0, project_id: body.project_id, submission_count: 0,
        items: stored,
        token: `mock-token-${id}`, passphrase: passphrase || undefined,
      };
      db.shareBundles.push(row);
      return json({ ...bundleView(row), token: row.token, url: `/share/${row.token}`, passphrase: generated }, 201);
    }
    if (method === "POST" && p === "share-bundles/revoke-all") {
      if (!admin) return json({ error: "forbidden" }, 403);
      const now = new Date().toISOString();
      const live = db.shareBundles.filter((b) => !b.revoked_at);
      live.forEach((b) => { b.revoked_at = now; });
      return json({ revoked: live.length });
    }
    const b = db.shareBundles.find((x) => x.id === Number(segs[1]));
    const owns = !!b && mine.includes(b);
    // What a link received and its access log are also read by the responsible
    // side of its project; everything else is the owner's (or an admin's).
    if (!b || !(owns || (b.project_id != null && projectResponsible(b.project_id)))) return notFound("share bundle not found");
    if (segs[2] === "submissions") {
      const subs = db.shareSubmissions.filter((x) => x.bundle_id === b.id);
      if (method === "GET" && segs.length === 3) {
        return json(paginate(subs.sort((x, y) => y.received_at.localeCompare(x.received_at)), qs.get("page"), qs.get("per_page")));
      }
      const s = subs.find((x) => x.id === Number(segs[3]));
      if (!s) return notFound("submission not found");
      const who = { actor_name: actor.display_name };
      if (method === "GET" && segs[4] === "download") {
        if (s.purged) return json({ error: "this file's content was purged" }, 410);
        // A file nobody had touched becomes "downloaded".
        if (s.status === "received") Object.assign(s, { status: "downloaded", status_by_name: actor.display_name, status_at: new Date().toISOString() });
        logShare(b.id, "submission_download", s.filename, who);
        return attachment(s.filename);
      }
      if (method === "PATCH" && segs.length === 4) {
        const body = await readJSON<{ status?: SubmissionStatus; note?: string }>(request);
        if (!["received", "downloaded", "processed", "rejected"].includes(body.status ?? "")) {
          return json({ error: "status must be received, downloaded, processed or rejected" }, 400);
        }
        Object.assign(s, { status: body.status, status_note: body.note ?? "", status_by_name: actor.display_name, status_at: new Date().toISOString() });
        logShare(b.id, "submission_status", `${s.filename}: ${s.status}`, who);
        return json(s);
      }
      if (method === "DELETE" && segs.length === 4) {
        // The project's side reads; only the owner or an admin destroys.
        if (!owns) return notFound("share bundle not found");
        s.purged = true;
        logShare(b.id, "submission_purge", s.filename, who);
        return new Response(null, { status: 204 });
      }
    }
    if (method === "GET" && segs[2] === "access-log") {
      const rows = db.shareAccessLog.filter((e) => e.bundle_id === b.id).sort((x, y) => y.accessed_at.localeCompare(x.accessed_at));
      return json(paginate(rows, qs.get("page"), qs.get("per_page")));
    }
    if (!owns) return notFound("share bundle not found");
    if (method === "PATCH" && segs.length === 2) {
      const body = await readJSON<{ ttl_seconds?: number; max_views?: number | null }>(request);
      const ttl = body.ttl_seconds ?? 86400;
      Object.assign(b, { revoked_at: null, deleted_at: null, expires_at: ttl < 0 ? null : new Date(Date.now() + ttl * 1000).toISOString() });
      if (body.max_views !== undefined) b.max_views = body.max_views && body.max_views > 0 ? body.max_views : null;
      return json(bundleView(b));
    }
    if (method === "PUT" && segs[2] === "details") {
      const body = await readJSON<{ title?: string; description?: string; recipient_contact_id?: number; recipient_label?: string; passphrase?: string }>(request);
      if (body.passphrase === "" && b.accepts_uploads) return json({ error: "a link that accepts files needs a passphrase" }, 400);
      if (body.title !== undefined) b.title = body.title.trim();
      if (body.description !== undefined) b.description = body.description;
      if (body.recipient_label !== undefined) b.recipient_label = body.recipient_label.trim();
      if (body.recipient_contact_id !== undefined) {
        const c = db.contacts.find((x) => x.id === body.recipient_contact_id);
        if (body.recipient_contact_id > 0 && !c) return json({ error: "recipient contact not found" }, 400);
        b.recipient_contact_id = c ? c.id : null;
        b.recipient_name = c ? c.name : "";
      }
      if (body.passphrase !== undefined) {
        b.passphrase = body.passphrase || undefined;
        b.has_passphrase = !!body.passphrase;
      }
      return json(bundleView(b));
    }
    if (method === "PUT" && segs[2] === "items") {
      const body = await readJSON<{ items?: ShareItemInput[] }>(request);
      if (!body.items?.length && !b.accepts_uploads) return json({ error: "a share bundle must contain at least one item" }, 400);
      const old = new Map(b.items.map((i) => [`${i.type}:${i.ref_id}:${i.ref_key ?? ""}`, i]));
      const next: MockBundle["items"] = [];
      for (const i of body.items ?? []) {
        // A backlog is always rebuilt: the request carries its filter, which may have changed.
        const item = i.type === "issues" ? backlogItem(i) : i.type === "topology" ? topologyItem(i) : old.get(`${i.type}:${i.ref_id ?? 0}:${i.ref_key ?? ""}`) ?? {
          type: i.type, ref_id: i.ref_id ?? 0, ref_key: i.ref_key, label: i.ref_key ?? `#${i.ref_id}`,
          selector: i.selector ? JSON.stringify(i.selector) : undefined,
        };
        // Nothing is stored unless every item was accepted.
        if (item instanceof Response) return item;
        next.push(item);
      }
      b.items = next;
      return json(bundleView(b));
    }
    if (method === "DELETE" && segs.length === 2) {
      b.revoked_at = new Date().toISOString();
      return new Response(null, { status: 204 });
    }
    if (method === "POST" && segs[2] === "reveal") {
      if (!admin) return notFound("share bundle not found");
      if (!b.token) return json({ error: "this link was created before links were stored and cannot be recovered" }, 409);
      db.shareAccessLog.push({ bundle_id: b.id, accessed_at: new Date().toISOString(), remote_ip: "", user_agent: "", used_passphrase: false, action: "reveal", actor_name: actor.display_name });
      return json({ token: b.token, url: `/share/${b.token}`, passphrase: b.passphrase ?? "" });
    }
    if (method === "POST" && segs[2] === "send") {
      // Nothing is mailed in the mock; addresses ending in "@fail.test" fail, to show the per-address error.
      const body = await readJSON<{ emails?: string[] }>(request);
      const contactEmail = db.contacts.find((c) => c.id === b.recipient_contact_id)?.email;
      const emails = body.emails?.length ? body.emails : contactEmail ? [contactEmail] : [];
      if (!emails.length) return json({ error: "no email address: pass emails or link a recipient contact that has one" }, 400);
      const results = emails.map((raw) => {
        const email = raw.match(/<([^>]+)>/)?.[1] ?? raw.trim();
        const sent = !email.endsWith("@fail.test");
        if (sent) db.shareAccessLog.push({ bundle_id: b.id, accessed_at: new Date().toISOString(), remote_ip: "", user_agent: "", used_passphrase: false, action: "send", actor_name: actor.display_name, sent_to: email });
        return { email, sent, error: sent ? undefined : "550 mailbox unavailable" };
      });
      return json({ results });
    }
  }

  // ── Discovery fixtures ──────────────────────────────────────────────
  // OS rows of the dependency inventory, derived from the seeded hosts' os.
  if (method === "GET" && p === "vulnerabilities/dependencies/groups" && qs.get("kind") === "os") {
    const groups = new Map<string, { kind: "os"; name: string; version: string; hosts: number; installs: number; cve_count: number; max_severity: ""; eol: boolean; eol_date: string; evaluated: number; lookup: ""; version_source: "os_release"; instances: { id: number; host_id: number; host_nickname: string; host_slug: string; container: string; image: string; service_id: null; cve_count: number }[] }>();
    for (const h of db.hosts) {
      if (!h.os?.id) continue;
      const k = `${h.os.id}|${h.os.version}`;
      const g = groups.get(k) ?? { kind: "os", name: h.os.id, version: h.os.version ?? "", hosts: 0, installs: 0, cve_count: 0, max_severity: "", eol: !!h.os.eol, eol_date: h.os.eol_date ?? "", evaluated: 1, lookup: "", version_source: "os_release", instances: [] };
      g.hosts++; g.installs++;
      g.instances.push({ id: h.id, host_id: h.id, host_nickname: h.nickname, host_slug: h.oficial_slug, container: "", image: "", service_id: null, cve_count: 0 });
      groups.set(k, g);
    }
    return json(paginate([...groups.values()], qs.get("page"), qs.get("per_page")));
  }
  if (p === "ssh/scans" && method === "POST") {
    const body = await readJSON<{ host_ids: number[]; concurrency?: number; method?: "password" | "key" }>(request);
    if (!body.host_ids?.length) return json({ error: "host_ids must have 1 to 500 hosts" }, 400);
    const id = mockScans.length + 1;
    const results: OSUpdateResult[] = body.host_ids.map((hid) => {
      const h = db.hosts.find((x) => x.id === hid)!;
      return { run_id: id, host_id: hid, host_nickname: h.nickname, host_slug: h.oficial_slug, status: "pending", os_before: h.os?.pretty,
        reboot_required: false, rebooted: false };
    });
    const m = { started: Date.now(), run: { id, kind: "scan" as const, reboot: false, concurrency: Math.min(body.concurrency || 10, 10), status: "running" as const,
      backup: false, keep_backup: false, auth_method: body.method, requested_name: "Mock", created_at: new Date().toISOString(), counts: {}, results } };
    mockScans.unshift(m);
    return json(scanView(m), 202);
  }
  if (p === "ssh/scans" && method === "GET") {
    const hostId = Number(qs.get("host_id") ?? 0);
    return json(mockScans.map(scanView)
      .filter((r) => (qs.get("active") !== "1" || r.status === "running") && (!hostId || r.results?.some((x) => x.host_id === hostId)))
      .map((r) => ({ ...r, results: undefined })));
  }
  const scanPath = p.match(/^ssh\/scans\/(\d+)(\/cancel)?$/);
  if (scanPath) {
    const m = mockScans.find((x) => x.run.id === Number(scanPath[1]));
    if (!m) return json({ error: "run not found" }, 404);
    if (scanPath[2] && method === "POST" && scanView(m).status === "running") m.cancelled = Date.now();
    return json(scanView(m));
  }
  // OS update runs: a run finishes at once, each host "upgrades" 3 packages.
  // ponytail: module memory, not reset by __reset.
  if (p === "ssh/os-updates/runs" && method === "POST") {
    const body = await readJSON<{ kind: OSUpdateRun["kind"]; host_ids: number[]; reboot: boolean; concurrency: number; backup?: boolean; keep_backup?: boolean;
      backup_include?: string[]; backup_exclude?: string[]; update_first?: boolean; allow_no_backup?: boolean }>(request);
    const backup = body.kind === "backup" || (body.kind !== "check" && !!body.backup);
    if (body.kind === "backup") { body.keep_backup = true; body.reboot = false; }
    const id = mockOSRuns.length + 1;
    const now = new Date().toISOString();
    const results: OSUpdateResult[] = body.host_ids.map((hid) => {
      const h = db.hosts.find((x) => x.id === hid)!;
      const check = body.kind === "check";
      if (body.kind === "backup") return { run_id: id, host_id: hid, host_nickname: h.nickname, host_slug: h.oficial_slug, status: "success" as const,
        os_before: h.os?.pretty, reboot_required: false, rebooted: false, started_at: now, finished_at: now,
        backup_key: `bridge/os-backups/${h.oficial_slug}/run${id}.tar.zst`, backup_size: 3_400_000_000, backup_status: "done" as const,
        backup_include: body.backup_include?.length ? body.backup_include : profileView(hid).effective.include,
        backup_exclude: body.backup_exclude?.length ? body.backup_exclude : profileView(hid).effective.exclude };
      const eff = profileView(hid).effective;
      const release = body.kind === "release";
      const repair = body.kind === "repair";
      return { run_id: id, host_id: hid, host_nickname: h.nickname, host_slug: h.oficial_slug, pkg_manager: "apt",
        ...(release ? { status: "failed" as const, reason: "do-release-upgrade failed; dpkg could not configure: proftpd-core (installed proftpd-core package post-installation script subprocess returned error exit status 1)" }
          : { status: "success" as const }),
        ...(check ? {} : { report: mockReport(body.kind) }),
        os_before: h.os?.pretty, os_after: h.os?.pretty,
        ...(repair ? {} : { upgradable: check ? 3 : 0, security_upgradable: check ? 1 : 0, upgraded: check ? undefined : 3 }),
        reboot_required: !check && !body.reboot, rebooted: !check && body.reboot, started_at: now, finished_at: now,
        output: repair ? "@@pm apt\n@@dist_file /etc/proftpd/modules.conf.ucf-dist 4\n@@dist_file /etc/proftpd/proftpd.conf.ucf-dist 12\n@@unit_restart fail2ban.service ok\n@@unit_restart logrotate.service failed\n@@reboot yes\n"
          : "@@pm apt\n@@upgradable 3\n@@security 1\n",
        ...(backup ? { backup_key: `bridge/os-backups/${h.oficial_slug}/run${id}.tar.zst`, backup_size: 3_400_000_000, backup_status: body.keep_backup ? "done" as const : "deleted" as const,
          backup_include: body.backup_include?.length ? body.backup_include : eff.include, backup_exclude: body.backup_exclude?.length ? body.backup_exclude : eff.exclude } : {}) };
    });
    const run: OSUpdateRun = { id, kind: body.kind, reboot: body.reboot, concurrency: body.concurrency, status: "done", requested_name: "Mock",
      backup, keep_backup: backup && !!body.keep_backup, update_first: body.kind === "release" && !!body.update_first,
      backup_include: body.backup_include?.length ? body.backup_include : undefined, backup_exclude: body.backup_exclude?.length ? body.backup_exclude : undefined,
      created_at: now, finished_at: now, counts: body.kind === "release" ? { failed: results.length } : { success: results.length }, results };
    mockOSRuns.unshift(run);
    return json(run, 202);
  }
  if (p === "ssh/os-updates/restores" && method === "POST") {
    const body = await readJSON<{ run_id: number; host_id: number; mode: "staging" | "paths"; paths: string[] }>(request);
    const src = mockOSRuns.find((r) => r.id === body.run_id)?.results?.find((x) => x.host_id === body.host_id);
    if (!src || src.backup_status !== "done") return json({ error: "no backup kept for this host in this run" }, 404);
    const id = mockOSRuns.length + 1;
    const now = new Date().toISOString();
    const inPlace = body.mode === "paths";
    const result: OSUpdateResult = { ...src, run_id: id, status: "success", reason: undefined, upgradable: undefined, security_upgradable: undefined, upgraded: undefined,
      rebooted: false, reboot_required: false, output: `@@restored_to ${inPlace ? "/" : `/var/lib/bridge-restore/run-${id}`}\n`, started_at: now, finished_at: now,
      ...(inPlace ? { backup_key: `bridge/os-backups/${src.host_slug}/run${id}.tar.zst`, backup_size: 52_000_000, backup_status: "done" as const }
        : { backup_key: undefined, backup_size: undefined, backup_status: undefined }) };
    const run: OSUpdateRun = { id, kind: "restore", reboot: false, concurrency: 1, status: "done", requested_name: "Mock", backup: inPlace, keep_backup: inPlace,
      restore_mode: body.mode, restore_paths: body.paths, source_run_id: body.run_id, source_host_id: body.host_id,
      created_at: now, finished_at: now, counts: { success: 1 }, results: [result] };
    mockOSRuns.unshift(run);
    return json(run, 202);
  }
  if (p === "ssh/os-updates/config" && method === "GET") return json({ backup_available: true, backup_include: MOCK_BACKUP_DEFAULTS.include,
    backup_exclude: MOCK_BACKUP_DEFAULTS.exclude, retention_days: MOCK_BACKUP_DEFAULTS.retention_days, backup_prefix: MOCK_BACKUP_DEFAULTS.prefix });
  if (p === "ssh/os-updates/backups" && method === "GET") {
    const hostId = Number(qs.get("host_id") ?? 0);
    const kept = mockOSRuns.flatMap((r) => (r.results ?? []).filter((x) => x.backup_status === "done" && (!hostId || x.host_id === hostId))
      .map((x) => ({ ...x, output: undefined, run_kind: r.kind,
        expires_at: x.finished_at ? new Date(Date.parse(x.finished_at) + 30 * 86_400_000).toISOString() : undefined })));
    if (hostId) return json(kept);
    const newest = new Map<number, (typeof kept)[number]>();
    for (const x of kept) if (!newest.has(x.host_id)) newest.set(x.host_id, x);
    return json([...newest.values()]);
  }
  const hostConfigPath = p.match(/^ssh\/host-config\/([^/]+)$/);
  if (hostConfigPath && method === "GET") {
    const h = db.hosts.find((x) => x.oficial_slug === hostConfigPath[1]);
    if (!h) return notFound("host not found");
    return json({ config: `Host ${h.oficial_slug}\n    HostName ${h.hostname}\n    User ${h.user}\n`, host_key: mockHostKeys.get(h.id) ?? null });
  }
  const hostKeyResetPath = p.match(/^hosts\/([^/]+)\/ssh-host-key\/reset$/);
  if (hostKeyResetPath && method === "POST") {
    const h = db.hosts.find((x) => x.oficial_slug === hostKeyResetPath[1]);
    if (!h) return notFound("host not found");
    mockHostKeys.delete(h.id);
    return json({ status: "reset" });
  }
  if (p === "ssh/host-keys/duplicates" && method === "GET") {
    const groups = new Map<string, { fingerprint: string; key_type: string; hosts: { id: number; oficial_slug: string; nickname: string }[] }>();
    for (const h of db.hosts) {
      const k = mockHostKeys.get(h.id);
      if (!k) continue;
      const g = groups.get(k.fingerprint) ?? { fingerprint: k.fingerprint, key_type: k.key_type, hosts: [] };
      g.hosts.push({ id: h.id, oficial_slug: h.oficial_slug, nickname: h.nickname });
      groups.set(k.fingerprint, g);
    }
    return json([...groups.values()].filter((g) => g.hosts.length > 1));
  }
  if (p === "ssh/custom-operations" && method === "GET") return json(paginate([], null, null));
  const profilePath = p.match(/^hosts\/([^/]+)\/backup-profile$/);
  if (profilePath) {
    const h = db.hosts.find((x) => x.oficial_slug === profilePath[1]);
    if (!h) return notFound("host not found");
    if (method === "PUT") {
      const body = await readJSON<{ include?: string[]; exclude?: string[] }>(request);
      const cur = { ...mockProfiles.get(h.id) };
      if (body.include) cur.include = body.include.length ? body.include : undefined;
      if (body.exclude) cur.exclude = body.exclude.length ? body.exclude : undefined;
      mockProfiles.set(h.id, cur);
    }
    return json(profileView(h.id));
  }
  // ── A host's Vulnerabilidades and Monitoramento tabs ─────────────────
  if (method === "GET" && p === "vulnerabilities") {
    const csv = (k: string) => (qs.get(k) ? qs.get(k)!.split(",") : null);
    const status = csv("status"), source = qs.get("source");
    // The fleet list (no entity) is every finding; another entity has none.
    const mine = !qs.get("entity_type") || (qs.get("entity_type") === "host" && Number(qs.get("entity_id")) === MOCK_VULN_HOST);
    const rows = MOCK_FINDINGS.filter((f) => mine && (!status || status.includes(f.status)) && (!source || f.source === source))
      .sort((a, b) => SEVERITY_ORDER.indexOf(b.severity) - SEVERITY_ORDER.indexOf(a.severity));
    return json(paginate(rows, qs.get("page"), qs.get("per_page")));
  }
  // One row per kind/name/version, worst first (the OS tab's kind=os read is above).
  if (method === "GET" && p === "vulnerabilities/dependencies/groups") {
    const kinds = (qs.get("kind") ?? "os,runtime,package").split(",");
    const hostId = Number(qs.get("host_id") ?? 0);
    const groups = new Map<string, DependencyGroup>();
    for (const d of MOCK_DEPS) {
      if ((hostId && d.host_id !== hostId) || !kinds.includes(d.kind)) continue;
      if (qs.get("scope") === "host" && d.container) continue;
      const k = `${d.kind}|${d.name}|${d.version}`;
      const g = groups.get(k) ?? { kind: d.kind, name: d.name, version: d.version, hosts: 1, installs: 0, cve_count: 0, max_severity: "", eol: d.eol,
        eol_date: d.eol_date, evaluated: 0, lookup: d.lookup, version_source: d.version_source, instances: [] };
      g.installs++; g.evaluated++;
      g.cve_count = Math.max(g.cve_count, d.cve_count);
      if (SEVERITY_ORDER.indexOf(d.max_severity) > SEVERITY_ORDER.indexOf(g.max_severity)) g.max_severity = d.max_severity;
      g.instances.push({ id: d.id, host_id: d.host_id, host_nickname: d.host_nickname, host_slug: d.host_slug, container: d.container, image: d.image, service_id: null, cve_count: d.cve_count });
      groups.set(k, g);
    }
    const rows = [...groups.values()]
      .filter((g) => (qs.get("has_cves") !== "true" || g.cve_count > 0) && (qs.get("eol") !== "true" || g.eol))
      .sort((a, b) => SEVERITY_ORDER.indexOf(b.max_severity) - SEVERITY_ORDER.indexOf(a.max_severity));
    return json(paginate(rows, qs.get("page"), qs.get("per_page")));
  }
  if (method === "GET" && segs[0] === "vulnerabilities" && segs[1] === "dependencies" && segs.length === 3) {
    const d = MOCK_DEPS.find((x) => x.id === Number(segs[2]));
    return d ? json(d) : notFound("dependency not found");
  }
  if (method === "GET" && segs[0] === "vulnerabilities" && segs[1] === "cves" && segs.length === 3) return json(null);
  if (method === "GET" && segs[0] === "vulnerabilities" && segs[2] === "fix-plan") return json(null);
  if (method === "GET" && segs[0] === "vulnerabilities" && segs.length === 2) {
    const f = MOCK_FINDINGS.find((x) => x.id === Number(segs[1]));
    return f ? json(f) : notFound("finding not found");
  }
  // Both monitoring halves answer, each with its own "nothing to read here".
  if (method === "GET" && p === "telemetry/status") return json({ enabled: mockSignoz });
  if (method === "GET" && (p === "telemetry/requests" || p === "telemetry/spans")) return json({ available: false, reason: "no_domain" });
  if (method === "GET" && /^hosts\/[^/]+\/sentinel$/.test(p)) {
    return json({ status: { available: false, reason: "no_sentinel", metrics: false, traffic: false }, snapshot: null, services: {}, alerts: [] });
  }

  // A host's page: just what its Overview and Manutenção tabs need.
  const hostPath = p.match(/^hosts\/([^/]+)$/);
  if (hostPath && method === "GET") {
    const h = db.hosts.find((x) => x.oficial_slug === hostPath[1]);
    if (!h) return notFound("host not found");
    const routes = mockWebRoutes();
    return json({ host: h, tags: [], responsaveis: [], chamados: [], dns_records: [], services: [], projects: [], entidades: [],
      last_scan: { id: 1, data: mockScan(h), scanned_at: new Date().toISOString() },
      web_routes: { outbound: routes.filter((r) => r.proxy_host_id === h.id), inbound: routes.filter((r) => r.target_host_id === h.id) } });
  }
  const backupPath = p.match(/^ssh\/os-updates\/runs\/(\d+)\/hosts\/(\d+)\/backup$/);
  if (backupPath) {
    const x = mockOSRuns.find((r) => r.id === Number(backupPath[1]))?.results?.find((r) => r.host_id === Number(backupPath[2]));
    if (!x || x.backup_status !== "done") return json({ error: "no backup for this host in this run" }, 404);
    if (method === "DELETE") { x.backup_status = "deleted"; return json({ status: "deleted" }); }
    return json({ url: `data:text/plain,mock backup ${x.backup_key}`, key: x.backup_key, size: x.backup_size, expires_in: 3600 });
  }
  if (p === "ssh/os-updates/runs" && method === "GET") {
    const hostId = Number(qs.get("host_id") ?? 0);
    return json(mockOSRuns.filter((r) => !hostId || r.results?.some((x) => x.host_id === hostId)).map((r) => ({ ...r, results: undefined })));
  }
  if (p.startsWith("ssh/os-updates/runs/") && method === "GET") {
    const run = mockOSRuns.find((r) => r.id === Number(p.split("/")[3]));
    return run ? json(run) : json({ error: "run not found" }, 404);
  }
  if (p === "ssh/os-updates/latest" && method === "GET") {
    const seen = new Map<number, OSUpdateResult>();
    for (const r of mockOSRuns) for (const x of r.results ?? []) if (!seen.has(x.host_id)) seen.set(x.host_id, { ...x, output: undefined });
    return json([...seen.values()]);
  }
  if (method === "GET" && p === "hosts") return json(paginate(db.hosts, qs.get("page"), qs.get("per_page")));
  if (method === "GET" && p === "services") return json(paginate(db.services, qs.get("page"), qs.get("per_page")));
  if (method === "GET" && p === "dns") {
    const proxy = qs.get("proxy");
    const rows = db.dns.map(withProxy).filter((d) => !proxy || (d.proxy || "none") === proxy);
    return json(paginate(rows, qs.get("page"), qs.get("per_page")));
  }
  // Literal routes first: they must not be read as a dns id.
  if (method === "GET" && p === "dns/proxy-aliases") return json({ aliases: mockProxyAliases });
  if (method === "PUT" && p === "dns/proxy-aliases") {
    if (currentUser().role !== "admin") return json({ error: "forbidden" }, 403);
    const body = await readJSON<{ aliases?: DNSProxyAlias[] }>(request);
    mockProxyAliases = (body.aliases ?? []).map((a) => ({ target: a.target.trim().toLowerCase(), alias: a.alias.trim() }));
    return json({ aliases: mockProxyAliases });
  }
  // Literal route first: "cert-scan" must not be read as a dns id.
  if (method === "POST" && p === "dns/cert-scan") {
    // ponytail: the mock probes every record's cert too; only has_https ones are counted.
    const observed = db.dns.map(mockCertScan);
    const scanned = observed.filter((d) => d.has_https);
    const failed = scanned.filter((d) => d.cert_error).length;
    const online = observed.filter((d) => d.obs_status === "online").length;
    return json({ scanned: scanned.length, ok: scanned.length - failed, failed, observed: observed.length, online });
  }
  if (method === "GET" && segs[0] === "dns" && segs.length === 2) {
    const record = db.dns.find((d) => d.id === Number(segs[1]));
    return record
      ? json({ dns_record: withProxy(record), tags: record.tags ?? [], host_ids: record.host_ids ?? [], service_ids: record.service_ids ?? [], project_ids: record.project_ids ?? [], responsaveis: [],
        web_routes: mockWebRoutes().filter((r) => r.dns_id === record.id) })
      : notFound("DNS record not found");
  }
  // ponytail: links live on the row itself; grants/responsaveis are ignored by the mock.
  if (method === "POST" && p === "dns") {
    if (currentUser().role === "viewer") return json({ error: "forbidden" }, 403);
    const body = await readJSON<Partial<DNSRecord>>(request);
    const now = new Date().toISOString();
    const record: DNSRecord = {
      id: Math.max(0, ...db.dns.map((d) => d.id)) + 1,
      domain: "", has_https: false, situacao: "active", responsavel: "", observacoes: "",
      created_at: now, updated_at: now,
      ...pickDNS(body),
    };
    db.dns.push(record);
    return json(record, 201);
  }
  if (method === "PUT" && segs[0] === "dns" && segs.length === 2) {
    if (currentUser().role === "viewer") return json({ error: "forbidden" }, 403);
    const record = db.dns.find((d) => d.id === Number(segs[1]));
    if (!record) return notFound("DNS record not found");
    Object.assign(record, pickDNS(await readJSON<Partial<DNSRecord>>(request)), { updated_at: new Date().toISOString() });
    return json(record);
  }
  // Mirrors /api/proxmox/*. ponytail: static per-server summary, no mock
  // cluster — seed Proxmox guests into db.hosts if the UI ever needs them.
  if (segs[0] === "proxmox") {
    if (currentUser().role !== "admin") return json({ error: "forbidden" }, 403);
    const view = ({ token, ...s }: (typeof db.proxmoxServers)[number]) => ({ ...s, has_token: !!token });
    type Body = Partial<{ name: string; base_url: string; token_id: string; token_secret: string; skip_verify: boolean; enabled: boolean }>;
    const apply = (s: (typeof db.proxmoxServers)[number], b: Body) => {
      const { token_secret, ...rest } = b;
      Object.assign(s, rest, { updated_at: new Date().toISOString() });
      if (token_secret?.trim() && token_secret !== "••••••••") s.token = token_secret;
    };
    if (method === "POST" && p === "proxmox/test") return json({ success: true, version: "8.2.4" });
    if (method === "POST" && p === "proxmox/sync") {
      const servers = db.proxmoxServers.filter((s) => s.enabled);
      if (!servers.length) return json({ error: "no Proxmox server enabled" }, 400);
      return json({ servers: servers.map((s) => ({ server_id: s.id, name: s.name, found: db.hosts.length, created: 0, updated: db.hosts.length, deactivated: 0, no_ip: 0 })) });
    }
    if (p === "proxmox/servers" && method === "GET") return json(paginate(db.proxmoxServers.map(view), qs.get("page"), qs.get("per_page")));
    if (p === "proxmox/servers" && method === "POST") {
      const b = await readJSON<Body>(request);
      if (!b.name?.trim() || !b.base_url?.trim() || !b.token_id?.trim() || !b.token_secret?.trim()) return json({ error: "name, base_url, token_id and token_secret are required" }, 400);
      if (db.proxmoxServers.some((s) => s.name === b.name)) return json({ error: "could not add the Proxmox server (name already in use?)" }, 409);
      const now = new Date().toISOString();
      const s = { id: Math.max(0, ...db.proxmoxServers.map((x) => x.id)) + 1, name: "", base_url: "", token_id: "", has_token: true, skip_verify: false, enabled: true, created_at: now, updated_at: now };
      apply(s, b);
      db.proxmoxServers.push(s);
      return json(view(s), 201);
    }
    if (segs[1] === "servers" && segs.length === 3) {
      const s = db.proxmoxServers.find((x) => x.id === Number(segs[2]));
      if (method === "DELETE") {
        db.proxmoxServers = db.proxmoxServers.filter((x) => x !== s);
        return json({ status: "deleted" });
      }
      if (!s) return notFound("Proxmox server not found");
      if (method === "PUT") {
        apply(s, await readJSON<Body>(request));
        return json(view(s));
      }
    }
  }
  // Mirrors POST /api/coolify/dns-sync: idempotent — a second run creates nothing.
  if (method === "POST" && p === "coolify/dns-sync") {
    if (currentUser().role !== "admin") return json({ error: "forbidden" }, 403);
    const found = [
      { domain: "bridge.sead.pi.gov.br", has_https: true, host: 1 },
      { domain: "grafana.10.0.0.12.sslip.io", has_https: false, host: 0 },
    ];
    let created = 0, linksAdded = 0, noHost = 0;
    for (const f of found) {
      if (!f.host) noHost++;
      if (db.dns.some((d) => d.domain === f.domain)) continue;
      const now = new Date().toISOString();
      db.dns.push({
        id: Math.max(0, ...db.dns.map((d) => d.id)) + 1,
        domain: f.domain, has_https: f.has_https, situacao: "active", responsavel: "",
        observacoes: "Coolify: mock", created_at: now, updated_at: now,
        host_ids: f.host ? [f.host] : [],
      });
      created++;
      if (f.host) linksAdded++;
    }
    return json({ found: found.length, created, existing: found.length - created, links_added: linksAdded, no_host: noHost });
  }
  if (method === "POST" && segs[0] === "dns" && segs.length === 3 && segs[2] === "cert-scan") {
    const record = db.dns.find((d) => d.id === Number(segs[1]));
    return record ? json(mockCertScan(record)) : notFound("DNS record not found");
  }
  if (method === "GET" && p === "projects") return json(paginate(db.projects, qs.get("page"), qs.get("per_page")));
  // ponytail: just enough of a project's detail for its page (and the Planilhas tab) to open.
  if (method === "GET" && segs[0] === "projects" && segs.length === 2) {
    const project = db.projects.find((x) => x.id === Number(segs[1]));
    return project ? json({ project, tags: [], responsaveis: [], services: [], host_ids: [], dns_ids: [] }) : notFound("project not found");
  }
  // ── Atlas databases ──────────────────────────────────────────────────
  if (segs[0] === "databases") {
    const live = () => db.databases.filter((d) => !d.deleted_at);
    if (method === "GET" && p === "databases") {
      const inst = Number(qs.get("instance_service_id")), svc = Number(qs.get("service_id")), proj = Number(qs.get("project_id"));
      const rows = live().filter((d) => (!inst || d.instance_service_id === inst) && (!svc || d.consumer_service_ids.includes(svc)) &&
        (!proj || d.project_ids.includes(proj)));
      return json(paginate(rows, qs.get("page"), qs.get("per_page")));
    }
    if (method === "GET" && p === "databases/trash") return json(paginate(db.databases.filter((d) => d.deleted_at), null, null));
    if (method === "GET" && p === "databases/instances") {
      const rows = db.services.filter((s) => ["database", "cache"].includes(s.service_type) || s.service_kind === "database").map((s) => {
        const h = db.hosts.find((x) => (s.host_ids ?? []).includes(x.id));
        const image = s.container_image || s.technology_stack;
        return {
          id: s.id, nickname: s.nickname, service_subtype: s.service_subtype, container_name: s.container_name, container_image: image,
          container_status: s.container_status, port: s.port, host_id: h?.id ?? null, host_nickname: h?.nickname ?? "", host_slug: h?.oficial_slug ?? "",
          engine: /redis/i.test(image) ? "redis" : /postgres/i.test(image) ? "postgres" : "other", service_kind: s.service_kind ?? "",
          coolify_resource_type: "", registered_count: live().filter((d) => d.instance_service_id === s.id).length,
        };
      });
      return json(paginate(rows, null, null));
    }
    const canWrite = currentUser().role !== "viewer";
    if (method === "POST" && p === "databases") {
      if (!canWrite) return json({ error: "forbidden" }, 403);
      const body = await readJSON<Partial<Database>>(request);
      const now = new Date().toISOString();
      const row: Database = {
        id: Math.max(0, ...db.databases.map((d) => d.id)) + 1, name: "", db_name: "", description: "", use_cases: "", engine: "postgres",
        instance_service_id: null, external_provider: "", host: "", port: null, connection_mode: "none", tunnel_host_id: null, tunnel_target: "",
        tls_mode: "prefer", has_credential: false, discovered: false, sensitivity: "interno", environment: "prod", backup_policy: "", backup_retention_days: null,
        last_backup_at: null, created_by: currentUser().id, created_at: now, updated_at: now, consumer_service_ids: [], project_ids: [], responsaveis: [],
        ...body,
      };
      db.databases.push(row);
      return json(row, 201);
    }
    const id = Number(segs[1]);
    const row = db.databases.find((d) => d.id === id);
    if (segs.length === 3 && segs[2] === "restore" && method === "POST") {
      if (!row) return notFound("database not found in trash");
      row.deleted_at = null;
      return json({ status: "restored" });
    }
    if (segs.length === 2 && row && !row.deleted_at) {
      if (method === "GET") return json(row);
      if (method === "PUT") {
        if (!canWrite) return json({ error: "forbidden" }, 403);
        Object.assign(row, await readJSON<Partial<Database>>(request), { updated_at: new Date().toISOString() });
        return json(row);
      }
      if (method === "DELETE") {
        row.deleted_at = new Date().toISOString();
        return new Response(null, { status: 204 });
      }
    }
    return notFound("database not found");
  }
  // ── Atlas gateway (service.LoadGateways / service.Gaps) ─────────────
  if (method === "GET" && p === "gateway") return json({ gateways: mockGateways() });
  if (method === "GET" && p === "gateway/gaps") {
    const routes = mockGateways().flatMap((g) => g.routes);
    const gaps: GatewayGaps = {
      apis_not_behind: db.apiCatalogs.filter((a) => a.origem !== "externa" && !routes.some((r) => r.api_id === a.id))
        .map((a) => ({ id: a.id, name: a.name, base_url: a.base_url ?? "" })),
      routes_without_api: routes.filter((r) => !r.api_id && r.mode !== "public" && r.mode !== "keycloak"),
      hand_made: routes.filter((r) => !r.managed),
    };
    return json(gaps);
  }
  if (method === "GET" && p === "gateway/bypass") return json({ backends: mockBypass() });
  if (method === "GET" && p === "gateway/bypass/traffic") {
    const k = ({ "24h": 1, "7d": 7, "30d": 30 } as Record<string, number>)[qs.get("range") || "24h"];
    if (!k) return json({ error: "invalid range" }, 400);
    const routes = new Set(mockGateways().flatMap((g) => g.routes.map((r) => r.id)));
    const backends = mockTraffic(k).filter((b) => routes.has(b.route_id));
    return json(mockSignoz ? { available: true, backends } : { available: false, reason: "not_configured", backends: [] });
  }
  if (method === "GET" && p === "gateway/routes") {
    const id = Number(qs.get("api_id"));
    if (!id) return json({ error: "api_id is required" }, 400);
    if (!db.apiCatalogs.some((a) => a.id === id)) return notFound("not found");
    return json(paginate(mockGateways().flatMap((g) => g.routes).filter((r) => r.api_id === id), qs.get("page"), qs.get("per_page")));
  }
  if (method === "GET" && /^api-catalog\/\d+$/.test(p)) {
    const a = db.apiCatalogs.find((x) => x.id === Number(p.split("/")[1]));
    return a ? json(a) : notFound("not found");
  }
  if (method === "GET" && p === "api-catalog") {
    const svc = Number(qs.get("service_id")), proj = Number(qs.get("project_id"));
    const rows = db.apiCatalogs.filter((a) => (!svc || a.service_ids.includes(svc)) && (!proj || a.project_ids.includes(proj)));
    return json(paginate(rows, qs.get("page"), qs.get("per_page")));
  }
  if (method === "GET" && p === "tools") return json(paginate(db.tools, qs.get("page"), qs.get("per_page")));

  // ── Catalog search ───────────────────────────────────────────────────
  if (method === "GET" && p === "catalog/search") {
    const hits = searchCatalog((qs.get("q") ?? "").trim(), qs.get("kind") ?? "all");
    return json(paginate(sortHits(hits, qs.get("sort"), qs.get("dir")), qs.get("page"), qs.get("per_page")));
  }

  // ── Offerings ────────────────────────────────────────────────────────
  // Soft-deleted offerings vanish from every list but stay in db.offerings so
  // offeringFor() keeps hydrating the requests that reference them.
  if (method === "GET" && p === "offerings") {
    let rows = liveOfferings();
    const active = qs.get("active");
    if (active != null) rows = rows.filter((o) => o.is_active === (active === "true"));
    const category = qs.get("category");
    if (category) rows = rows.filter((o) => o.category === category);
    const q = qs.get("q");
    if (q) rows = rows.filter((o) => textMatch(q, [o.name, o.description, o.category, ...(o.use_cases ?? [])]));
    return json(paginate(rows, qs.get("page"), qs.get("per_page")));
  }
  if (method === "POST" && p === "offerings") {
    if (currentUser().role === "viewer") return json({ error: "forbidden: catalog.manage required" }, 403);
    const body = await readJSON<OfferingBody>(request);
    const now = new Date().toISOString();
    const offering: Offering = {
      id: Math.max(0, ...db.offerings.map((o) => o.id)) + 1,
      slug: "", name: "", category: "", description: "", request_type: "support",
      form_schema: { fields: [] }, approver_entidade_id: null, glpi_mode: "inherit",
      is_active: true, sort_order: db.offerings.length + 1,
      created_at: now, updated_at: now,
      ...pickOffering(body),
    };
    if (!offering.slug) offering.slug = slugify(offering.name);
    const invalid = validateOffering(offering);
    if (invalid) return invalid;
    db.offerings.push(offering);
    return json(offering, 201);
  }
  if (segs[0] === "offerings" && segs.length === 2) {
    const id = Number(segs[1]);
    const offering = liveOfferings().find((o) => o.id === id);
    if (!offering) return notFound(`offering ${id} not found`);
    if (method === "GET") return json(offering);
    if (method === "PUT") {
      if (currentUser().role === "viewer") return json({ error: "forbidden: catalog.manage required" }, 403);
      const body = await readJSON<OfferingBody>(request);
      const next: Offering = { ...offering, ...pickOffering(body), updated_at: new Date().toISOString() };
      if (!next.slug) next.slug = slugify(next.name);
      const invalid = validateOffering(next);
      if (invalid) return invalid;
      Object.assign(offering, next);
      return json(offering);
    }
    if (method === "DELETE") {
      if (currentUser().role !== "admin") return json({ error: "forbidden: admin required" }, 403);
      offering.deleted_at = new Date().toISOString();
      return json({ status: "ok" });
    }
  }

  // ── AI assist (proxied to the real backend; see GO_API above) ────────
  if (method === "GET" && p === "ai/status") {
    // Availability is a question, never an error. Backend down, not signed in,
    // LLM unconfigured — all mean the same thing to the caller ("no AI"), and
    // answering 401 here would log a console error on every form open for a
    // capability the page is perfectly happy to do without.
    const unavailable = { enabled: false, configured: false, model: "" };
    try {
      const upstream = await goFetch("/api/ai/status", { method: "GET" }, request);
      if (!upstream.ok) return json(unavailable);
      return json(await upstream.json());
    } catch {
      return json(unavailable);
    }
  }

  if (method === "POST" && p === "ai/assist/request-form") {
    const body = await readJSON<{ offering_id: number; description: string }>(request);
    const offering = db.offerings.find((o) => o.id === body.offering_id);
    if (!offering) return notFound(`offering ${body.offering_id} not found`);
    if (!body.description?.trim()) return json({ error: "description is required" }, 400);

    const fields = offering.form_schema.fields;
    // The schema IS the prompt: whatever an admin authored is what the model is
    // asked to fill, so this needs no update when offerings change.
    const spec = fields.map((f) => ({
      key: f.key, type: f.type, required: f.required, label: f.label_pt,
      ...(f.options ? { options: f.options } : {}),
      ...(f.min != null ? { min: f.min } : {}), ...(f.max != null ? { max: f.max } : {}),
      ...(f.pattern ? { pattern: f.pattern } : {}),
    }));

    const prompt = [
      `Você preenche formulários de solicitação de TI do governo do Piauí.`,
      `Oferta: "${offering.name}" — ${offering.description}`,
      `Campos (JSON): ${JSON.stringify(spec)}`,
      ``,
      `Pedido do usuário: "${body.description.trim()}"`,
      ``,
      `Responda APENAS com um objeto JSON, sem texto ao redor e sem cerca de markdown:`,
      `{"title": string, "priority": "low"|"medium"|"high"|"critical", "form_data": {chave: valor}}`,
      `- title: uma linha objetiva, em português, descrevendo o pedido.`,
      `- Tipos: text/textarea/date => string; number => número; checkbox => booleano; select => exatamente uma das options; tags => array de strings.`,
      `- Campos do tipo asset_ref: NÃO preencha.`,
      `- Se o pedido não der base para um campo, OMITA esse campo. Nunca invente hostnames, domínios, IPs ou nomes de sistemas.`,
    ].join("\n");

    let completion: string;
    try {
      const upstream = await goFetch("/api/ai/chat", { method: "POST", body: JSON.stringify({ message: prompt }) }, request);
      if (!upstream.ok) {
        const err = await upstream.json().catch(() => ({}));
        return json({ error: (err as { error?: string }).error || "AI request failed" }, upstream.status);
      }
      completion = ((await upstream.json()) as { response?: string }).response ?? "";
    } catch {
      return json({ error: "AI backend unreachable" }, 503);
    }

    const parsed = extractJSON(completion);
    if (!parsed) return json({ error: "AI returned no usable JSON" }, 502);

    const priority = coercePriority(parsed.priority);
    const form_data = coerceToSchema(fields, parsed.form_data);
    return json({
      title: typeof parsed.title === "string" ? parsed.title.slice(0, 200) : "",
      priority,
      form_data,
      filled_keys: Object.keys(form_data),
    });
  }

  // ── Service requests ─────────────────────────────────────────────────
  if (method === "GET" && p === "service-requests") {
    const actor = currentUser();
    let rows = db.requests.filter((r) => requestVisible(r));
    const view = qs.get("view");
    if (view === "mine") rows = rows.filter((r) => r.requester_user_id === actor.id);
    else if (view === "approve") rows = rows.filter((r) => abilitiesForRequest(r).approve);
    else if (view === "fulfill") rows = rows.filter((r) => abilitiesForRequest(r).fulfill);
    const status = qs.get("status");
    if (status) rows = rows.filter((r) => r.status === status);
    const offeringId = qs.get("offering_id");
    if (offeringId) rows = rows.filter((r) => r.offering_id === Number(offeringId));
    const q = qs.get("q");
    if (q) rows = rows.filter((r) => textMatch(q, [r.title]));
    return json(paginate(rows.map(hydrateRequest), qs.get("page"), qs.get("per_page")));
  }
  if (method === "POST" && p === "service-requests") {
    const body = await readJSON<CreateRequestBody>(request);
    const offering = db.offerings.find((o) => o.id === body.offering_id);
    if (!offering) return notFound(`offering ${body.offering_id} not found`);
    const actor = currentUser();
    const now = new Date().toISOString();
    const req: ServiceRequest = {
      id: Math.max(0, ...db.requests.map((r) => r.id)) + 1,
      offering_id: offering.id,
      title: body.title,
      status: "submitted",
      priority: body.priority ?? "medium",
      form_data: body.form_data ?? {},
      form_schema_snapshot: offering.form_schema,
      requester_user_id: actor.id,
      // Contact defaults to the actor but is whatever the form sent — the
      // request still belongs to actor.id either way.
      contact_name: body.contact_name?.trim() || actor.display_name,
      contact_phone: body.contact_phone?.trim() || "",
      // Honour the caller's choice ONLY if it is one of their own entidades —
      // otherwise fall back to the primary. Mirrors the membership check B4/B5
      // must perform: filing under an entidade you don't belong to would widen
      // who can see the request.
      requester_entidade_id:
        (body.requester_entidade_id != null && actor.entidades?.some((e) => e.id === body.requester_entidade_id)
          ? body.requester_entidade_id
          : actor.entidades?.[0]?.id) ?? null,
      assignee_user_id: null,
      decided_by_user_id: null,
      decided_at: null,
      delivered_by_user_id: null,
      delivered_at: null,
      fulfilled_asset_type: "",
      fulfilled_asset_id: null,
      external_source: "",
      external_ref: "",
      external_url: "",
      cached_title: "",
      cached_status: "",
      cached_at: null,
      created_at: now,
      updated_at: now,
    };
    db.requests.push(req);
    db.events.push({
      id: Math.max(0, ...db.events.map((e) => e.id)) + 1,
      request_id: req.id, user_id: actor.id, user_name: actor.display_name,
      kind: "status", body: "Solicitação criada", from_status: "", to_status: "submitted", created_at: now,
    });
    return json(hydrateRequest(req), 201);
  }

  if (segs[0] === "service-requests" && segs.length >= 2) {
    const id = Number(segs[1]);
    const req = db.requests.find((r) => r.id === id);
    const visible = !!req && requestVisible(req);

    if (segs.length === 2) {
      if (method === "GET") {
        if (!req || !visible) return notFound(`service request ${id} not found`);
        const offering = db.offerings.find((o) => o.id === req.offering_id);
        const reqEvents = db.events.filter((e) => e.request_id === id).sort((a, b) => a.created_at.localeCompare(b.created_at));
        return json({ request: hydrateRequest(req), offering, events: reqEvents, can: abilitiesForRequest(req) });
      }
      if (method === "PATCH") {
        if (!req || !visible) return notFound(`service request ${id} not found`);
        if (!abilitiesForRequest(req).edit) return json({ error: "forbidden: cannot edit this request" }, 403);
        const body = await readJSON<PatchRequestBody>(request);
        if (body.title != null) req.title = body.title;
        if (body.priority != null) req.priority = body.priority;
        if (body.form_data != null) req.form_data = body.form_data;
        req.updated_at = new Date().toISOString();
        return json(hydrateRequest(req));
      }
    }

    if (segs.length === 3 && segs[2] === "transition" && method === "POST") {
      if (!req || !visible) return notFound(`service request ${id} not found`);
      const body = await readJSON<TransitionBody>(request);
      if (!canTransition(req.status, body.to)) {
        return json({ error: `illegal transition from "${req.status}" to "${body.to}"` }, 422);
      }
      const actor = currentUser();
      const now = new Date().toISOString();
      const from = req.status;
      req.status = body.to;
      req.updated_at = now;
      if (body.assignee_user_id != null) req.assignee_user_id = body.assignee_user_id;
      if (body.to === "approved" || body.to === "rejected") {
        req.decided_by_user_id = actor.id;
        req.decided_at = now;
      }
      if (body.to === "delivered") {
        req.delivered_by_user_id = actor.id;
        req.delivered_at = now;
        if (body.fulfilled_asset_type) req.fulfilled_asset_type = body.fulfilled_asset_type;
        if (body.fulfilled_asset_id != null) req.fulfilled_asset_id = body.fulfilled_asset_id;
      }
      db.events.push({
        id: Math.max(0, ...db.events.map((e) => e.id)) + 1,
        request_id: id, user_id: actor.id, user_name: actor.display_name,
        kind: "status", body: body.note ?? "", from_status: from, to_status: body.to, created_at: now,
      });
      return json(hydrateRequest(req));
    }

    if (segs.length === 3 && segs[2] === "comments" && method === "POST") {
      if (!req || !visible) return notFound(`service request ${id} not found`);
      const body = await readJSON<CommentBody>(request);
      const actor = currentUser();
      const now = new Date().toISOString();
      const event: RequestEvent = {
        id: Math.max(0, ...db.events.map((e) => e.id)) + 1,
        request_id: id, user_id: actor.id, user_name: actor.display_name,
        kind: "comment", body: body.body, from_status: "", to_status: "", created_at: now,
      };
      db.events.push(event);
      return json(event, 201);
    }

    if (segs.length === 4 && segs[2] === "glpi" && segs[3] === "refresh" && method === "POST") {
      if (!req || !visible) return notFound(`service request ${id} not found`);
      if (req.external_source === "glpi") req.cached_at = new Date().toISOString();
      return json(hydrateRequest(req));
    }
  }

  console.warn(`mock: no handler for ${method} /api/${p}`);
  return notFound(`mock: no handler for ${method} /api/${p}`);
}

type RouteContext = { params: Promise<{ path: string[] }> };

async function handle(method: string, request: NextRequest, ctx: RouteContext): Promise<Response> {
  const { path } = await ctx.params;
  return dispatch(method, request, path ?? []);
}

export async function GET(request: NextRequest, ctx: RouteContext) { return handle("GET", request, ctx); }
export async function POST(request: NextRequest, ctx: RouteContext) { return handle("POST", request, ctx); }
export async function PUT(request: NextRequest, ctx: RouteContext) { return handle("PUT", request, ctx); }
export async function PATCH(request: NextRequest, ctx: RouteContext) { return handle("PATCH", request, ctx); }
export async function DELETE(request: NextRequest, ctx: RouteContext) { return handle("DELETE", request, ctx); }
