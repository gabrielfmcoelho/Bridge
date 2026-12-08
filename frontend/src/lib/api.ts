const API_BASE =
  process.env.NEXT_PUBLIC_USE_MOCK_API === "1"
    ? "/mock"
    : process.env.NEXT_PUBLIC_API_URL || "";

export type OperationLog = {
  id: number;
  host_id: number;
  user_id: number;
  user_name: string;
  operation_type: string;
  auth_method?: string;
  status: string;
  output: string;
  created_at: string;
};

export type RemoteKeyInfo = {
  name: string;
  type: string;
  fingerprint: string;
  source: string;
};

/** A host's pinned SSH host key: Bridge refuses the host when it shows another. */
export type SSHHostKeyPin = {
  fingerprint: string;
  key_type: string;
  pinned_at: string | null;
};

/** One host key pinned on several hosts (VMs cloned from one template). */
export type SharedSSHHostKey = {
  fingerprint: string;
  key_type: string;
  hosts: { id: number; oficial_slug: string; nickname: string }[];
};

export type DockerStatusType = {
  installed: boolean;
  docker_version?: string;
  compose_version?: string;
  user_in_group: boolean;
  needs_sudo: boolean;
  group_fix_applied?: boolean;
  message: string;
};

export type SystemdServiceType = {
  unit: string;
  description?: string;
  is_native: boolean;
};

export type InstalledPackageType = {
  name: string;
  version: string;
  source: string;
};

export type CronJob = {
  source: string;       // "system" | "/etc/cron.d/<f>" | "/etc/cron.<period>" | "user:<name>" | "anacron" | "timer"
  kind: string;         // "cron" | "anacron" | "timer"
  schedule: string;
  user?: string;
  command: string;
  next_run?: string;
  last_run?: string;
  disabled?: boolean;
  missing_binary?: boolean;
};

export type CronInfo = {
  daemon_installed: boolean;
  daemon_active: boolean;
  daemon_enabled: boolean;
  daemon_name?: string;
  jobs?: CronJob[];
};

export type Agent = {
  name: string;
  label: string;
  vendor?: string;
  category: string;          // monitoring|logging|security|inventory|config-mgmt|backup|cloud|orchestration|remote-access
  state?: string;            // active|inactive|failed|running|stopped
  enabled?: boolean;
  unit?: string;
  instance?: string;         // app-server instance: unit or install dir
  apps?: string[];           // applications deployed on it
  pid?: number;
  version?: string;
  package?: string;
  ports?: number[];
  config_path?: string;
  sources?: string[];        // ["systemd","process","package","port"]
};

export type DiscoveredService = {
  name: string;
  label: string;
  vendor?: string;
  kind: string;              // web|proxy|database|cache|queue|dns|mail|file-sharing|directory|runtime|analytics|logging
  state?: string;            // active|inactive|failed|running|stopped
  enabled?: boolean;
  unit?: string;
  pid?: number;
  version?: string;
  package?: string;
  ports?: number[];
  container_id?: string;
  container_image?: string;
  sources?: string[];        // ["systemd","process","package","port","container"]
  host_running?: boolean;    // a live instance outside any container cgroup
  host_ports?: number[];     // the subset of ports owned by that host instance
  instance?: string;         // app-server instance: unit or install dir
  apps?: string[];           // applications deployed on it
};

export type NginxCleanupStepType = {
  name: string;
  status: string;
  output?: string;
};

export type NginxCleanupStatusType = {
  found: boolean;
  is_native: boolean;
  is_container: boolean;
  backup_path?: string;
  steps: NginxCleanupStepType[];
  package_manager?: string;
  message: string;
};

export type NetworkPortCheck = {
  port: number;
  ok: boolean;
  latency_ms: number;
  error?: string;
};

export type NetworkPingCheck = {
  ok: boolean;
  skipped: boolean;
  latency_ms?: number;
  output?: string;
  error?: string;
};

export type NetworkTestResult = {
  success: boolean;
  hostname: string;
  ping: NetworkPingCheck;
  ssh_port: NetworkPortCheck;
  custom_port?: NetworkPortCheck;
  error?: string;
};

export type VMInfoType = {
  cpu: string; cpu_usage: string;
  ram: string; ram_used: string; ram_percent: string;
  storage: string; storage_used: string; disk_percent: string;
  os: string; kernel: string; uptime: string; hostname_remote: string;
  arch?: string; reboot_required?: boolean;
  load_avg: string; logged_users: string; public_ip: string;
  swap_total: string; swap_used: string;
  last_logins: string[]; services: string[]; service_details: string[];
  containers: string[]; container_stats: string[]; ports: string[];
  warnings?: string[];
  process_details?: ProcessDetail[];
  ssh_keys?: SSHKeyInfoScan[];
  systemd_services?: SystemdServiceType[];
  installed_packages?: InstalledPackageType[];
  cron_jobs?: string[];
  cron?: CronInfo;
  agents?: Agent[];
  service_inventory?: DiscoveredService[];
  resource_top?: ResourceUsageSnapshot;
  firewall_status?: string;
  remote_users?: RemoteUserInfo[];
  port_owners?: PortOwner[];
  parsed_containers?: ParsedContainer[];
  /** false: `docker ps` did not answer, so an empty container list means "not checked". */
  containers_known?: boolean;
  ssh_auth_policy?: SSHAuthPolicy;
  web_servers?: WebServer[];
  /** Remotes of git checkouts on the host and in containers. null = probe didn't run. */
  git_remotes?: GitRemote[] | null;
  /** Some part of the git probe stopped early: the list may miss repos. */
  git_remotes_partial?: boolean;
  /** Every partition (storage.go); storage / disk_percent sum them / take the fullest. */
  filesystems?: Filesystem[];
  disks?: BlockDisk[];
  volume_groups?: VolumeGroup[];
  /** Mount of the fullest local filesystem — the one disk_percent is about. */
  disk_fullest?: string;
  /** What a release would trip over, with its warnings. null = probe didn't run. */
  release_risks?: import("./types").ReleaseRisks | null;
  /** Heavier non-secret enrichment (outbound flows, patch freshness). null/absent = probe didn't run (quick test). */
  deep_facts?: DeepFacts | null;
};

/** Non-secret "deep facts" — only populated in a background scan. */
export type DeepFacts = {
  outbound?: OutboundFlows;
  patch?: PatchFreshness;
  /** A2 per-site access/error-log traffic: "is anyone actually using it?" */
  sites?: SiteTraffic[];
  /** A6 Virtualmin/Webmin control panels. */
  panels?: ControlPanels;
  /** A7 per-docroot code fingerprint. */
  code?: CodeFingerprint[];
  /** A8 owner clues. */
  owner?: OwnerClues;
  /** A10 firewall reality. */
  firewall?: Firewall;
  /** A11 mail/DNS role: what a generic VM actually is. */
  roles?: HostRoles;
};

export type OutboundFlows = {
  /** Transfer destinations found in the scripts cron jobs run (credentials stripped). */
  scripts?: ScriptFlow[];
  /** Established outbound TCP connections (not the host's own listeners). */
  connections?: OutboundConn[];
};

export type ScriptFlow = {
  script: string;
  program: string;
  /** Destination host[:path] or URL host, credentials removed on the VM. */
  target: string;
};

export type OutboundConn = {
  peer: string;
  port?: number;
  process?: string;
  /** Peer is a public (non-RFC1918) address. */
  public?: boolean;
};

export type PatchFreshness = {
  manager?: string;
  /** Unix seconds of the last successful package-index refresh. */
  last_index_update?: number;
  last_upgrade?: number;
  auto_updates?: string;
  auto_updates_on?: boolean;
  upgradable?: number;
  /** Auto-updates on but the index is stale: patching is broken, not just outdated. */
  stale?: boolean;
};

/**
 * A2 access/error-log aggregates for one web site. Everything is a count or a
 * first-path-segment label — no client IP, query string or User-Agent leaves
 * the VM.
 */
export type SiteTraffic = {
  site: string;
  /** virtualmin | apache | nginx */
  server?: string;
  access_log?: string;
  /** Requests in the window (~30 d). */
  requests?: number;
  /** Distinct days seen in the window. */
  days?: number;
  /** Requests / active day — the headline. */
  per_day?: number;
  status_2xx?: number;
  status_3xx?: number;
  status_4xx?: number;
  status_5xx?: number;
  /** Requests with a browser-like User-Agent. */
  human?: number;
  /** The rest (bots, tools, no UA). */
  bot?: number;
  /** Requests from an RFC1918 client (count only). */
  private_ips?: number;
  /** Requests from a public client (count only). */
  public_ips?: number;
  /** Unix (day) of the newest request seen. */
  last_seen?: number;
  top_paths?: PathCount[];
  errors?: ErrorSig[];
  /** The log was larger than the byte cap or has compressed rotations: the window may be short. */
  partial?: boolean;
};

export type PathCount = {
  /** First path segment, "/" for root; never a query string. */
  path: string;
  count: number;
};

export type ErrorSig = {
  /** Allowlisted category: disk-full, php-error, not-found… */
  category: string;
  count: number;
};

/** A6 Virtualmin/Webmin: counts and names only, never a password or a client IP. */
export type ControlPanels = {
  /** virtualmin | webmin */
  installed?: string[];
  domains?: PanelDomain[];
  users?: string[];
  failed_logins?: PanelFailedLogins;
};
export type PanelDomain = {
  name: string;
  owner?: string;
  created?: number;
  disabled?: boolean;
  disabled_time?: number;
  disabled_reason?: string;
  contact?: string;
  letsencrypt?: boolean;
};
export type PanelFailedLogins = { private?: number; public?: number };

/** A7 one web docroot's apps, newest code mtime and upload directories. */
export type CodeFingerprint = {
  docroot: string;
  apps?: CodeApp[];
  newest_mtime?: number;
  uploads?: UploadDir[];
};
export type CodeApp = {
  /** Relative to the docroot; "" = the docroot itself. */
  path?: string;
  /** wordpress|laravel|codeigniter3|codeigniter4|joomla|drupal|moodle|scriptcase */
  framework: string;
  version?: string;
};
export type UploadDir = {
  dir: string;
  size_bytes?: number;
  newest?: number;
  files?: number;
};

/** A8 owner leads — each with its source. No client IP, key material or filename. */
export type OwnerClues = {
  last_logins?: OwnerLast[];
  gecos?: OwnerGecos[];
  sudoers?: string[];
  auth_keys?: OwnerAuthKey[];
  ftp?: OwnerFTP[];
};
export type OwnerLast = { user: string; when: number };
export type OwnerGecos = { user: string; gecos: string };
export type OwnerAuthKey = { user: string; comment: string };
export type OwnerFTP = { user: string; month: string; upload: number };

/** A10 firewall reality: ufw AND firewalld/nft, iptables, fail2ban, admin ports. */
export type Firewall = {
  ufw?: FirewallTool;
  firewalld?: FirewallTool;
  nft?: FirewallTool;
  iptables_rules?: number;
  fail2ban?: F2bJail[];
  admin_ports?: AdminPort[];
};
export type FirewallTool = { active: boolean; rules?: number };
export type F2bJail = { jail: string; banned?: number };
/** exposure: all | one-ip | loopback */
export type AdminPort = { port: number; exposure: string };

/** A11 the VM's stated server role. Each sub-object is absent when its software isn't present. */
export type HostRoles = {
  mail?: MailRole;
  dns?: DNSRole;
};
/** Postfix/Dovecot: daemons, accepted domains, relay host, delivery counts (no recipient) and login counts. */
export type MailRole = {
  postfix?: boolean;
  dovecot?: boolean;
  destinations?: string[];
  relayhost?: string;
  sent?: number;
  bounced?: number;
  deferred?: number;
  imap_logins?: number;
  pop3_logins?: number;
  per_day?: MailDay[];
};
export type MailDay = { day: string; sent?: number; bounced?: number };
/** BIND: authoritative zones (master/slave) versus a recursive resolver. */
export type DNSRole = {
  named?: boolean;
  authoritative?: string[];
  recursion?: boolean;
};

export type Filesystem = {
  mount: string; device: string; fstype: string;
  size_bytes: number; used_bytes: number; avail_bytes: number; used_pct: number;
  /** NFS/CIFS…: listed, never counted. size_bytes 0 = didn't answer in time. */
  network?: boolean;
  /** ext4's error counter: the kernel found it corrupt; only fsck clears it. */
  errors?: number;
  /** First of those errors, unix seconds. */
  errors_since?: number;
};
export type BlockDisk = { name: string; size_bytes: number; unused?: boolean };
export type VolumeGroup = { name: string; size_bytes: number; free_bytes: number };

/** nginx / Apache / php-fpm found by the scan, on the host or in a container. */
/** A Kong node the scan reached through its Admin API (web server kind "kong"). */
export type KongNode = {
  prefix: string;
  version?: string;
  /** postgres, or "off" for DB-less. */
  database?: string;
  db_host?: string;
  db_port?: number;
  /** Absent when Kong doesn't report it (DB-less, older versions). */
  db_reachable?: boolean;
  connections_active?: number;
  total_requests?: number;
  proxy_ports?: number[];
  /** Admin API, Kong Manager and status listeners. */
  admin_ports?: number[];
  services: number;
  routes: number;
  upstreams?: { name: string; targets?: { target: string; health?: string }[] }[];
};

/** An APISIX node the scan reached through its Control API (web server kind "apisix"). */
export type APISIXNode = {
  prefix: string;
  version?: string;
  routes: number;
  upstreams: number;
  /** Enabled routes whose upstream the node didn't tell: they became no site. */
  unlinked?: number;
  /** What the Control API refused or didn't answer. */
  warnings?: string[];
};

export type WebServer = {
  kind: "nginx" | "apache" | "php-fpm" | "kong" | "apisix" | "traefik";
  container?: string;
  container_id?: string;
  container_image?: string;
  sites?: WebSite[];
  pools?: FPMPool[];
  /** Host server whose systemd unit isn't running: its names create no DNS. */
  stopped?: boolean;
  error?: string;
  /** Kong only: the node's status; its routes are the sites. */
  kong?: KongNode;
  /** The node (kind "apisix" only); its routes are `sites`. */
  apisix?: APISIXNode;
};

export type WebSite = {
  names?: string[];
  listen?: number[];
  tls?: boolean;
  root?: string;
  proxy?: string[];
  fastcgi?: string[];
  /** nginx: each location with its own targets (proxy/fastcgi stay the union). */
  locations?: { path: string; proxy?: string[]; fastcgi?: string[] }[];
  /** Apache: config file:line. */
  source?: string;
};

export type FPMPool = { name: string; listen?: string };

/** One remote of a git checkout (the working tree at `path`), credentials stripped. */
export type GitRemote = {
  container?: string;
  container_image?: string;
  path: string;
  name: string;
  url: string;
  /** HEAD of the checkout (40 or 64 hex) and its branch (absent when detached). */
  commit?: string;
  branch?: string;
  /** Unix seconds of the last clone, pull or fetch, and which one. */
  pulled_at?: number;
  pull_kind?: "clone" | "pull" | "fetch";
};

/** What the scan's web-server step did to DNS records (POST /api/ssh/test). */
export type WebDNSSummary = {
  names: number; created: number; linked: number; service_links: number; unresolved: number; trashed: number;
};

export type SSHAuthPolicy = {
  password_auth?: string;           // "yes" | "no"
  kbd_interactive_auth?: string;
  use_pam?: string;
  permit_root_login?: string;       // "yes" | "no" | "prohibit-password" | "forced-commands-only"
  pubkey_auth?: string;
  authentication_methods?: string;
  allow_users?: string[];
  allow_groups?: string[];
  deny_users?: string[];
  deny_groups?: string[];
  source?: string;                  // "sshd -T" | "sshd -T (sudo)" | "sshd_config"
  directive_sources?: Record<string, DirectiveSource[]>;
};

export type DirectiveSource = {
  file: string;
  line: number;
  value?: string;
};

export type DockerContainerLogInfo = {
  id: string;
  name: string;
  image: string;
  log_path?: string;
  size_bytes: number;
  human_size?: string;
  log_driver?: string;
  log_options?: Record<string, string>;
  has_rotation: boolean;
};

export type ResourceProcess = {
  pid: number;
  user: string;
  cpu_percent: number;
  mem_percent: number;
  rss_bytes: number;
  command: string;
};

export type ResourceDiskItem = {
  path: string;
  size_bytes: number;
  human_size?: string;
};

export type ResourceUsageSnapshot = {
  top_cpu?: ResourceProcess[];
  top_mem?: ResourceProcess[];
  top_disk?: ResourceDiskItem[];
};

export type DockerLogsReport = {
  log_driver: string;
  log_options?: Record<string, string>;
  daemon_json_path?: string;
  daemon_json_exists: boolean;
  daemon_log_driver?: string;
  daemon_log_opts?: Record<string, string>;
  daemon_json_unclean?: boolean;
  containers?: DockerContainerLogInfo[];
  total_log_bytes: number;
  largest_log_bytes: number;
  unbounded_containers: number;
  rotation_configured: boolean;
  risk_level: "ok" | "warning" | "critical" | string;
  recommendation?: string;
};

export type ParsedContainer = {
  id: string;
  name: string;
  image: string;
  status: string;
  ports: string;
};

export type PortOwner = {
  port: number;
  process?: string;
  owner_type?: "container" | "nginx" | "process" | "docker" | string;
  owner_name?: string;
  target?: string;
};

export type LoginEntry = {
  from: string;
  when: string;
};

export type RemoteUserInfo = {
  name: string;
  uid: number;
  shell?: string;
  home?: string;
  has_login: boolean;
  is_current?: boolean;
  password_status?: string; // "P" | "L" | "NP" | "" (unknown)
  // Up to 5 most-recent SSH logins for this user, grouped server-side.
  // Absent on legacy scans — the frontend falls back to grouping
  // info.last_logins client-side when this field isn't present.
  last_logins?: LoginEntry[];
};

export type SSHKeyInfoScan = {
  user?: string; // owning account; absent on legacy scans
  name: string;
  type: string;
  fingerprint: string;
  source: string; // "authorized_keys" or "private_key"
  managed?: boolean;
  managed_name?: string;
};

export type CoolifyServer = {
  uuid: string;
  name: string;
  description: string;
  ip: string;
  user: string;
  port: number;
  is_reachable: boolean;
  is_usable: boolean;
};

export type ProcessDetail = {
  pid: string;
  user: string;
  cpu: string;
  mem: string;
  command: string;
  cwd: string;
  started_via: string;
  venv?: string;
  ports?: string;
  unit?: string;
};

// Default per-request timeout. Generous enough for long SSH scans
// (captureVMInfo runs many sequential commands), but bounded so that a
// stalled fetch — dropped TCP, dev-proxy ECONNRESET, hung backend —
// surfaces as a deterministic Error instead of waiting forever. Callers
// can override via the third arg (e.g. cheap reads can pass 30000).
const DEFAULT_REQUEST_TIMEOUT_MS = 120000;

/** Error thrown by every `request()`-backed call, carrying the HTTP status. */
export class ApiError extends Error {
  status: number;
  /** The body's stable "code", when the route sends one (share uploads' refusals). */
  code?: string;
  constructor(message: string, status: number, code?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

/** Throws the ApiError of a failed response (body `{error, code?}`). */
async function throwIfNotOk(res: Response) {
  if (res.ok) return;
  const body = await res.json().catch(() => ({}));
  // Carry the HTTP status on the Error so callers can tell "gone / not
  // yours" (404) from "broken" (5xx) without string-matching the message.
  throw new ApiError(body.error || `Request failed: ${res.status}`, res.status, body.code);
}

/** Fetches a file the API serves as an attachment and saves it as `name`. */
export async function downloadFile(path: string, name: string, headers?: HeadersInit) {
  const res = await fetch(`${API_BASE}${path}`, { credentials: "include", headers });
  await throwIfNotOk(res);
  const url = URL.createObjectURL(await res.blob());
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  URL.revokeObjectURL(url);
}

// Pages that work without a session; a 401 there is expected, not an expiry.
const PUBLIC_PATHS = ["/login", "/setup", "/share/"];
let checkingSession = false;

/** After a 401: if the session is really gone (not just a bad integration
 *  token, which GitLab also answers with 401), go to /login and come back. */
async function onUnauthorized() {
  if (typeof window === "undefined" || checkingSession) return;
  const { pathname, search } = window.location;
  if (PUBLIC_PATHS.some((p) => pathname.startsWith(p))) return;
  checkingSession = true;
  try {
    const res = await fetch(`${API_BASE}/api/auth/status`, { credentials: "include" });
    const status = await res.json();
    if (!status.authenticated && !status.setup_required) {
      window.location.assign(`/login?next=${encodeURIComponent(pathname + search)}`);
    }
  } catch {
    // Server unreachable: leave the page as it is; the request's own error shows.
  } finally {
    checkingSession = false;
  }
}

async function request<T>(
  path: string,
  options: RequestInit = {},
  timeoutMs: number = DEFAULT_REQUEST_TIMEOUT_MS
): Promise<T> {
  const controller = new AbortController();
  // Track the abort cause so callers can distinguish a real cancellation
  // (their AbortController.abort()) from our own timeout fallback. Without
  // this, the batch-scan stop button looks identical to a 120s timeout.
  let timedOut = false;
  let externallyAborted = false;
  if (options.signal) {
    if (options.signal.aborted) {
      externallyAborted = true;
      controller.abort();
    } else {
      options.signal.addEventListener("abort", () => {
        externallyAborted = true;
        controller.abort();
      }, { once: true });
    }
  }
  const timer = setTimeout(() => {
    timedOut = true;
    controller.abort();
  }, timeoutMs);
  try {
    const res = await fetch(`${API_BASE}${path}`, {
      ...options,
      credentials: "include",
      signal: controller.signal,
      headers: {
        "Content-Type": "application/json",
        ...options.headers,
      },
    });
    if (res.status === 401) void onUnauthorized();
    await throwIfNotOk(res);
    // 204 (deletes) has no body to parse.
    return res.status === 204 ? (undefined as T) : res.json();
  } catch (err) {
    if (err instanceof DOMException && err.name === "AbortError") {
      // Caller cancellation re-throws as a fresh AbortError so the
      // upstream catch block can `err.name === "AbortError"` without
      // worrying about DOMException quirks across realms.
      if (externallyAborted) throw new DOMException("Request aborted by caller", "AbortError");
      if (timedOut) throw new Error(`Request timed out after ${timeoutMs}ms`);
    }
    throw err;
  } finally {
    clearTimeout(timer);
  }
}

export const api = {
  get: <T>(path: string) => request<T>(path),
  // getList unwraps the R4 list envelope {data,meta} and returns the bare
  // array. The backend treats a missing per_page as "unbounded" (returns all),
  // so a plain getList gives the full set — exactly what dropdowns/selects and
  // every existing array consumer expect. No call-site changes needed.
  getList: <T>(path: string) => request<ListEnvelope<T>>(path).then((r) => r.data),
  // getListPaginated keeps the envelope (data + meta) for table pages that
  // drive server-side pagination; pass ?page=&per_page= in the path.
  getListPaginated: <T>(path: string) => request<ListEnvelope<T>>(path),
  post: <T>(path: string, data?: unknown) =>
    request<T>(path, { method: "POST", body: data ? JSON.stringify(data) : undefined }),
  put: <T>(path: string, data: unknown) =>
    request<T>(path, { method: "PUT", body: JSON.stringify(data) }),
  patch: <T>(path: string, data: unknown) =>
    request<T>(path, { method: "PATCH", body: JSON.stringify(data) }),
  delete: <T>(path: string) => request<T>(path, { method: "DELETE" }),
};

// Auth
export const authAPI = {
  status: () => api.get<import("./types").AuthStatus>("/api/auth/status"),
  setup: (data: { username: string; password: string; display_name: string }) =>
    api.post("/api/auth/setup", data),
  login: (data: { username: string; password: string; provider?: string }) =>
    api.post<{ user: unknown; token: string }>("/api/auth/login", data),
  logout: () => api.post("/api/auth/logout"),
  me: () => api.get<import("./types").User>("/api/auth/me"),
  // Home page preferences: an opaque JSON object, {} until onboarding (app/_home/homeModel.ts).
  homePrefs: () => api.get<unknown>("/api/auth/me/home"),
  setHomePrefs: (prefs: object) => api.put<unknown>("/api/auth/me/home", prefs),
};

// R4 list envelope: { data: [...], meta: { page, per_page, total } }.
export interface ListEnvelope<T> {
  data: T[];
  meta: { page: number; per_page: number; total: number };
}

// Back-compat alias — the flat shape was replaced by the nested envelope.
// Read pagination via `.meta.total` / `.meta.page` now.
export type PaginatedResponse<T> = ListEnvelope<T>;

// Hosts
export const hostsAPI = {
  list: (params?: Record<string, string>) => {
    const qs = params ? "?" + new URLSearchParams(params).toString() : "";
    return api.getList<import("./types").Host>(`/api/hosts${qs}`);
  },
  listPaginated: (params?: Record<string, string>) => {
    const qs = params ? "?" + new URLSearchParams(params).toString() : "";
    return api.getListPaginated<import("./types").Host>(`/api/hosts${qs}`);
  },
  get: (slug: string) =>
    api.get<{
      host: import("./types").Host;
      tags: string[];
      orchestrator: import("./types").Orchestrator | null;
      dns_records: import("./types").DNSRecord[];
      services: import("./types").Service[];
      projects: import("./types").Project[];
      last_scan: { id: number; data: string; scanned_at: string } | null;
      responsaveis: import("./types").HostResponsavel[];
      chamados: import("./types").HostChamado[];
      entidades?: import("./types").AssetGrants;
      web_routes?: { outbound: import("./types").WebRoute[] | null; inbound: import("./types").WebRoute[] | null };
    }>(`/api/hosts/${slug}`),
  create: (data: Partial<import("./types").Host> & { password?: string; tags?: string[]; dns_ids?: number[]; service_ids?: number[]; project_ids?: number[]; } & import("./types").AssetGrantsInput) =>
    api.post<import("./types").Host>("/api/hosts", data),
  update: (slug: string, data: Partial<import("./types").Host> & { password?: string; tags?: string[]; dns_ids?: number[]; service_ids?: number[]; project_ids?: number[]; } & import("./types").AssetGrantsInput) =>
    api.put<import("./types").Host>(`/api/hosts/${slug}`, data),
  delete: (slug: string) => api.delete(`/api/hosts/${slug}`),
  getPassword: (slug: string) => api.get<{ password: string }>(`/api/hosts/${slug}/password`),
  // Soft-delete trash (R3). delete() now soft-deletes; trash() lists the
  // soft-deleted rows and restore() un-deletes one (cascade-restoring secrets).
  trash: () => api.getList<import("./types").Host>("/api/hosts/trash"),
  restore: (id: number) => api.post(`/api/hosts/${id}/restore`),
};

// Host Alerts (manual)
export const hostAlertsAPI = {
  list: (slug: string) =>
    api.getList<import("./types").HostAlert>(`/api/hosts/${slug}/alerts`),
  create: (slug: string, data: { type: string; level: string; message: string; description?: string; source?: string }) =>
    api.post<import("./types").HostAlert>(`/api/hosts/${slug}/alerts`, data),
  update: (slug: string, id: number, data: { type: string; level: string; message: string; description?: string }) =>
    api.put<import("./types").HostAlert>(`/api/hosts/${slug}/alerts/${id}`, data),
  conclude: (slug: string, id: number) =>
    api.post(`/api/hosts/${slug}/alerts/${id}/conclude`, {}),
  delete: (slug: string, id: number) =>
    api.delete(`/api/hosts/${slug}/alerts/${id}`),
};

// Host Chamados
export const hostChamadosAPI = {
  list: (slug: string) =>
    api.getList<import("./types").HostChamado>(`/api/hosts/${slug}/chamados`),
  create: (slug: string, data: { chamado_id: string; title: string; status: string; user_id: number; date: string }) =>
    api.post<import("./types").HostChamado>(`/api/hosts/${slug}/chamados`, data),
  update: (slug: string, id: number, data: { chamado_id: string; title: string; status: string; user_id: number; date: string }) =>
    api.put<import("./types").HostChamado>(`/api/hosts/${slug}/chamados/${id}`, data),
  delete: (slug: string, id: number) =>
    api.delete(`/api/hosts/${slug}/chamados/${id}`),
};

// DNS
/** The daily routine's settings (Settings › Rotinas). time is HH:MM in timezone (IANA); last_* are read-only. */
export type RoutineSettings = {
  enabled: boolean;
  time: string;
  timezone: string;
  sync_coolify: boolean;
  scan_dns: boolean;
  scan_hosts: boolean;
  last_day: string;
  last_result: string;
};

export const routinesAPI = {
  get: () => api.get<RoutineSettings>("/api/settings/routines"),
  // Partial: an omitted field keeps its value. 400: bad time or timezone.
  update: (data: Partial<Omit<RoutineSettings, "last_day" | "last_result">>) => api.put<RoutineSettings>("/api/settings/routines", data),
  // Starts what the routine scans, now, in the background (202).
  runNow: () => api.post<{ status: string }>("/api/settings/routines/run"),
};

export const dnsAPI = {
  list: () => api.getList<import("./types").DNSRecord>("/api/dns"),
  listPaginated: (params: Record<string, string>) => api.getListPaginated<import("./types").DNSRecord>(`/api/dns?${new URLSearchParams(params).toString()}`),
  get: (id: number) => api.get<{ dns_record: import("./types").DNSRecord; tags: string[]; host_ids: number[]; service_ids?: number[]; project_ids?: number[]; responsaveis: import("./types").EntityResponsavel[]; entidades?: import("./types").AssetGrants; web_routes?: import("./types").WebRoute[] }>(`/api/dns/${id}`),
  create: (data: Partial<import("./types").DNSRecord> & { tags?: string[]; host_ids?: number[]; service_ids?: number[]; project_ids?: number[]; responsaveis?: import("./types").EntityResponsavelInput[] } & import("./types").AssetGrantsInput) =>
    api.post<import("./types").DNSRecord>("/api/dns", data),
  update: (id: number, data: Partial<import("./types").DNSRecord> & { tags?: string[]; host_ids?: number[]; service_ids?: number[]; project_ids?: number[]; responsaveis?: import("./types").EntityResponsavelInput[] } & import("./types").AssetGrantsInput) =>
    api.put<import("./types").DNSRecord>(`/api/dns/${id}`, data),
  delete: (id: number) => api.delete(`/api/dns/${id}`),
  trash: () => api.getList<import("./types").DNSRecord>("/api/dns/trash"),
  restore: (id: number) => api.post(`/api/dns/${id}/restore`),
  // Probes every visible https record synchronously — can outlive the 120s default.
  scanCerts: () => request<{ scanned: number; ok: number; failed: number; observed: number; online: number }>("/api/dns/cert-scan", { method: "POST" }, 10 * 60_000),
  scanCert: (id: number) => api.post<import("./types").DNSRecord>(`/api/dns/${id}/cert-scan`),
  proxyAliases: () => api.get<{ aliases: import("./types").DNSProxyAlias[] }>("/api/dns/proxy-aliases").then((r) => r.aliases),
  setProxyAliases: (aliases: import("./types").DNSProxyAlias[]) =>
    api.put<{ aliases: import("./types").DNSProxyAlias[] }>("/api/dns/proxy-aliases", { aliases }).then((r) => r.aliases),
};

// Bulk Import
export type ImportResult = {
  created: number;
  skipped: number;
  failed: number;
  errors?: { index: number; name: string; error: string }[];
};

export const importAPI = {
  hosts: (data: Record<string, unknown>[]) =>
    api.post<ImportResult>("/api/import/hosts", data),
  dns: (data: Record<string, unknown>[]) =>
    api.post<ImportResult>("/api/import/dns", data),
  auto: (payload: { type: string; data: Record<string, unknown>[] }) =>
    api.post<ImportResult>("/api/import", payload),
};

// Database Backup/Restore
export const backupAPI = {
  download: async () => {
    const res = await fetch(`${API_BASE}/api/backup`, { credentials: "include" });
    if (!res.ok) throw new Error("Backup failed");
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    const disposition = res.headers.get("Content-Disposition") || "";
    const match = disposition.match(/filename="(.+?)"/);
    a.download = match ? match[1] : `sshcm_backup_${new Date().toISOString().slice(0, 10)}.sshcmbak`;
    a.click();
    URL.revokeObjectURL(url);
  },
  restore: async (file: File) => {
    const form = new FormData();
    form.append("backup", file);
    const res = await fetch(`${API_BASE}/api/restore`, {
      method: "POST",
      credentials: "include",
      body: form,
    });
    if (!res.ok) {
      const body = await res.json().catch(() => ({}));
      throw new Error(body.error || "Restore failed");
    }
    return res.json() as Promise<{
      status: string;
      message: string;
      source_dialect?: "sqlite" | "postgres";
      target_dialect?: "sqlite" | "postgres";
      cross_dialect?: boolean;
      schema_version?: number;
      row_count?: number;
    }>;
  },
};

// Alert Settings
export const alertSettingsAPI = {
  get: () => api.get<import("./types").AlertThresholds>("/api/settings/alerts"),
  /** Partial: omitted thresholds keep their value. */
  update: (data: Partial<import("./types").AlertThresholds>) =>
    api.put<import("./types").AlertThresholds>("/api/settings/alerts", data),
};

// Projects
/** Project create/update body. The id lists replace the project's links when
 *  present (only among assets the caller can see); omit them to keep as is. */
type ProjectWrite = Partial<import("./types").Project> & {
  tags?: string[];
  responsaveis?: import("./types").EntityResponsavelInput[];
  service_ids?: number[];
  host_ids?: number[];
  dns_ids?: number[];
  coolify_links?: import("./types").ProjectCoolifyLink[];
  /** Ids only: the server fetches the names from Gestor. */
  gestor_links?: { gestor_projeto_id: number }[];
};

export const projectsAPI = {
  list: () => api.getList<import("./types").Project>("/api/projects"),
  // Server-side filtered/sorted/paginated page (table view). Params: search,
  // situacao, tag, sort_by, sort_dir, page, per_page.
  listPaginated: (params: Record<string, string>) =>
    api.getListPaginated<import("./types").Project>(`/api/projects?${new URLSearchParams(params).toString()}`),
  get: (id: number) =>
    api.get<{
      project: import("./types").Project;
      tags: string[];
      responsaveis: import("./types").EntityResponsavel[];
      services: import("./types").Service[];
      host_ids: number[];
      dns_ids: number[];
      /** Linked to the project itself, not reached through a service. */
      direct_host_ids?: number[];
      direct_dns_ids?: number[];
      entidades?: import("./types").AssetGrants;
      coolify_links?: import("./types").ProjectCoolifyLink[];
      gestor_links?: import("./types").ProjectGestorLink[];
    }>(`/api/projects/${id}`),
  create: (data: ProjectWrite) =>
    api.post<import("./types").Project>("/api/projects", data),
  update: (id: number, data: ProjectWrite) =>
    api.put<import("./types").Project>(`/api/projects/${id}`, data),
  delete: (id: number) => api.delete(`/api/projects/${id}`),
  trash: () => api.getList<import("./types").Project>("/api/projects/trash"),
  restore: (id: number) => api.post(`/api/projects/${id}/restore`),
};

// Services
export const servicesAPI = {
  list: () => api.getList<import("./types").Service>("/api/services"),
  listPaginated: (params: Record<string, string>) =>
    api.getListPaginated<import("./types").Service>(`/api/services?${new URLSearchParams(params).toString()}`),
  get: (id: number) =>
    api.get<{
      service: import("./types").Service;
      tags: string[];
      host_ids: number[];
      dns_ids: number[];
      depends_on_ids: number[];
      dependent_ids: number[];
      responsaveis: import("./types").EntityResponsavel[];
      entidades?: import("./types").AssetGrants;
    }>(`/api/services/${id}`),
  create: (data: Partial<import("./types").Service> & { tags?: string[]; host_ids?: number[]; dns_ids?: number[]; depends_on_ids?: number[]; responsaveis?: import("./types").EntityResponsavelInput[] }) =>
    api.post<import("./types").Service>("/api/services", data),
  update: (id: number, data: Partial<import("./types").Service> & { tags?: string[]; host_ids?: number[]; dns_ids?: number[]; depends_on_ids?: number[]; responsaveis?: import("./types").EntityResponsavelInput[] }) =>
    api.put<import("./types").Service>(`/api/services/${id}`, data),
  delete: (id: number) => api.delete(`/api/services/${id}`),
  fixate: (id: number) =>
    api.post<import("./types").Service>(`/api/services/${id}/fixate`),
  updateContainer: (id: number, data: { container_name: string; container_id: string }) =>
    api.put<import("./types").Service>(`/api/services/${id}/container`, data),
  trash: () => api.getList<import("./types").Service>("/api/services/trash"),
  restore: (id: number) => api.post(`/api/services/${id}/restore`),
};

// Orchestrators
export const orchestratorsAPI = {
  list: () => api.getList<import("./types").Orchestrator>("/api/orchestrators"),
  create: (data: Partial<import("./types").Orchestrator>) =>
    api.post<import("./types").Orchestrator>("/api/orchestrators", data),
  update: (id: number, data: Partial<import("./types").Orchestrator>) =>
    api.put<import("./types").Orchestrator>(`/api/orchestrators/${id}`, data),
  delete: (id: number) => api.delete(`/api/orchestrators/${id}`),
};

// SSH
// OS update runs (admin): background check / package / security upgrades.
export const osUpdateAPI = {
  start: (body: { kind: import("./types").OSUpdateKind; host_ids: number[]; reboot: boolean; concurrency: number; backup?: boolean; keep_backup?: boolean; update_first?: boolean; allow_no_backup?: boolean;
    backup_include?: string[]; backup_exclude?: string[] }) =>
    api.post<import("./types").OSUpdateRun>("/api/ssh/os-updates/runs", body),
  /** Newest first; with hostId, only the runs that include that host. */
  runs: (hostId?: number) => api.get<import("./types").OSUpdateRun[]>(`/api/ssh/os-updates/runs${hostId ? `?host_id=${hostId}` : ""}`),
  run: (id: number) => api.get<import("./types").OSUpdateRun>(`/api/ssh/os-updates/runs/${id}`),
  cancel: (id: number) => api.post<import("./types").OSUpdateRun>(`/api/ssh/os-updates/runs/${id}/cancel`),
  /** Per host, the newest run that counted pending upgrades. */
  latest: () => api.get<import("./types").OSUpdateResult[]>("/api/ssh/os-updates/latest"),
  /** Whether hosts can be backed up to MinIO first, and what a backup takes. */
  config: () => api.get<{ backup_available: boolean; backup_include: string[]; backup_exclude: string[]; retention_days: number; backup_prefix: string }>("/api/ssh/os-updates/config"),
  /** Kept backups: one host's (checked in MinIO), or each host's newest. */
  backups: (hostId?: number) => api.get<import("./types").OSUpdateResult[]>(`/api/ssh/os-updates/backups${hostId ? `?host_id=${hostId}` : ""}`),
  backupProfile: (slug: string) => api.get<import("./types").BackupProfileView>(`/api/hosts/${slug}/backup-profile`),
  /** Partial: an omitted list is kept, [] goes back to the default. */
  saveBackupProfile: (slug: string, body: { include?: string[]; exclude?: string[] }) =>
    api.put<import("./types").BackupProfileView>(`/api/hosts/${slug}/backup-profile`, body),
  /** A one-hour link straight to MinIO that downloads a kept backup. */
  backupLink: (runId: number, hostId: number) =>
    api.get<{ url: string; key: string; size?: number; expires_in: number }>(`/api/ssh/os-updates/runs/${runId}/hosts/${hostId}/backup`),
  /** Restores a kept backup onto its host (a run of kind "restore"). */
  restore: (body: { run_id: number; host_id: number; mode: "staging" | "paths"; paths: string[] }) =>
    api.post<import("./types").OSUpdateRun>("/api/ssh/os-updates/restores", body),
  deleteBackup: (runId: number, hostId: number) => api.delete(`/api/ssh/os-updates/runs/${runId}/hosts/${hostId}/backup`),
};

// Background scans (editor): one run over a set of hosts, on the server, so
// it outlives the tab. Each result's output is the scan's summary (JSON).
export const scanAPI = {
  start: (body: { host_ids: number[]; concurrency?: number; method?: "password" | "key" }) =>
    api.post<import("./types").OSUpdateRun>("/api/ssh/scans", body),
  /** The caller's runs (an admin's: everyone's), newest first. */
  list: (q: { active?: boolean; hostId?: number } = {}) =>
    api.get<import("./types").OSUpdateRun[]>(`/api/ssh/scans?active=${q.active ? 1 : 0}&host_id=${q.hostId ?? 0}`),
  run: (id: number) => api.get<import("./types").OSUpdateRun>(`/api/ssh/scans/${id}`),
  cancel: (id: number) => api.post<import("./types").OSUpdateRun>(`/api/ssh/scans/${id}/cancel`),
};

export const gatewayAPI = {
  list: () => api.get<{ gateways: import("./types").Gateway[] }>("/api/gateway").then((r) => r.gateways),
  gaps: () => api.get<import("./types").GatewayGaps>("/api/gateway/gaps"),
  routesForApi: (apiId: number) => api.getList<import("./types").GatewayRoute>(`/api/gateway/routes?api_id=${apiId}`),
  bypass: () => api.get<{ backends: import("./types").Backend[] }>("/api/gateway/bypass").then((r) => r.backends),
  bypassTraffic: (range: "24h" | "7d" | "30d") =>
    api.get<{ available: boolean; reason?: "not_configured" | "error"; backends: import("./types").BackendTraffic[] }>(
      `/api/gateway/bypass/traffic?range=${range}`,
    ),
};

export const sshAPI = {
  previewConfig: () => api.get<{ content: string }>("/api/ssh/preview-config"),
  generateConfig: () => api.post<{ status: string; host_count: number; path: string }>("/api/ssh/generate-config"),
  // signal lets the batch scanner cancel an in-flight scan when the
  // operator clicks Stop — the request hits its body, the abort propagates
  // to fetch, and the worker catches an AbortError instead of waiting for
  // the SSH op to time out at the default 120s.
  testConnection: (slug: string, method: "password" | "key", capture = false, signal?: AbortSignal) =>
    request<{ success: boolean; error?: string; vm_info?: VMInfoType; web_dns?: WebDNSSummary }>(
      `/api/ssh/test/${slug}`,
      {
        method: "POST",
        body: JSON.stringify({ method, capture }),
        ...(signal ? { signal } : {}),
      },
    ),
  networkTest: (slug: string, port?: number) =>
    api.post<NetworkTestResult>(`/api/ssh/network-test/${slug}`, port ? { port } : {}),
  fixDevNull: (slug: string, method: "password" | "key") =>
    api.post<{ success: boolean; method?: string; message?: string; output?: string; error?: string }>(`/api/ssh/fix-dev-null/${slug}`, { method }),
  dockerLogsInspect: (slug: string) =>
    api.post<{ success: boolean; method?: string; report?: DockerLogsReport; error?: string }>(`/api/ssh/docker-logs/${slug}`, {}),
  dockerLogsApplyRotation: (slug: string, opts: { max_size?: string; max_file?: number; driver?: string }) =>
    api.post<{ success: boolean; method?: string; message?: string; daemon_json?: string; error?: string }>(`/api/ssh/docker-logs-rotation/${slug}`, opts),
  // username "" / omitted: the SSH login user.
  setupSudoNopasswd: (slug: string, username?: string) =>
    api.post<{ success: boolean; message?: string; output?: string; error?: string; user_missing?: boolean }>(`/api/ssh/setup-sudo-nopasswd/${slug}`, { username }),
  // keySecretId: a shared vault key — the server installs its public half.
  createRemoteUser: (slug: string, username: string, pubKey: string, force = false, keySecretId?: number) =>
    api.post<{ success: boolean; message?: string; output?: string; error?: string; user_exists?: boolean }>(`/api/ssh/create-remote-user/${slug}`, { username, pub_key: pubKey, force, key_secret_id: keySecretId }),
  deleteRemoteUser: (slug: string, username: string, removeHome = false) =>
    api.post<{ success: boolean; message?: string; output?: string; error?: string; user_missing?: boolean; user_protected?: boolean }>(`/api/ssh/delete-remote-user/${slug}`, { username, remove_home: removeHome }),
  setupKey: (slug: string, data: {
    user?: string; password?: string; use_saved_password?: boolean;
    mode: "generate" | "existing"; existing_key_path?: string;
  }) => api.post<{ success: boolean; generated: boolean; public_key: string }>(`/api/ssh/setup-key/${slug}`, data),
  listKeys: () => api.get<{ PrivatePath: string }[]>("/api/ssh/keys"),
  downloadConfigURL: () => `${API_BASE}/api/ssh/download-config`,
  serverInfo: () => api.get<{
    hostname: string;
    user: string;
    home: string;
    config_path: string;
    is_local: boolean;
    message: string;
  }>("/api/ssh/server-info"),
  operationLogs: (slug: string, limit = 50) =>
    api.get<OperationLog[]>(`/api/ssh/operation-logs/${slug}?limit=${limit}`),
  listRemoteKeys: (slug: string) =>
    api.post<{ success: boolean; error?: string; keys?: RemoteKeyInfo[] }>(`/api/ssh/list-remote-keys/${slug}`),
  hostConfig: (slug: string, includeKey: boolean) =>
    api.get<{ config: string; host_key: SSHHostKeyPin | null }>(`/api/ssh/host-config/${slug}?include_key=${includeKey}`),
  // Admin: drop the pinned host key; the next successful login pins again.
  resetHostKey: (slug: string) => api.post<{ status: string }>(`/api/hosts/${slug}/ssh-host-key/reset`),
  sharedHostKeys: () => api.get<SharedSSHHostKey[]>("/api/ssh/host-keys/duplicates"),
  dockerSetup: (slug: string, fix: boolean) =>
    api.post<{ success: boolean; error?: string; status?: DockerStatusType }>(`/api/ssh/docker-setup/${slug}`, { fix }),
  nginxCleanup: (slug: string, purge: boolean) =>
    api.post<{ success: boolean; error?: string; status?: NginxCleanupStatusType }>(`/api/ssh/nginx-cleanup/${slug}`, { purge }),
  grafanaAgentSetup: (slug: string) =>
    api.post<{ success: boolean; error?: string; output?: string; message?: string }>(`/api/ssh/grafana-agent-setup/${slug}`),
};

// Custom SSH operations: admins manage the library, editors run them on a host.
type SSHCustomOpInput = Partial<Pick<import("./types").SSHCustomOperation, "name" | "description" | "script" | "use_sudo">>;
export const sshCustomOpsAPI = {
  list: () => api.getList<import("./types").SSHCustomOperation>("/api/ssh/custom-operations"),
  create: (data: SSHCustomOpInput) => api.post<import("./types").SSHCustomOperation>("/api/ssh/custom-operations", data),
  update: (id: number, data: SSHCustomOpInput) => api.put<import("./types").SSHCustomOperation>(`/api/ssh/custom-operations/${id}`, data),
  delete: (id: number) => api.delete(`/api/ssh/custom-operations/${id}`),
  run: (id: number, slug: string, params: Record<string, string>) =>
    api.post<{ success: boolean; error?: string; output?: string }>(`/api/ssh/custom-operations/${id}/run/${slug}`, { params }),
};


// Graph & Dashboard
export const graphAPI = {
  get: async () => {
    const data = await api.get<Partial<import("./types").GraphData> | null>("/api/graph");
    return {
      nodes: Array.isArray(data?.nodes) ? data.nodes : [],
      edges: Array.isArray(data?.edges) ? data.edges : [],
    } satisfies import("./types").GraphData;
  },
};

export const dashboardAPI = {
  get: () => api.get<import("./types").DashboardStats>("/api/dashboard"),
};

// Enums
export const enumsAPI = {
  list: (category: string) => api.getList<import("./types").EnumOption>(`/api/enums/${category}`),
  listAll: () => api.get<Record<string, import("./types").EnumOption[]>>("/api/enums"),
  create: (category: string, value: string, color?: string) => api.post(`/api/enums/${category}`, { value, color: color || "" }),
  update: (category: string, oldValue: string, newValue: string, color?: string) =>
    api.put(`/api/enums/${category}/${encodeURIComponent(oldValue)}`, { value: newValue, color: color || "" }),
  delete: (category: string, value: string) => api.delete(`/api/enums/${category}/${encodeURIComponent(value)}`),
};

// Tags
export const tagsAPI = {
  list: async (type?: string) => {
    const qs = type ? `?type=${type}` : "";
    const data = await api.get<unknown>(`/api/tags${qs}`);
    return Array.isArray(data) ? data : [];
  },
};

// Contacts
type ContactPayload = {
  name: string;
  phone?: string;
  email?: string;
  role?: string;
  entity?: string;
  notes?: string;
  is_external?: boolean;
} & import("./types").AssetGrantsInput;
export const contactsAPI = {
  list: () => api.getList<import("./types").Contact>("/api/contacts"),
  create: (data: ContactPayload) =>
    api.post<import("./types").Contact>("/api/contacts", data),
  update: (id: number, data: ContactPayload) =>
    api.put<import("./types").Contact>(`/api/contacts/${id}`, data),
  delete: (id: number) => api.delete(`/api/contacts/${id}`),
  /** The assets this contact is responsável for (the ones you can see). */
  usage: (id: number) => api.get<{ type: "host" | "dns" | "service" | "project" | "api_catalog"; id: number; name: string; slug?: string; is_main: boolean }[]>(`/api/contacts/${id}/usage`),
  trash: () => api.getList<import("./types").Contact>("/api/contacts/trash"),
  restore: (id: number) => api.post(`/api/contacts/${id}/restore`),
};

// Issues
export const issuesAPI = {
  listByProject: (projectId: number, serviceId?: number) => {
    const qs = serviceId ? `?service_id=${serviceId}` : "";
    return api.getList<import("./types").Issue>(`/api/projects/${projectId}/issues${qs}`);
  },
  listByService: (serviceId: number) =>
    api.getList<import("./types").Issue>(`/api/services/${serviceId}/issues`),
  create: (projectId: number, data: Partial<import("./types").Issue>) =>
    api.post<import("./types").Issue>(`/api/projects/${projectId}/issues`, data),
  update: (projectId: number, issueId: number, data: Partial<import("./types").Issue>) =>
    api.put<import("./types").Issue>(`/api/projects/${projectId}/issues/${issueId}`, data),
  move: (projectId: number, issueId: number, status: string, position: number) =>
    api.patch<{ status: string }>(`/api/projects/${projectId}/issues/${issueId}/move`, { status, position }),
  delete: (projectId: number, issueId: number) =>
    api.delete(`/api/projects/${projectId}/issues/${issueId}`),
};

// Global Issues
export const globalIssuesAPI = {
  list: (params?: Record<string, string>) => {
    const qs = params ? "?" + new URLSearchParams(params).toString() : "";
    return api.getList<import("./types").Issue>(`/api/issues${qs}`);
  },
  create: (data: Partial<import("./types").Issue> & { assignee_ids?: number[]; alert_ids?: number[] }) =>
    api.post<import("./types").Issue>("/api/issues", data),
  update: (id: number, data: Partial<import("./types").Issue> & { assignee_ids?: number[]; alert_ids?: number[] }) =>
    api.put<import("./types").Issue>(`/api/issues/${id}`, data),
  move: (id: number, status: string, position: number) =>
    api.patch<{ status: string }>(`/api/issues/${id}/move`, { status, position }),
  archive: (id: number) =>
    api.patch<import("./types").Issue>(`/api/issues/${id}/archive`, {}),
  delete: (id: number) => api.delete(`/api/issues/${id}`),
};

// Vulnerability findings (ETIPI imports, Wazuh). list takes status /
// severity (comma sets), source, search, unmatched, entity_type + entity_id,
// page, per_page. update is partial.
type VulnLinkInput = { entity_type: import("./types").VulnEntityType; entity_id: number };
export const vulnAPI = {
  list: (params: Record<string, string>) =>
    api.getListPaginated<import("./types").VulnFinding>(`/api/vulnerabilities?${new URLSearchParams(params).toString()}`),
  get: (id: number) => api.get<import("./types").VulnFinding>(`/api/vulnerabilities/${id}`),
  update: (
    id: number,
    data: { status?: import("./types").VulnStatus; status_note?: string; issue_id?: number; glpi_ticket_id?: number; glpi_ticket_url?: string },
  ) => api.patch<import("./types").VulnFinding>(`/api/vulnerabilities/${id}`, data),
  addLink: (id: number, link: VulnLinkInput) =>
    api.post<import("./types").VulnFinding>(`/api/vulnerabilities/${id}/links`, link),
  removeLink: (id: number, link: VulnLinkInput) =>
    request<import("./types").VulnFinding>(`/api/vulnerabilities/${id}/links`, { method: "DELETE", body: JSON.stringify(link) }),
  // complete: the file lists every open finding, so absent ones resolve on
  // any host (default: only on hosts the file still mentions).
  importETIPI: (file: File, opts: { dryRun: boolean; complete: boolean }) => {
    const form = new FormData();
    form.append("file", file);
    const qs = new URLSearchParams({ dry_run: String(opts.dryRun), complete: String(opts.complete) });
    return postForm<import("./types").VulnImportResult>(`/api/vulnerabilities/import/etipi?${qs}`, form);
  },
  // CVE catalog: cve() is null when never analysed. analyzeCve fetches NVD
  // and runs two LLM calls (pt + en), so it gets more than the default timeout.
  cves: (params: Record<string, string>) =>
    api.getListPaginated<import("./types").CveCatalogEntry>(`/api/vulnerabilities/cves?${new URLSearchParams(params).toString()}`),
  cve: (cve: string) => api.get<import("./types").CveCatalogEntry | null>(`/api/vulnerabilities/cves/${encodeURIComponent(cve)}`),
  analyzeCve: (findingId: number) =>
    request<import("./types").CveCatalogEntry>(`/api/vulnerabilities/${findingId}/cve-analysis`, { method: "POST" }, 200_000),
  // Case-specific fix plan: fixPlan() is null until generated. Generating
  // lets the model explore repos and host scans for up to 6 min.
  fixPlan: (findingId: number) => api.get<import("./types").VulnFixPlan | null>(`/api/vulnerabilities/${findingId}/fix-plan`),
  generateFixPlan: (findingId: number) =>
    request<import("./types").VulnFixPlan>(`/api/vulnerabilities/${findingId}/fix-plan`, { method: "POST" }, 420_000),
  // Dependency inventory: params kind (comma set: os,runtime,package),
  // host_id, service_id, has_cves, eol, search, page, per_page.
  dependencies: (params: Record<string, string>) =>
    api.getListPaginated<import("./types").Dependency>(`/api/vulnerabilities/dependencies?${new URLSearchParams(params).toString()}`),
  dependency: (id: number) => api.get<import("./types").DependencyDetail>(`/api/vulnerabilities/dependencies/${id}`),
  dependencyGroups: (params: Record<string, string>) =>
    api.getListPaginated<import("./types").DependencyGroup>(`/api/vulnerabilities/dependencies/groups?${new URLSearchParams(params).toString()}`),
  // Starts the background run (OSV / NVD / endoflife.date, then findings);
  // answers at once with its status — poll evaluationStatus for the result.
  evaluateDependencies: () =>
    api.post<import("./types").DependencyEvalStatus>("/api/vulnerabilities/dependencies/evaluate"),
  evaluationStatus: () =>
    api.get<import("./types").DependencyEvalStatus>("/api/vulnerabilities/dependencies/evaluate"),
};

// Wazuh 4.8+ indexer (admin): test the saved settings, sync vulnerabilities.
export const wazuhAPI = {
  test: () => api.post<{ success: boolean; error?: string; count?: number }>("/api/wazuh/test"),
  sync: () => api.post<import("./types").VulnImportResult>("/api/wazuh/sync"),
};

// Canvases (entidade idea boards). update is partial and carries the loaded
// version; a stale one rejects with ApiError status 409.
export const canvasAPI = {
  list: (entidadeId?: number) =>
    api.getList<import("./types").Canvas>(`/api/canvases${entidadeId ? `?entidade_id=${entidadeId}` : ""}`),
  get: (id: number) => api.get<import("./types").Canvas>(`/api/canvases/${id}`),
  create: (data: { entidade_id: number; title: string }) =>
    api.post<import("./types").Canvas>("/api/canvases", data),
  update: (id: number, data: { version: number; title?: string; content?: import("./types").Canvas["content"] }) =>
    api.put<import("./types").Canvas>(`/api/canvases/${id}`, data),
  delete: (id: number) => api.delete(`/api/canvases/${id}`),
};

// Releases
export const releasesAPI = {
  list: (projectId?: number) =>
    api.getList<import("./types").Release & { issue_ids: number[] }>(`/api/releases${projectId ? `?project_id=${projectId}` : ""}`),
  get: (id: number) => api.get<{ release: import("./types").Release; issue_ids: number[] }>(`/api/releases/${id}`),
  create: (data: Partial<import("./types").Release> & { issue_ids?: number[] }) =>
    api.post<import("./types").Release>("/api/releases", data),
  update: (id: number, data: Partial<import("./types").Release> & { issue_ids?: number[] }) =>
    api.put<import("./types").Release>(`/api/releases/${id}`, data),
  delete: (id: number) => api.delete(`/api/releases/${id}`),
};

// External tools
export const toolsAPI = {
  list: () => api.getList<import("./types").ExternalTool>("/api/tools"),
  get: (id: number) => api.get<import("./types").ExternalTool>(`/api/tools/${id}`),
  create: (data: Partial<import("./types").ExternalTool> & import("./types").AssetGrantsInput) =>
    api.post<import("./types").ExternalTool>("/api/tools", data),
  update: (id: number, data: Partial<import("./types").ExternalTool> & import("./types").AssetGrantsInput) =>
    api.put<import("./types").ExternalTool>(`/api/tools/${id}`, data),
  delete: (id: number) => api.delete(`/api/tools/${id}`),
  syncFromService: (data: { service_id: number; dns_id: number; embed_enabled?: boolean; icon?: string; sort_order?: number }) =>
    api.post<import("./types").ExternalTool>("/api/tools/sync-service", data),
  unsyncService: (id: number) => api.delete(`/api/tools/sync-service/${id}`),
  restore: (id: number) => api.post(`/api/tools/${id}/restore`),
};

// Unified secrets — replaces the legacy serviceCredentialsAPI and the
// service/tool credential endpoints. Backend: vault.SecretRepo, see spec
// internal/spec/secrets-manager.md §6 for the full surface.
export const secretsAPI = {
  list: (params: { scope?: string; parent_id?: number; type?: string; visibility?: string; group_label?: string; include_deleted?: boolean; q?: string; kind?: "host_cred" } = {}) => {
    const q = new URLSearchParams();
    if (params.q) q.set("q", params.q);
    if (params.kind) q.set("kind", params.kind);
    if (params.scope) q.set("scope", params.scope);
    if (params.parent_id != null) q.set("parent_id", String(params.parent_id));
    if (params.type) q.set("type", params.type);
    if (params.visibility) q.set("visibility", params.visibility);
    if (params.group_label) q.set("group_label", params.group_label);
    if (params.include_deleted) q.set("include_deleted", "1");
    const qs = q.toString();
    return api.getList<import("./types").Secret>(`/api/secrets${qs ? `?${qs}` : ""}`);
  },
  mine: () => api.getList<import("./types").Secret>("/api/secrets/mine"),
  // Host credentials hosts can link to: the vault's shared SSH keys (what
  // the old "Credenciais de host" library held).
  sharedKeys: () => secretsAPI.list({ scope: "avulso", type: "sshkey", visibility: "shared" }),
  // The same password/key repeated on many hosts → one shared credential (admin).
  consolidationPlan: () => api.get<import("./types").ConsolidationGroup[]>("/api/secrets/consolidation"),
  consolidate: (keys: string[]) =>
    api.post<{ groups: number; created: number; hosts: number }>("/api/secrets/consolidation", { keys }),
  trash: () => api.getList<import("./types").Secret>("/api/secrets/trash"),
  get: (id: number) => api.get<import("./types").Secret>(`/api/secrets/${id}`),
  reveal: (id: number) => api.get<import("./types").SecretReveal>(`/api/secrets/${id}/reveal`),
  create: (data: {
    type: string;
    scope: string;
    visibility: string;
    parent_id?: number;
    owner_user_id?: number;
    name: string;
    group_label?: string;
    description?: string;
    username?: string;
    payload: string;
  } & import("./types").AssetGrantsInput) => api.post<{ id: number }>("/api/secrets", data),
  update: (id: number, data: { name?: string; description?: string; group_label?: string; payload?: string }) =>
    api.put<{ id: number }>(`/api/secrets/${id}`, data),
  delete: (id: number) => api.delete(`/api/secrets/${id}`),
  restore: (id: number) => api.post(`/api/secrets/${id}/restore`),
  // The audit trail comes in the list envelope ({data, meta}).
  history: (id: number) => api.getList<{ id: number; secret_id: number; action: string; actor_user_id?: number; at: string; metadata?: unknown }>(`/api/secrets/${id}/history`),
  // Env-var bundle endpoints (Phase 2 — Tasks 2.2/2.3).
  envBulk: (data: {
    // Preferred: fan out one var-set to several targets (project AND service,
    // etc.) in a single transaction. Legacy single scope/parent_id still works.
    targets?: { scope: string; parent_id?: number }[];
    scope?: string;
    parent_id?: number;
    visibility?: string;
    group_label: string;
    vars: { name: string; value: string; description?: string }[];
  }) => api.post<{ created: number; updated: number }>("/api/secrets/env/bulk", data),
  envList: (params: { scope?: string; parent_id?: number; group_label?: string } = {}) => {
    const q = new URLSearchParams();
    if (params.scope) q.set("scope", params.scope);
    if (params.parent_id != null) q.set("parent_id", String(params.parent_id));
    if (params.group_label) q.set("group_label", params.group_label);
    const qs = q.toString();
    return api.get<Record<string, import("./types").Secret[]>>(`/api/secrets/env${qs ? `?${qs}` : ""}`);
  },
  // Shared-credential host links: reuse one avulso password or SSH key across
  // N hosts (host_remote_users.secret_id / key_secret_id).
  listLinkedHosts: (secretID: number) =>
    api.get<{ host_ids: number[] }>(`/api/secrets/${secretID}/hosts`),
  linkHosts: (secretID: number, hostIDs: number[]) =>
    api.post<{ linked: number }>(`/api/secrets/${secretID}/hosts`, { host_ids: hostIDs }),
  unlinkHost: (secretID: number, hostID: number) =>
    api.delete(`/api/secrets/${secretID}/hosts/${hostID}`),
  // Single-secret public sharing. R3 retired the dedicated secret_share_links
  // table — a single-secret share is now a one-item share bundle, so these
  // delegate to /api/share-bundles (the redeem page already handles bundle
  // tokens). The shapes stay link-compatible for ShareLinkModal. create()
  // returns the raw token ONLY here — surface it immediately or it's lost.
  createShareLink: (id: number, body: { ttl_seconds?: number; max_views?: number; passphrase?: string; title?: string; description?: string; recipient_contact_id?: number | null; recipient_label?: string }) =>
    api.post<{
      id: number;
      token: string;
      url: string;
      expires_at: string;
      max_views?: number | null;
      has_passphrase: boolean;
    }>(`/api/share-bundles`, { ...body, items: [{ type: "secret", ref_id: id }] }),
  // Secret single-shares always carry an expiry (the secret modal only sends
  // finite TTLs), so expires_at stays non-null here. Never-expiry is a
  // bundle/API-share feature (see shareBundlesAPI / ShareBundleView).
  listShareLinks: (id: number) =>
    api.get<{
      id: number;
      expires_at: string;
      max_views?: number | null;
      view_count: number;
      created_by: number;
      created_at: string;
      revoked_at?: string | null;
      has_passphrase: boolean;
    }[]>(`/api/share-bundles?secret_id=${id}`),
  revokeShareLink: (_secretID: number, linkID: number) =>
    api.delete(`/api/share-bundles/${linkID}`),
};

// Atlas REST API catalog (Phase A–C). Mirrors secretsAPI: list/search/get +
// import (upload or URL) + lifecycle. getSpec/filterSpec return the raw
// OpenAPI document for the renderer.
type ApiLinkFilter = { q?: string; service_id?: number; project_id?: number };
const apiLinkQS = (params: ApiLinkFilter) => {
  const q = new URLSearchParams();
  if (params.q) q.set("q", params.q);
  if (params.service_id != null) q.set("service_id", String(params.service_id));
  if (params.project_id != null) q.set("project_id", String(params.project_id));
  const qs = q.toString();
  return qs ? `?${qs}` : "";
};
type ApiImportMeta = {
  name?: string;
  description?: string;
  use_cases?: string;
  origem?: import("./types").ApiOrigem;
  fornecedor?: string;
  consumer_service_ids?: number[];
  service_ids: number[];
  project_ids: number[];
  base_url?: string;
  docs_url?: string;
  urls?: import("./types").ApiCatalogURL[];
} & import("./types").AssetGrantsInput;

// Multipart POST for file uploads (JSON helpers can't carry a file).
async function postForm<T>(path: string, form: FormData, headers?: HeadersInit): Promise<T> {
  const res = await fetch(`${API_BASE}${path}`, { method: "POST", credentials: "include", body: form, headers });
  await throwIfNotOk(res);
  return res.json();
}

export const apiCatalogAPI = {
  list: (params: ApiLinkFilter = {}) =>
    api.getList<import("./types").ApiCatalog>(`/api/api-catalog${apiLinkQS(params)}`),
  searchOperations: (params: ApiLinkFilter = {}) =>
    api.getList<import("./types").OperationSearchResult>(`/api/api-catalog/search${apiLinkQS(params)}`),
  get: (id: number) => api.get<import("./types").ApiCatalog>(`/api/api-catalog/${id}`),
  getSpec: (id: number) => api.get<Record<string, unknown>>(`/api/api-catalog/${id}/spec`),
  filterSpec: (id: number, body: { mode: string; op_keys?: string[]; tags?: string[] }) =>
    api.post<Record<string, unknown>>(`/api/api-catalog/${id}/spec/filter`, body),
  importURL: (body: ApiImportMeta & { source_url: string }) =>
    api.post<import("./types").ApiCatalog>("/api/api-catalog/import/url", body),
  /** Registers an API without an OpenAPI spec (source_type "manual"). */
  createManual: (body: ApiImportMeta & { name: string }) =>
    api.post<import("./types").ApiCatalog>("/api/api-catalog", body),
  importUpload: (file: File, meta: ApiImportMeta) => {
    const form = new FormData();
    form.append("spec", file);
    if (meta.name) form.append("name", meta.name);
    if (meta.description) form.append("description", meta.description);
    if (meta.base_url) form.append("base_url", meta.base_url);
    if (meta.docs_url) form.append("docs_url", meta.docs_url);
    if (meta.urls?.length) form.append("urls", JSON.stringify(meta.urls));
    if (meta.use_cases) form.append("use_cases", meta.use_cases);
    if (meta.origem) form.append("origem", meta.origem);
    if (meta.fornecedor) form.append("fornecedor", meta.fornecedor);
    if (meta.consumer_service_ids?.length) form.append("consumer_service_ids", meta.consumer_service_ids.join(","));
    form.append("service_ids", meta.service_ids.join(","));
    form.append("project_ids", meta.project_ids.join(","));
    if (meta.creator_entidade_id != null) form.append("creator_entidade_id", String(meta.creator_entidade_id));
    if (meta.responsible_entidade_ids?.length) form.append("responsible_entidade_ids", meta.responsible_entidade_ids.join(","));
    if (meta.is_global != null) form.append("is_global", String(meta.is_global));
    return postForm<import("./types").ApiCatalog>("/api/api-catalog/import/upload", form);
  },
  /** Replaces the stored spec in place (same id, links and grants). */
  replaceSpec: (id: number, file: File) => {
    const form = new FormData();
    form.append("spec", file);
    return postForm<import("./types").ApiCatalog>(`/api/api-catalog/${id}/spec`, form);
  },
  update: (id: number, body: {
    name: string;
    description?: string;
    use_cases?: string;
    origem?: import("./types").ApiOrigem;
    fornecedor?: string;
    consumer_service_ids?: number[];
    base_url?: string;
    docs_url?: string;
    urls?: import("./types").ApiCatalogURL[];
    service_ids?: number[];
    project_ids?: number[];
    responsaveis?: { contact_id?: number; is_main: boolean }[];
  } & import("./types").AssetGrantsInput) =>
    api.put<import("./types").ApiCatalog>(`/api/api-catalog/${id}`, body),
  refetch: (id: number) => api.post<import("./types").ApiCatalog>(`/api/api-catalog/${id}/refetch`),
  remove: (id: number) => api.delete(`/api/api-catalog/${id}`),
  trash: () => api.getList<import("./types").ApiCatalog & { deleted_at?: string | null }>("/api/api-catalog/trash"),
  restore: (id: number) => api.post(`/api/api-catalog/${id}/restore`),
};

// Atlas databases catalogue. Update is partial: omitted keeps, null clears a
// nullable field, [] clears links.
export type DatabasePayload = Partial<Pick<import("./types").Database,
  "name" | "db_name" | "description" | "use_cases" | "engine" | "instance_service_id" | "external_provider" |
  "host" | "port" | "connection_mode" | "tunnel_host_id" | "tunnel_target" | "tls_mode" | "sensitivity" |
  "environment" | "backup_policy" | "backup_retention_days" | "last_backup_at" | "consumer_service_ids" | "project_ids">> & {
  responsaveis?: { contact_id?: number; is_main: boolean }[];
} & import("./types").AssetGrantsInput;
type DatabaseFilter = { q?: string; service_id?: number; project_id?: number; instance_service_id?: number };

export const databasesAPI = {
  list: (f: DatabaseFilter = {}) => {
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries(f)) if (v != null && v !== "") q.set(k, String(v));
    const qs = q.toString();
    return api.getList<import("./types").Database>(`/api/databases${qs ? `?${qs}` : ""}`);
  },
  instances: () => api.getList<import("./types").DatabaseInstance>("/api/databases/instances"),
  get: (id: number) => api.get<import("./types").Database>(`/api/databases/${id}`),
  create: (body: DatabasePayload) => api.post<import("./types").Database>("/api/databases", body),
  update: (id: number, body: DatabasePayload) => api.put<import("./types").Database>(`/api/databases/${id}`, body),
  remove: (id: number) => api.delete(`/api/databases/${id}`),
  trash: () => api.getList<import("./types").Database>("/api/databases/trash"),
  restore: (id: number) => api.post(`/api/databases/${id}/restore`),
};

// Access keys of a catalogued API. Plaintext comes back only from issue and
// rotate (and is also kept in the vault, readable with apis.keys.manage).
export interface ApiKeyCreatePayload {
  label: string;
  owner?: string;
  owner_contact_id?: number | null;
  notes?: string;
  expires_days?: number;
  rate_limit_per_minute?: number;
  /** keycloak mode: from apiKeysAPI.scopes */
  scopes?: string[];
  /** manual mode only */
  value?: string;
  header?: string;
}

export interface KeyManagementPayload {
  key_management: import("./types").ApiKeyManagement;
  admin_base_url?: string;
  scope_prefix?: string;
}

export interface ApiKeyUpdatePayload {
  owner: string;
  owner_contact_id?: number | null;
  notes: string;
  expires_at?: string | null;
  /** keycloak keys: omitted keeps them */
  scopes?: string[];
  /** keycloak keys: omitted keeps it; 0 = the API's default */
  rate_limit_per_minute?: number;
}

type ApiKeyWithPlaintext = { key: import("./types").ApiKey; plaintext: string };

export const apiKeysAPI = {
  list: (apiId: number, includeRevoked = false) =>
    api.getList<import("./types").ApiKey>(`/api/api-catalog/${apiId}/keys${includeRevoked ? "?include_revoked=true" : ""}`),
  create: (apiId: number, data: ApiKeyCreatePayload) =>
    api.post<ApiKeyWithPlaintext>(`/api/api-catalog/${apiId}/keys`, data),
  update: (apiId: number, keyId: number, data: ApiKeyUpdatePayload) =>
    api.put<import("./types").ApiKey>(`/api/api-catalog/${apiId}/keys/${keyId}`, data),
  revoke: (apiId: number, keyId: number) =>
    api.post<import("./types").ApiKey>(`/api/api-catalog/${apiId}/keys/${keyId}/revoke`, {}),
  rotate: (apiId: number, keyId: number) =>
    api.post<ApiKeyWithPlaintext>(`/api/api-catalog/${apiId}/keys/${keyId}/rotate`, {}),
  scopes: (apiId: number) =>
    api.get<import("./types").ApiKeyScope[]>(`/api/api-catalog/${apiId}/keys/scopes`),
  sync: (apiId: number) =>
    api.post<{ created: number; updated: number; total: number }>(`/api/api-catalog/${apiId}/keys/sync`, {}),
  syncScopes: (apiId: number) =>
    api.post<{ created: number; total: number }>(`/api/api-catalog/${apiId}/keys/sync-scopes`, {}),
  usage: (apiId: number, keyId: number) =>
    api.get<import("./types").ApiKeyUsage>(`/api/api-catalog/${apiId}/keys/${keyId}/usage`),
  /** path: a real GET route relative to the API's base URL; omitted = the no-query default */
  test: (apiId: number, keyId: number, path?: string) =>
    api.post<import("./types").ApiKeyTestResult>(`/api/api-catalog/${apiId}/keys/${keyId}/test`, path ? { path } : {}),
  testAll: (apiId: number) =>
    api.post<import("./types").ApiKeyTestBatch>(`/api/api-catalog/${apiId}/keys/test`, {}),
  setManagement: (apiId: number, data: KeyManagementPayload) =>
    api.put<import("./types").ApiCatalog>(`/api/api-catalog/${apiId}/key-management`, data),
  testManagement: (apiId: number, data: Partial<KeyManagementPayload>) =>
    api.post<{ success: boolean; error?: string; keys?: number; scopes?: number }>(`/api/api-catalog/${apiId}/key-management/test`, data),
};

// Share bundles (Phase D–E). A single public link carrying secrets and/or
// (whole or partial) API docs. create() returns the raw token; afterwards only
// an admin can read it back (reveal, audited).
export const shareBundlesAPI = {
  create: (body: {
    title?: string;
    description?: string;
    ttl_seconds?: number;
    max_views?: number;
    passphrase?: string;
    recipient_contact_id?: number | null;
    recipient_label?: string;
    /** The guest may send .xlsx workbooks back (editor; needs file storage, else 503). */
    accepts_uploads?: boolean;
    upload_max_files?: number;
    upload_max_bytes?: number;
    /** Ties the link to a project on whose responsible side the caller is (404 otherwise). */
    project_id?: number;
    /** May be empty when accepts_uploads is true. */
    items: import("./types").ShareItemInput[];
  }) =>
    api.post<{
      id: number;
      title: string;
      description: string;
      token: string;
      url: string;
      expires_at: string | null;
      has_passphrase: boolean;
      items: import("./types").ShareBundleItemView[];
      /** "" unless Bridge generated it (accepts_uploads and none sent): shown once. */
      passphrase: string;
    }>("/api/share-bundles", body),
  list: () => api.getList<import("./types").ShareBundleView>("/api/share-bundles"),
  /** Every link tied to a project, whoever created it. 404: the caller is not on its responsible side. */
  listForProject: (projectId: number) =>
    api.getList<import("./types").ShareBundleView>(`/api/projects/${projectId}/share-bundles`),
  // What a link received: its owner, admins and the responsible side of its project.
  submissions: (id: number) =>
    api.getList<import("./types").ShareSubmission>(`/api/share-bundles/${id}/submissions`),
  /** 410: the content was purged. */
  downloadSubmission: (id: number, s: { id: number; filename: string }) =>
    downloadFile(`/api/share-bundles/${id}/submissions/${s.id}/download`, s.filename),
  // processed = imported (note: the batch); rejected = returned (note: why).
  setSubmissionStatus: (id: number, sid: number, body: { status: import("./types").SubmissionStatus; note: string }) =>
    api.patch<import("./types").ShareSubmission>(`/api/share-bundles/${id}/submissions/${sid}`, body),
  /** Owner or admin: deletes the content now; the row and fingerprint stay. */
  purgeSubmission: (id: number, sid: number) => api.delete<void>(`/api/share-bundles/${id}/submissions/${sid}`),
  // Server mails link + passphrase, one message per address; omit emails to
  // use the recipient contact's. Per-address outcome — a failure isn't thrown.
  send: (id: number, emails?: string[]) =>
    api.post<{ results: import("./types").ShareSendResult[] }>(`/api/share-bundles/${id}/send`, { emails: emails ?? [] }),
  // Bundles already emitted that EXPOSE a given item (e.g. all live links for an
  // API doc). Server-side filter — matches multi-item bundles too.
  listForItem: (itemType: "secret" | "api_doc", refID: number) =>
    api.getList<import("./types").ShareBundleView>(
      `/api/share-bundles?item_type=${itemType}&ref_id=${refID}`,
    ),
  // String-keyed sibling for wiki items (Outline UUID lives in ref_key).
  listForItemKey: (itemType: "wiki_doc" | "wiki_collection", refKey: string) =>
    api.getList<import("./types").ShareBundleView>(
      `/api/share-bundles?item_type=${itemType}&ref_key=${encodeURIComponent(refKey)}`,
    ),
  // Renew/extend WITHOUT changing the token: same URL keeps working. Reactivates
  // a revoked/archived link; max_views null clears the cap, >0 sets it, omit to keep.
  renew: (id: number, body: { ttl_seconds?: number; max_views?: number | null }) =>
    api.patch<import("./types").ShareBundleView>(`/api/share-bundles/${id}`, body),
  // Edit title/description/recipient/passphrase in place (same URL). Partial:
  // an omitted field keeps its value; recipient_contact_id 0 clears the
  // contact, passphrase "" removes it.
  updateDetails: (
    id: number,
    body: { title?: string; description?: string; recipient_contact_id?: number; recipient_label?: string; passphrase?: string },
  ) => api.put<import("./types").ShareBundleView>(`/api/share-bundles/${id}/details`, body),
  // Replace a live bundle's items IN PLACE, keeping the same token/URL — used to
  // add/remove secrets, API docs, wiki content or a backlog on an already-shared
  // link. The whole set goes: resend what stays through itemInput (lib/shareBundles).
  updateItems: (id: number, items: import("./types").ShareItemInput[]) =>
    api.put<import("./types").ShareBundleView>(`/api/share-bundles/${id}/items`, { items }),
  // What a link carrying this project's backlog with this filter shows a guest
  // right now. Anyone who sees the project (404 otherwise); 400: unknown status.
  // What a link carrying this project's topology shows a guest right now, as
  // the caller sees the project (404 when they don't).
  previewTopology: (projectId: number, addresses: boolean) =>
    api.get<import("./types").BundleTopology>(`/api/projects/${projectId}/share-topology?addresses=${addresses}`),
  previewBacklog: (projectId: number, filter: { statuses: string[]; assignees: boolean }) =>
    api.get<import("./types").BundleBacklog>(
      `/api/projects/${projectId}/share-backlog?${new URLSearchParams({ statuses: filter.statuses.join(","), assignees: String(filter.assignees) })}`,
    ),
  // Rebuild a link under a token you already hold (revives a URL whose row was
  // hard-deleted). 409 if a live bundle still owns the token (renew it instead).
  reissue: (body: {
    token: string;
    title?: string;
    description?: string;
    ttl_seconds?: number;
    max_views?: number;
    passphrase?: string;
    recipient_contact_id?: number | null;
    recipient_label?: string;
    items: {
      type: "secret" | "api_doc" | "wiki_doc" | "wiki_collection";
      ref_id?: number; // wiki items omit this (server defaults to 0)
      ref_key?: string; // string UUID for wiki items
      selector?: { mode: string; op_keys?: string[]; tags?: string[] };
    }[];
  }) => api.post<import("./types").ShareBundleView>("/api/share-bundles/reissue", body),
  revoke: (id: number) => api.delete(`/api/share-bundles/${id}`),
  // Access log (guest redemptions, refused attempts, file events, reveals, sends)
  // of a bundle the caller owns or whose project's responsible side they are on.
  accessLog: (id: number) =>
    api.getList<import("./types").ShareBundleAccessEntry>(`/api/share-bundles/${id}/access-log`),
  // Admin: read the link and passphrase back (logged). 409 = created before
  // links were stored, not recoverable.
  reveal: (id: number) =>
    api.post<import("./types").ShareBundleReveal>(`/api/share-bundles/${id}/reveal`, {}),
  // Admin: revoke every live bundle.
  revokeAll: () => api.post<{ revoked: number }>("/api/share-bundles/revoke-all", {}),
};

// Files kept to hand out on share links: a project's template set. Editor on
// the project's responsible side (404 otherwise); 503 without file storage.
export const shareFilesAPI = {
  list: (projectId: number) => api.getList<import("./types").ShareFile>(`/api/share-files?project_id=${projectId}`),
  upload: (file: File, projectId: number) => {
    const form = new FormData();
    form.append("file", file);
    form.append("project_id", String(projectId));
    return postForm<import("./types").ShareFile>("/api/share-files", form);
  },
  download: (f: { id: number; filename: string }) => downloadFile(`/api/share-files/${f.id}/download`, f.filename),
  delete: (id: number) => api.delete<void>(`/api/share-files/${id}`),
};

/** A share link's passphrase as the guest routes take it: a header, never the URL. */
export const sharePassHeader = (passphrase?: string): Record<string, string> =>
  passphrase ? { "X-Share-Passphrase": encodeURIComponent(passphrase) } : {};

// The guest side of a share link's files (public: the token is the credential).
export const shareGuestAPI = {
  downloadFile: (token: string, passphrase: string, f: import("./types").BundleFileItem) =>
    downloadFile(`/api/share-bundle/${encodeURIComponent(token)}/files/${f.id}`, f.name, sharePassHeader(passphrase)),
  /** Refusals carry a code: not_xlsx, has_macros, has_external_links, too_large, limit_reached. */
  upload: (token: string, passphrase: string, file: File, note: string) => {
    const form = new FormData();
    form.append("file", file);
    if (note) form.append("note", note);
    return postForm<import("./types").SubmissionReceipt>(
      `/api/share-bundle/${encodeURIComponent(token)}/submissions`, form, sharePassHeader(passphrase));
  },
  submissions: (token: string, passphrase: string) =>
    request<ListEnvelope<import("./types").SubmissionReceipt>>(
      `/api/share-bundle/${encodeURIComponent(token)}/submissions`, { headers: sharePassHeader(passphrase) },
    ).then((r) => r.data),
};

// Appearance settings
export const appearanceAPI = {
  get: () => api.get<{ app_name: string; app_color: string; app_logo: string }>("/api/settings/appearance"),
  update: (data: { app_name: string; app_color: string; app_logo: string }) =>
    api.put<{ app_name: string; app_color: string; app_logo: string }>("/api/settings/appearance", data),
  uploadLogo: async (file: File): Promise<{ logo: string }> => {
    const form = new FormData();
    form.append("logo", file);
    const res = await fetch(`${API_BASE}/api/settings/appearance/logo`, {
      method: "POST",
      credentials: "include",
      body: form,
    });
    if (!res.ok) {
      const body = await res.json().catch(() => ({}));
      throw new Error(body.error || `Upload failed: ${res.status}`);
    }
    return res.json();
  },
  deleteLogo: () => api.delete<{ status: string }>("/api/settings/appearance/logo"),
};

// Integration settings (admin)
export const integrationsAPI = {
  get: () => api.get<Record<string, Record<string, string>>>("/api/settings/integrations"),
  update: (group: string, data: Record<string, string>) =>
    api.put<{ status: string }>(`/api/settings/integrations/${group}`, data),
  testGestor: () => api.post<{ success: boolean; error?: string }>("/api/settings/integrations/test/gestor"),
  testLDAP: () => api.post<{ success: boolean; error?: string }>("/api/settings/integrations/test/ldap"),
  testGitLabCode: (data?: { base_url?: string; token?: string }) =>
    api.post<{ success: boolean; error?: string; username?: string; name?: string }>(
      "/api/settings/integrations/test/gitlab-code",
      data ?? {}
    ),
  testLLM: (data?: { base_url?: string; api_key?: string; model?: string }) =>
    api.post<{
      success: boolean;
      error?: string;
      stage?: "models" | "chat";
      warning?: string;
      models_count?: number;
      model?: string;
      model_available?: boolean;
      chat_ok?: boolean;
      chat_reply?: string;
    }>("/api/settings/integrations/test/llm", data ?? {}),
  testGrafana: (data?: { base_url?: string; token?: string }) =>
    api.post<{
      success: boolean;
      error?: string;
      stage?: "health" | "auth";
      version?: string;
      database?: string;
      user?: string;
      name?: string;
      org_id?: number;
    }>("/api/settings/integrations/test/grafana", data ?? {}),
  testMinio: () => api.post<{ success: boolean; error?: string; bucket?: string }>("/api/settings/integrations/test/minio", {}),
  /** Puts the host backups' retention on the bucket (Bridge's lifecycle rule). */
  applyBackupRetention: () => api.post<{ success: boolean; error?: string; retention_days?: number; prefix?: string }>("/api/settings/integrations/osbackup/retention", {}),
  testOutline: (data?: { base_url?: string; token?: string }) =>
    api.post<{
      success: boolean;
      error?: string;
      user?: string;
      user_email?: string;
      workspace?: string;
      workspace_url?: string;
    }>("/api/settings/integrations/test/outline", data ?? {}),
  // Mails a test message with the SAVED smtp settings to `to` (default: the caller's email).
  testSMTP: (to?: string) =>
    api.post<{ success: boolean; error?: string; to?: string }>("/api/settings/integrations/test/smtp", { to: to ?? "" }),
  clearSecret: (group: string, key: string) =>
    api.delete<{ status: string }>(`/api/settings/integrations/${group}/secret/${key}`),
};

// GitLab Code Management — per-project links + aggregated commits (uses shared service PAT)
export type ProjectGitLabLink = {
  id: number;
  project_id: number;
  gitlab_project_id: number;
  gitlab_base_url: string;
  gitlab_path: string;
  kind: "project" | "group";
  ref_name: string;
  display_name: string;
  sync_issues: boolean;
  last_synced_at: string | null;
  created_at: string;
  reachable?: boolean;        // set by the list endpoint after verifying against GitLab
  health_error?: string;
};

export type ProjectGitLabLinksResponse = {
  enabled: boolean;
  configured: boolean;
  links: ProjectGitLabLink[];
};

export type ProjectGitLabCommit = {
  id: string;
  short_id: string;
  title: string;
  message: string;
  author_name: string;
  author_email: string;
  committed_date: string;
  web_url: string;
  source_project_id: number;
  source_project_name: string;
  source_project_path: string;
  branches?: string[];
};

export type ProjectGitLabCommitsResponse = {
  enabled: boolean;
  configured: boolean;
  commits: ProjectGitLabCommit[];
  warnings?: string[];
  error?: string;
};

export const projectEmbedsAPI = {
  list: (projectId: number) => api.get<import("./types").ProjectEmbed[]>(`/api/projects/${projectId}/embeds`),
  create: (projectId: number, data: Partial<import("./types").ProjectEmbed>) =>
    api.post<import("./types").ProjectEmbed>(`/api/projects/${projectId}/embeds`, data),
  update: (projectId: number, id: number, data: Partial<import("./types").ProjectEmbed>) =>
    api.put<import("./types").ProjectEmbed>(`/api/projects/${projectId}/embeds/${id}`, data),
  delete: (projectId: number, id: number) => api.delete(`/api/projects/${projectId}/embeds/${id}`),
};

export const projectGitlabAPI = {
  listLinks: (projectId: number) =>
    api.get<ProjectGitLabLinksResponse>(`/api/projects/${projectId}/gitlab/links`),
  addLink: (projectId: number, data: { kind: "project" | "group"; path: string; ref_name?: string }) =>
    api.post<ProjectGitLabLink>(`/api/projects/${projectId}/gitlab/links`, data),
  deleteLink: (projectId: number, linkId: number) =>
    api.delete(`/api/projects/${projectId}/gitlab/links/${linkId}`),
  listCommits: (projectId: number) =>
    api.get<ProjectGitLabCommitsResponse>(`/api/projects/${projectId}/gitlab/commits`),
};

// GitLab repo inventory (admin): what the service token sees and where each
// repo is attached. Projetos and services attach through their own endpoints.
export const gitlabReposAPI = {
  list: () => api.get<import("./types").GitLabInventory>("/api/settings/gitlab/repos"),
  // kind "group": a whole GitLab group (every repo under it) — hosts only.
  link: (data: { entity_type: "dns" | "host"; entity_id: number; path: string; kind?: "project" | "group" }) =>
    api.post<{ id: number }>("/api/settings/gitlab/repo-links", data),
  unlink: (id: number) => api.delete(`/api/settings/gitlab/repo-links/${id}`),
};

// Permissions management (admin)
export const permissionsAPI = {
  get: () =>
    api.get<{
      permissions: { code: string; description: string; category: string }[];
      matrix: Record<string, string[]>;
    }>("/api/settings/permissions"),
  update: (role: string, permissions: string[]) =>
    api.put<{ status: string }>("/api/settings/permissions", { role, permissions }),
};

// Role mappings (admin)
export const roleMappingsAPI = {
  list: () =>
    api.get<{ id: number; provider_name: string; external_group: string; local_role: string }[]>(
      "/api/settings/role-mappings"
    ),
  create: (data: { provider_name: string; external_group: string; local_role: string }) =>
    api.post<{ id: number; provider_name: string; external_group: string; local_role: string }>(
      "/api/settings/role-mappings",
      data
    ),
  delete: (id: number) => api.delete(`/api/settings/role-mappings/${id}`),
};

// Personal API tokens: each acts as its owner. `token` (plaintext) only ever
// comes back from create.
export interface APIToken {
  id: number;
  user_id: number;
  username: string;
  owner_kind: "person" | "service";
  name: string;
  prefix: string;
  expires_at: string | null;
  last_used_at: string | null;
  revoked_at: string | null;
  created_at: string;
  /** What the token may call (GET /api/auth/tokens/scopes). */
  scopes: string[];
  rate_limit_per_minute?: number;
  today_requests: number;
}

export const apiTokensAPI = {
  list: (all = false) => api.getList<APIToken>(`/api/auth/tokens${all ? "?all=true" : ""}`),
  create: (data: { name: string; expires_in_days: number; scopes: string[]; rate_limit_per_minute?: number; user_id?: number }) =>
    api.post<{ token: string; api_token: APIToken }>("/api/auth/tokens", data),
  revoke: (id: number) => api.delete(`/api/auth/tokens/${id}`),
  scopes: () => api.get<import("./types").ApiKeyScope[]>("/api/auth/tokens/scopes"),
  usage: (id: number, days = 30) =>
    api.get<{ lifetime: number; daily: Record<string, number> }>(`/api/auth/tokens/${id}/usage?days=${days}`),
};

// AI / LLM integration
export const aiAPI = {
  status: () => api.get<{ enabled: boolean; configured: boolean; model: string }>("/api/ai/status"),
  assistIssue: (summary: string, context?: string) =>
    api.post<{ description: string }>("/api/ai/assist/issue", { summary, context }),
  assistHostDoc: (hostSlug: string) =>
    api.post<{ documentation: string }>("/api/ai/assist/host-doc", { host_slug: hostSlug }),
  /** `history`: the conversation so far, oldest first (the server keeps the last 20 turns).
   *  `signal` cancels the request (the assistant's stop button). */
  // The model may search the inventory (entidade-scoped) for a few rounds, hence the longer timeout.
  chat: (message: string, history: { role: "user" | "assistant"; content: string }[] = [], signal?: AbortSignal) =>
    request<import("./types").AiChatResponse>("/api/ai/chat", { method: "POST", body: JSON.stringify({ message, history }), signal }, 180_000),
  /** Turns a free-text description into a draft answer set for one offering's
   *  form_schema. The server coerces the model's reply through that schema, so
   *  anything returned here already satisfies the field types and rules. */
  assistRequestForm: (offering_id: number, description: string) =>
    api.post<{ title: string; priority: string; form_data: Record<string, unknown>; filled_keys: string[] }>(
      "/api/ai/assist/request-form",
      { offering_id, description }
    ),
  analyzeProject: (projectId: number, locale: string) =>
    api.post<ProjectAIAnalysisRecord>(`/api/projects/${projectId}/ai/analyze`, { locale }),
  getProjectAnalysis: (projectId: number) =>
    api.get<ProjectAIAnalysisRecord | null>(`/api/projects/${projectId}/ai/analyze`),
};

export type ProjectAIAnalysisRecord = {
  project_id: number;
  content: string;
  locale: string;
  commits_used: number;
  repos_used: number;
  generated_at: string;
};

// GitLab integration
export const gitlabAPI = {
  status: () => api.get<{ connected: boolean; username?: string; name?: string; error?: string }>("/api/gitlab/status"),
  saveToken: (data: { token: string; base_url?: string }) =>
    api.post<{ status: string; username: string }>("/api/gitlab/token", data),
  deleteToken: () => api.delete("/api/gitlab/token"),
  listCommits: (projectId: number) =>
    api.get<{ id: string; short_id: string; title: string; author_name: string; committed_date: string; web_url: string }[]>(`/api/gitlab/projects/${projectId}/commits`),
  listIssues: (projectId: number, state?: string) =>
    api.get<{ iid: number; title: string; state: string; web_url: string; labels: string[]; author: { username: string } }[]>(
      `/api/gitlab/projects/${projectId}/issues${state ? `?state=${state}` : ""}`
    ),
  linkProject: (projectId: number, gitlabPath: string) =>
    api.post(`/api/gitlab/projects/${projectId}/link`, { gitlab_path: gitlabPath }),
};

// GLPI integration
export type GlpiTokenProfile = {
  id: number;
  name: string;
  description: string;
  has_token: boolean;
  default_entity_id: number;
  created_at: string;
  updated_at: string;
};

export type GlpiTicketSummary = {
  id: number;
  name: string;
  status: number;
  status_label: string;
  status_slug: "new" | "assigned" | "planned" | "waiting" | "solved" | "closed" | "unknown";
  type?: number; // 1=incidente 2=requisição
  priority: number;
  urgency?: number;
  impact?: number;
  entities_id: number;
  itilcategories_id?: number;
  locations_id?: number;
  requesttypes_id?: number;
  slas_id_tto?: number;
  slas_id_ttr?: number;
  date?: string;
  url: string;
};

export type GlpiTicketActor = {
  id: number;
  role: number; // 1=requester 2=observer 3=assign
  is_group: boolean;
  actor_id: number;
  name: string;
};

export type GlpiTicketDocument = {
  id: number;
  doc_id: number;
  filename: string;
};

export type GlpiTicketValidation = {
  id: number;
  tickets_id: number;
  users_id_validate: number;
  users_id: number;
  status: number; // 1=waiting 2=accepted 3=refused
  comment_submission: string;
  comment_validation: string;
  submission_date: string;
  validation_date: string;
};

export type GlpiTicketSatisfaction = {
  id: number;
  tickets_id: number;
  satisfaction: number; // 1-5
  comment: string;
  date_answered: string;
};

export type GlpiTicketEvent = {
  type: "followup" | "task" | "solution";
  id: number;
  content: string;
  date: string;
  user_id: number;
  user_name?: string;
  is_private?: boolean;
  state?: number;   // tasks: 0=info 1=todo 2=done
  status?: number;  // solutions: 1=proposed 2=accepted 3=refused
};

export type GlpiTicketDetails = {
  ticket: GlpiTicketSummary & { content?: string; date_mod?: string };
  glpi_base_url: string;
  requester: { id: number; name: string };
  actors: GlpiTicketActor[];
  documents: GlpiTicketDocument[];
  validations: GlpiTicketValidation[];
  satisfaction?: GlpiTicketSatisfaction;
  events: GlpiTicketEvent[];
  event_counts: { followup: number; task: number; solution: number };
  warnings?: string[];
};

// ─── Formcreator types ──────────────────────────────────────────────────────
export type FormcreatorForm = {
  id: number;
  name: string;
  description?: string;
  content?: string;
  is_active?: number;
  language?: string;
  entities_id?: number;
  plugin_formcreator_categories_id?: number;
  access_rights?: number;
  icon?: string;
  icon_color?: string;
  background_color?: string;
};

export type FormcreatorSection = {
  id: number;
  name: string;
  order: number;
  plugin_formcreator_forms_id: number;
};

export type FormcreatorQuestion = {
  id: number;
  name: string;
  fieldtype: string;
  required: number;
  description?: string;
  default_values?: string;
  values?: string;
  order: number;
  row?: number;
  col?: number;
  width?: number;
  plugin_formcreator_sections_id: number;
  regex?: string;
  itemtype?: string;
};

export type FormcreatorCondition = {
  id: number;
  itemtype: "PluginFormcreatorQuestion" | "PluginFormcreatorSection";
  items_id: number;
  plugin_formcreator_questions_id: number;
  show_logic: "AND" | "OR" | string;
  show_condition: "eq" | "neq" | "lt" | "le" | "gt" | "ge" | "regex" | string;
  show_value: string;
  order: number;
};

export type FormcreatorBundle = {
  form: FormcreatorForm;
  sections: FormcreatorSection[];
  questions: FormcreatorQuestion[];
  conditions: FormcreatorCondition[];
  glpi_base_url: string;
  warnings?: string[];
};

export type FormcreatorSubmitResult = {
  form_answer_id: number;
  status: number;
  url?: string;
  created_tickets?: { id: number; url: string }[];
  created_counts?: Record<string, number>;
};

// ── Dropdown catalogue (admin-curated option lists) ──
export type GlpiCatalogueOption = {
  id: number;
  name: string;
  completename?: string;
  parent_id?: number;
  // Group/header node (e.g. an ITILCategory that only organizes children) —
  // GLPI itself disables these in its own tree dropdown, so a ticket can
  // never reference one; keep that flag through the catalogue round-trip.
  disabled?: boolean;
};

export type GlpiDropdownCatalogueSummary = {
  itemtype: string;
  option_count: number;
  updated_at: string;
  updated_by?: number | null;
};

export type GlpiDropdownCatalogue = {
  id?: number;
  itemtype: string;
  options: GlpiCatalogueOption[];
  option_count: number;
  updated_at?: string;
  updated_by?: number | null;
};

export const glpiAPI = {
  // Admin profile CRUD
  listProfiles: () => api.getList<GlpiTokenProfile>("/api/settings/integrations/glpi/tokens"),
  createProfile: (data: { name: string; description?: string; user_token: string; default_entity_id?: number }) =>
    api.post<GlpiTokenProfile>("/api/settings/integrations/glpi/tokens", data),
  updateProfile: (id: number, data: { name: string; description?: string; user_token?: string; default_entity_id?: number }) =>
    api.put<{ status: string }>(`/api/settings/integrations/glpi/tokens/${id}`, data),
  deleteProfile: (id: number) =>
    api.delete<{ status: string }>(`/api/settings/integrations/glpi/tokens/${id}`),
  testProfile: (id: number) =>
    api.post<{ success: boolean; error?: string; profiles?: string[] }>(`/api/settings/integrations/glpi/tokens/${id}/test`),

  // Ticket ops
  createTicket: (data: {
    profile_id: number;
    title: string;
    description?: string;
    type?: number; // 1=incidente 2=requisição
    entity_id?: number;
    category_id?: number;
    location_id?: number;
    request_type_id?: number;
    sla_id_tto?: number;
    sla_id_ttr?: number;
    urgency?: number;
    impact?: number;
    priority?: number;
    requester_ids?: number[];
    watcher_ids?: number[];
    assign_user_id?: number;
    assign_group_id?: number;
    host_slug?: string;
    alert_id?: number;
    link_computer?: boolean;
  }) =>
    api.post<{
      ticket_id: number;
      ticket_url: string;
      chamado_id?: number;
      computer_linked?: boolean;
      warning?: string;
    }>("/api/glpi/tickets", data),
  getTicket: (ticketID: number, profileID: number) =>
    api.get<GlpiTicketSummary>(`/api/glpi/tickets/${ticketID}?profile_id=${profileID}`),
  ticketDetails: (ticketID: number, profileID: number) =>
    api.get<GlpiTicketDetails>(
      `/api/glpi/tickets/${ticketID}/details?profile_id=${profileID}`
    ),
  updateTicket: (
    ticketID: number,
    profileID: number,
    data: {
      title?: string;
      status?: number;
      type?: number;
      category_id?: number;
      location_id?: number;
      sla_id_tto?: number;
      sla_id_ttr?: number;
      urgency?: number;
      impact?: number;
      priority?: number;
    }
  ) => api.put<{ status: string }>(`/api/glpi/tickets/${ticketID}?profile_id=${profileID}`, data),
  addTicketFollowup: (ticketID: number, profileID: number, content: string, isPrivate?: boolean) =>
    api.post<{ id: number }>(`/api/glpi/tickets/${ticketID}/followups?profile_id=${profileID}`, {
      content,
      is_private: !!isPrivate,
    }),
  addTicketTask: (ticketID: number, profileID: number, content: string, actiontime?: number) =>
    api.post<{ id: number }>(`/api/glpi/tickets/${ticketID}/tasks?profile_id=${profileID}`, {
      content,
      actiontime: actiontime ?? 0,
    }),
  addTicketSolution: (ticketID: number, profileID: number, content: string) =>
    api.post<{ id: number }>(`/api/glpi/tickets/${ticketID}/solution?profile_id=${profileID}`, { content }),
  addTicketActor: (
    ticketID: number,
    profileID: number,
    data: { user_id?: number; group_id?: number; role: number }
  ) => api.post<{ status: string }>(`/api/glpi/tickets/${ticketID}/actors?profile_id=${profileID}`, data),
  removeTicketActor: (ticketID: number, actorRowID: number, profileID: number, isGroup: boolean) =>
    api.delete<{ status: string }>(
      `/api/glpi/tickets/${ticketID}/actors/${actorRowID}?profile_id=${profileID}&is_group=${isGroup}`
    ),
  uploadTicketDocument: async (ticketID: number, profileID: number, file: File) => {
    const form = new FormData();
    form.append("file", file);
    const res = await fetch(
      `${API_BASE}/api/glpi/tickets/${ticketID}/documents?profile_id=${profileID}`,
      { method: "POST", credentials: "include", body: form }
    );
    if (!res.ok) {
      const body = await res.json().catch(() => ({}));
      throw new Error(body.error || `Upload failed: ${res.status}`);
    }
    return res.json() as Promise<{ id: number; filename: string }>;
  },
  addTicketValidation: (ticketID: number, profileID: number, approverID: number, comment?: string) =>
    api.post<{ id: number }>(`/api/glpi/tickets/${ticketID}/validations?profile_id=${profileID}`, {
      approver_id: approverID,
      comment: comment ?? "",
    }),
  answerTicketValidation: (
    ticketID: number,
    validationID: number,
    profileID: number,
    status: number,
    comment?: string
  ) =>
    api.put<{ status: string }>(
      `/api/glpi/tickets/${ticketID}/validations/${validationID}?profile_id=${profileID}`,
      { status, comment: comment ?? "" }
    ),
  submitTicketSatisfaction: (
    ticketID: number,
    profileID: number,
    satisfactionID: number,
    rating: number,
    comment?: string
  ) =>
    api.put<{ status: string }>(`/api/glpi/tickets/${ticketID}/satisfaction?profile_id=${profileID}`, {
      satisfaction_id: satisfactionID,
      rating,
      comment: comment ?? "",
    }),
  listForms: (profileID: number, q?: string) => {
    const params = new URLSearchParams({ profile_id: String(profileID) });
    if (q) params.set("q", q);
    return api.get<{ forms: FormcreatorForm[]; count: number }>(
      `/api/glpi/forms?${params.toString()}`
    );
  },
  getFormBundle: (formID: number, profileID: number) =>
    api.get<FormcreatorBundle>(`/api/glpi/forms/${formID}?profile_id=${profileID}`),
  submitForm: (formID: number, profileID: number, answers: Record<string, unknown>) =>
    api.post<FormcreatorSubmitResult>(
      `/api/glpi/forms/${formID}/submit?profile_id=${profileID}`,
      { answers }
    ),
  searchDropdown: (itemtype: string, profileID: number, q: string) => {
    const params = new URLSearchParams({ profile_id: String(profileID) });
    if (q) params.set("q", q);
    return api.get<{
      items: { id: number; name: string; completename?: string; disabled?: boolean }[];
      count: number;
      source?: "catalogue" | "rest";
    }>(`/api/glpi/dropdowns/${encodeURIComponent(itemtype)}/search?${params.toString()}`);
  },
  // ── Admin: dropdown catalogues (manually-mapped option lists) ──
  listDropdownCatalogues: () =>
    api.get<{
      catalogues: GlpiDropdownCatalogueSummary[];
      allowed_itemtypes: string[];
    }>("/api/settings/integrations/glpi/dropdowns"),
  getDropdownCatalogue: (itemtype: string) =>
    api.get<GlpiDropdownCatalogue>(
      `/api/settings/integrations/glpi/dropdowns/${encodeURIComponent(itemtype)}`
    ),
  upsertDropdownCatalogue: (itemtype: string, options: GlpiCatalogueOption[]) =>
    api.put<{ itemtype: string; option_count: number }>(
      `/api/settings/integrations/glpi/dropdowns/${encodeURIComponent(itemtype)}`,
      { options }
    ),
  deleteDropdownCatalogue: (itemtype: string) =>
    api.delete<{ status: string }>(
      `/api/settings/integrations/glpi/dropdowns/${encodeURIComponent(itemtype)}`
    ),
  searchFormcreatorTags: (profileID: number, q: string) => {
    const params = new URLSearchParams({ profile_id: String(profileID) });
    if (q) params.set("q", q);
    return api.get<{
      tags: { id: number; name: string; color?: string }[];
      count: number;
    }>(`/api/glpi/formcreator/tags/search?${params.toString()}`);
  },
  searchUsers: (profileID: number, q: string) => {
    const params = new URLSearchParams({ profile_id: String(profileID) });
    if (q) params.set("q", q);
    return api.get<{
      users: { id: number; login: string; display: string; email?: string }[];
      count: number;
    }>(`/api/glpi/users/search?${params.toString()}`);
  },
  uploadFormFile: async (profileID: number, file: File) => {
    const form = new FormData();
    form.append("file", file);
    const res = await fetch(
      `${API_BASE}/api/glpi/forms/uploads?profile_id=${profileID}`,
      { method: "POST", credentials: "include", body: form }
    );
    if (!res.ok) {
      const body = await res.json().catch(() => ({}));
      throw new Error(body.error || `Upload failed: ${res.status}`);
    }
    return res.json() as Promise<{ id: number; filename: string; mime?: string; size: number }>;
  },
  projectTickets: (projectID: number) =>
    api.get<{ tickets: GlpiTicketSummary[]; warning?: string }>(`/api/projects/${projectID}/glpi/tickets`),
  profileTickets: (profileID: number, opts?: { includeClosed?: boolean; range?: string }) => {
    const params = new URLSearchParams();
    if (opts?.includeClosed) params.set("status", "all");
    if (opts?.range) params.set("range", opts.range);
    const qs = params.toString();
    return api.get<{ tickets: GlpiTicketSummary[]; count: number; range: string }>(
      `/api/glpi/profiles/${profileID}/tickets${qs ? `?${qs}` : ""}`
    );
  },
  hostTickets: (slug: string, profileID: number) =>
    api.get<{ tickets: GlpiTicketSummary[]; computer?: { id: number; name: string } | null; warning?: string }>(
      `/api/hosts/${encodeURIComponent(slug)}/glpi/tickets?profile_id=${profileID}`
    ),
  refreshChamadoCache: (slug: string, chamadoID: number, profileID: number) =>
    api.post<GlpiTicketSummary>(`/api/hosts/${encodeURIComponent(slug)}/chamados/${chamadoID}/glpi/refresh?profile_id=${profileID}`),
};

// ─── GLPI SEAD/NTGD (High-Level REST API v2) ────────────────────────────────
// Independent integration from glpiAPI above (different GLPI instance,
// different protocol/auth — OAuth2, configured via GLPI_SEAD_* env vars, no
// per-profile token picker). Refs are GLPI v2's nested {id,name} shape.
export type GlpiSeadRef = { id: number; name?: string; completename?: string };

export type GlpiSeadTicket = {
  id: number;
  name: string;
  content?: string;
  type?: number; // 1=incidente 2=requisição
  urgency?: number;
  impact?: number;
  priority?: number;
  status: GlpiSeadRef;
  category?: GlpiSeadRef;
  location?: GlpiSeadRef;
  request_type?: GlpiSeadRef;
  entity?: GlpiSeadRef;
  date?: string;
  date_mod?: string;
  date_creation?: string;
};

export type GlpiSeadTeamMember = {
  id: number;
  name: string;
  type: string; // "User" | "Group"
  role: string; // "requester" | "observer" | "assigned"
};

// GLPI v2's Timeline endpoint wraps each entry as {type, item} — `type` is
// the kind ("Followup"|"Task"|"Solution"|"Document"|"Validation") and `item`
// holds that kind's own fields (content/date/is_private/...).
export type GlpiSeadTimelineItem = {
  type: string;
  item: Record<string, unknown> & {
    content?: string;
    date?: string;
    is_private?: boolean;
  };
};

export const glpiSeadAPI = {
  status: () => api.get<{ enabled: boolean }>("/api/glpi-sead/status"),
  listTickets: (opts?: { q?: string; start?: number; limit?: number }) => {
    const params = new URLSearchParams();
    if (opts?.q) params.set("q", opts.q);
    if (opts?.start != null) params.set("start", String(opts.start));
    if (opts?.limit != null) params.set("limit", String(opts.limit));
    const qs = params.toString();
    return api.get<{ tickets: GlpiSeadTicket[]; count: number }>(
      `/api/glpi-sead/tickets${qs ? `?${qs}` : ""}`
    );
  },
  getTicket: (id: number) => api.get<GlpiSeadTicket>(`/api/glpi-sead/tickets/${id}`),
  getTimeline: (id: number) =>
    api.get<{ items: GlpiSeadTimelineItem[]; count: number }>(`/api/glpi-sead/tickets/${id}/timeline`),
  getTeam: (id: number) =>
    api.get<{ team: GlpiSeadTeamMember[]; count: number }>(`/api/glpi-sead/tickets/${id}/team`),
  createTicket: (data: {
    title: string;
    description?: string;
    type?: number;
    urgency?: number;
    impact?: number;
    priority?: number;
    category_id?: number;
    location_id?: number;
    request_type_id?: number;
    entity_id?: number;
  }) => api.post<{ ticket_id: number }>("/api/glpi-sead/tickets", data),
  addFollowup: (id: number, content: string, isPrivate?: boolean) =>
    api.post<{ id: number }>(`/api/glpi-sead/tickets/${id}/followups`, {
      content,
      is_private: !!isPrivate,
    }),
  searchDropdown: (itemtype: string, q: string) =>
    api.get<{ items: GlpiSeadRef[]; count: number }>(
      `/api/glpi-sead/dropdowns/${encodeURIComponent(itemtype)}/search?q=${encodeURIComponent(q)}`
    ),
  searchAdministration: (itemtype: string, q: string) =>
    api.get<{ items: GlpiSeadRef[]; count: number }>(
      `/api/glpi-sead/administration/${encodeURIComponent(itemtype)}/search?q=${encodeURIComponent(q)}`
    ),
};

// Outline (wiki) integration
export type OutlineDocumentSummary = {
  id: string;
  url_id: string;
  title: string;
  emoji?: string;
  excerpt: string;
  updated_at: string;
  updated_by?: string;
  browse_url: string;
};

export type OutlineCollectionSummary = {
  id: string;
  urlId: string;
  name: string;
  description: string;
  color: string;
  icon?: string;
};

export type OutlineWikiEnvelope = {
  enabled: boolean;
  configured: boolean;
  collection: OutlineCollectionSummary | null;
  collection_browse_url?: string;
  documents: OutlineDocumentSummary[];
  warning?: string;
};

// One configured common collection + its recent documents. Failures are soft —
// `collection` is null and `warning` carries the reason.
export type OutlineCommonWikiSection = {
  collection_id: string;
  collection: OutlineCollectionSummary | null;
  collection_browse_url?: string;
  documents: OutlineDocumentSummary[];
  warning?: string;
};

export type OutlineCommonWikiEnvelope = {
  enabled: boolean;
  configured: boolean;
  sections: OutlineCommonWikiSection[];
  warning?: string;
};

export type OutlineSearchHit = {
  context: string;
  id: string;
  url_id: string;
  title: string;
  collection_id: string;
  updated_at: string;
  browse_url: string;
};

// Workspace collection picker row (Settings multi-select).
export type OutlineWorkspaceCollection = {
  id: string;
  url_id: string;
  name: string;
  description?: string;
  color?: string;
  icon?: string;
};

// Recursive tree node for the /wiki left nav.
export type OutlineDocumentNode = {
  id: string;
  title: string;
  url?: string;
  emoji?: string;
  icon?: string;
  color?: string;
  children?: OutlineDocumentNode[];
};

export type OutlineCommonWikiTreeSection = {
  collection_id: string;
  collection: OutlineCollectionSummary | null;
  collection_browse_url?: string;
  nodes: OutlineDocumentNode[];
  warning?: string;
};

export type OutlineCommonWikiTreeEnvelope = {
  enabled: boolean;
  configured: boolean;
  base_url?: string;
  sections: OutlineCommonWikiTreeSection[];
  warning?: string;
};

// Single-doc fetch used by the in-app viewer.
export type OutlineFullDocument = {
  id: string;
  url_id: string;
  title: string;
  emoji?: string;
  text: string;
  collection_id: string;
  updated_at: string;
  updated_by?: string;
  browse_url: string;
};

export const outlineAPI = {
  projectWiki: (projectId: number) =>
    api.get<OutlineWikiEnvelope>(`/api/projects/${projectId}/wiki`),
  createProjectDocument: (projectId: number, title: string) =>
    api.post<{ id: string; url_id: string; title: string; browse_url: string }>(
      `/api/projects/${projectId}/wiki/documents`,
      { title }
    ),
  searchProjectWiki: (projectId: number, query: string) =>
    api.get<{ results: OutlineSearchHit[] }>(
      `/api/projects/${projectId}/wiki/search?q=${encodeURIComponent(query)}`
    ),
  commonWiki: () => api.get<OutlineCommonWikiEnvelope>("/api/wiki/documents"),
  createCommonDocument: (title: string, collectionID?: string) =>
    api.post<{ id: string; url_id: string; title: string; browse_url: string; collection_id: string }>(
      "/api/wiki/documents",
      collectionID ? { title, collection_id: collectionID } : { title }
    ),
  searchCommonWiki: (query: string) =>
    api.get<{ results: OutlineSearchHit[] }>(`/api/wiki/search?q=${encodeURIComponent(query)}`),
  listWorkspaceCollections: () =>
    api.get<{ collections: OutlineWorkspaceCollection[] }>("/api/wiki/collections"),
  commonWikiTree: () => api.get<OutlineCommonWikiTreeEnvelope>("/api/wiki/tree"),
  getDocument: (id: string) =>
    api.get<OutlineFullDocument>(`/api/wiki/documents/${encodeURIComponent(id)}`),
};

// Grafana integration
export type HostLiveMetrics = {
  enabled: boolean;
  configured: boolean;
  host_up: boolean | null;
  cpu_pct: number | null;
  ram_pct: number | null;
  disk_pct: number | null;
  load_1m: number | null;
  uptime_seconds: number | null;
  fetched_at: string;
  warnings?: string[];
};

export const grafanaAPI = {
  embedURL: (entity: "host" | "service", id: string | number) =>
    api.get<{
      configured: boolean;
      url?: string;
      dashboard_uid?: string;
      variable?: string;
      value?: string;
    }>(`/api/grafana/embed-url?entity=${entity}&id=${encodeURIComponent(String(id))}`),
  hostLiveMetrics: (slug: string) =>
    api.get<HostLiveMetrics>(`/api/hosts/${encodeURIComponent(slug)}/metrics/live`),
  provisionHostDashboard: (slug: string) =>
    api.post<{ uid: string; message: string }>(`/api/hosts/${encodeURIComponent(slug)}/grafana/provision`),
  provisionServiceDashboard: (serviceId: number) =>
    api.post<{ uid: string; message: string }>(`/api/services/${serviceId}/grafana/provision`),
};

export type TelemetryKind = "api" | "service" | "host";
export type TelemetryRange = "1h" | "24h" | "7d" | "30d";
export type TelemetryGroupBy = "route" | "key" | "status" | "service";
/** Latencies in ms; errors = 5xx. users: distinct keys (APIs) or visitors, by client address + user agent (apps). */
export type TelemetryStats = { count: number; users?: number; errors: number; p50: number; p95: number; p99: number };
export type TelemetryPoint = TelemetryStats & { t: string };
/** The viewer's own filters (route as group_by=route reports it; key = Keycloak client, APIs only). */
export type TelemetryFilters = { route?: string; key?: string; status?: string };
export type TelemetryRequests = {
  available: boolean;
  reason?: "not_configured" | "no_gateway_url" | "no_domain";
  summary?: TelemetryStats;
  series?: TelemetryPoint[];
  /** label: the Bridge key (and owner) for a Keycloak client, or the service nickname for a host's domain. */
  top?: (TelemetryStats & { key: string; label?: string })[];
  /** One line per top key; key "__outros__" folds the rest (APIs, series_by=key). */
  series_by_key?: { key: string; label?: string; points: TelemetryPoint[] }[];
  /** Filter options of the window, ignoring the route/key/status filters. */
  facets?: { routes: string[]; keys?: { key: string; label?: string }[] };
  signoz_url?: string;
};
export type TelemetrySpan = {
  time: string;
  trace_id: string;
  span_id: string;
  method: string;
  route: string;
  path: string;
  status: string;
  duration_ms: number;
  client?: string;
  label?: string;
};
export type TelemetrySpans = { available: boolean; reason?: TelemetryRequests["reason"]; spans?: TelemetrySpan[] };
export type TelemetryTraceSpan = {
  span_id: string;
  parent_id?: string;
  service: string;
  name: string;
  kind: string;
  start_ms: number;
  duration_ms: number;
  status?: string;
  error?: boolean;
  attributes: Record<string, string>;
};
/** redacted: query values replaced by parameter names (viewer isn't admin). */
export type TelemetryTrace = { trace_id: string; spans: TelemetryTraceSpan[]; cut?: boolean; redacted?: boolean; signoz_url?: string };

const telemetryQuery = (kind: TelemetryKind, id: string | number, extra: Record<string, string | undefined>) => {
  const q = new URLSearchParams({ kind, id: String(id) });
  for (const [k, v] of Object.entries(extra)) if (v) q.set(k, v);
  return q.toString();
};

export const telemetryAPI = {
  status: () => api.get<{ enabled: boolean }>("/api/telemetry/status"),
  requests: (kind: TelemetryKind, id: string | number, range: TelemetryRange, groupBy: TelemetryGroupBy, f: TelemetryFilters = {}, seriesByKey = false) =>
    api.get<TelemetryRequests>(
      `/api/telemetry/requests?${telemetryQuery(kind, id, { range, group_by: groupBy, ...f, series_by: seriesByKey ? "key" : undefined })}`,
    ),
  spans: (kind: TelemetryKind, id: string | number, range: TelemetryRange, f: TelemetryFilters = {}) =>
    api.get<TelemetrySpans>(`/api/telemetry/spans?${telemetryQuery(kind, id, { range, ...f })}`),
  trace: (kind: TelemetryKind, id: string | number, traceId: string) =>
    api.get<TelemetryTrace>(`/api/telemetry/traces/${encodeURIComponent(traceId)}?${telemetryQuery(kind, id, {})}`),
};

// Coolify Sentinel: live reads go through the host's SSH connection, so a
// "Sentinel can't be read" answer is a 200 {available:false, reason}.
export type SentinelMetricsRange = "1h" | "24h" | "7d";
export type SentinelTrafficRange = "24h" | "7d" | "30d";
export const sentinelAPI = {
  hostStatus: (slug: string) => api.get<import("./types").SentinelHostView>(`/api/hosts/${slug}/sentinel`),
  // fresh skips the server's read cache (live mode).
  hostMetrics: (slug: string, range: SentinelMetricsRange, fresh = false) =>
    api.get<import("./types").SentinelResponse<import("./types").SentinelHostMetrics>>(
      `/api/hosts/${slug}/sentinel/metrics?range=${range}${fresh ? "&fresh=1" : ""}`,
    ),
  hostContainers: (slug: string, fresh = false) =>
    api.get<import("./types").SentinelResponse<import("./types").SentinelContainer[]>>(`/api/hosts/${slug}/sentinel/containers${fresh ? "?fresh=1" : ""}`),
  hostSync: (slug: string) => api.post<import("./types").SentinelSyncReport["hosts"][number]>(`/api/hosts/${slug}/sentinel/sync`),
  serviceTraffic: (id: number, range: SentinelTrafficRange) =>
    api.get<import("./types").SentinelResponse<import("./types").SentinelServiceTraffic>>(`/api/services/${id}/sentinel/traffic?range=${range}`),
  serviceBreakdown: (id: number, dim: string, range: SentinelTrafficRange) =>
    api.get<import("./types").SentinelResponse<import("./types").SentinelBreakdownRow[]>>(
      `/api/services/${id}/sentinel/traffic/breakdown/${encodeURIComponent(dim)}?range=${range}`,
    ),
  serviceResources: (id: number, range: SentinelMetricsRange) =>
    api.get<import("./types").SentinelResponse<import("./types").SentinelServiceResources>>(`/api/services/${id}/sentinel/resources?range=${range}`),
  hosts: () => api.getList<import("./types").SentinelHostRow>("/api/sentinel/hosts"),
  // Visits every Coolify host over SSH, 4 at a time: can outlive the 120s default.
  sync: () => request<import("./types").SentinelSyncReport>("/api/sentinel/sync", { method: "POST" }, 10 * 60_000),
};

// Gestor integration
export const gestorAPI = {
  projetos: (q: string) =>
    api.get<import("./types").GestorProjetosResult>(`/api/gestor/projetos?q=${encodeURIComponent(q)}`),
  autores: (status: string, q: string) =>
    api.getList<import("./types").GitLabAutor>(`/api/gestor/autores?status=${status}&q=${encodeURIComponent(q)}`),
  /** Partial: gestor_pessoa_id null unlinks; a person other than the suggestion needs gestor_nome. */
  updateAutor: (id: number, body: import("./types").GitLabAutorUpdate) =>
    api.put<import("./types").GitLabAutor>(`/api/gestor/autores/${id}`, body),
  // Starts the scan in the background (202); poll varredura() for the result.
  varrer: () => api.post<import("./types").GitLabVarreduraStatus>("/api/gestor/autores/varrer"),
  varredura: () => api.get<import("./types").GitLabVarreduraStatus>("/api/gestor/autores/varrer"),
  pessoas: (q: string) =>
    api.get<import("./types").GestorPessoasResult>(`/api/gestor/pessoas?q=${encodeURIComponent(q)}`),
};

// Coolify integration
export const coolifyAPI = {
  status: () => api.get<{ enabled: boolean; configured: boolean }>("/api/coolify/status"),
  testConnection: () => api.post<{ success: boolean; error?: string }>("/api/coolify/test"),
  getServerStatus: (slug: string) =>
    api.get<{ server: CoolifyServer }>(`/api/coolify/server-status/${slug}`),
  checkHost: (slug: string) =>
    api.post<{ found: boolean; server?: CoolifyServer }>(`/api/coolify/check/${slug}`),
  // Key ids are shared vault keys (secretsAPI.sharedKeys).
  registerHost: (slug: string, keySecretId?: number) =>
    api.post<{ uuid: string }>(`/api/coolify/register/${slug}`, keySecretId ? { key_secret_id: keySecretId } : {}),
  updateServerKey: (slug: string, keySecretId: number) =>
    api.post<{ success: boolean; private_key_uuid: string }>(`/api/coolify/server/${slug}/key`, { key_secret_id: keySecretId }),
  validateHost: (slug: string) =>
    api.post<{ message: string }>(`/api/coolify/validate/${slug}`),
  syncHost: (slug: string) =>
    api.post<{ success: boolean }>(`/api/coolify/sync/${slug}`),
  deleteHost: (slug: string) =>
    api.delete(`/api/coolify/server/${slug}`),
  checkKey: (id: number) =>
    api.get<{ found: boolean; coolify_uuid?: string; coolify_name?: string }>(`/api/coolify/keys/${id}/check`),
  syncKey: (id: number) =>
    api.post<{ uuid: string; name: string; already_existed: boolean }>(`/api/coolify/keys/${id}/sync`),
  // Pulls every Coolify app/service FQDN into dns_records synchronously — can outlive the 120s default.
  syncDNS: () => request<CoolifyDNSSyncSummary>("/api/coolify/dns-sync", { method: "POST" }, 10 * 60_000),
  // Inventory sync: stamps Coolify resources on services, then runs the DNS sync.
  sync: () => request<CoolifyInventorySummary>("/api/coolify/sync", { method: "POST" }, 10 * 60_000),
  projects: () => api.get<{ name: string; environments: string[] }[]>("/api/coolify/projects"),
};

export interface CoolifyDNSSyncSummary { found: number; created: number; existing: number; links_added: number; no_host: number; service_links_added?: number }
export interface CoolifyInventorySummary {
  resources: number; matched: number; created: number; updated: number; merged_duplicates: number;
  projects_set: number; hosts_uuid_filled: number; apis_linked: number; unmatched: string[];
  /** Closed PR previews (offline 7+ days) moved to the trash with their names. */
  previews_trashed: number;
  dns: CoolifyDNSSyncSummary;
}

// Links between hosts, DNS, services, projects, contacts and entidades, scoped
// to what the caller can see — list pages group their items by them.
export const relationsAPI = {
  list: () => api.getList<import("./grouping").Relation>("/api/relations"),
};

// Proxmox VE integration
export interface ProxmoxSyncSummary { found: number; created: number; updated: number; deactivated: number; no_ip: number; no_ip_reasons?: string[] }
// One server's outcome; error set = that server failed (counts are what it did before).
export interface ProxmoxServerSyncResult extends ProxmoxSyncSummary { server_id: number; name: string; error?: string }
export interface ProxmoxServer {
  id: number; name: string; base_url: string; token_id: string; has_token: boolean;
  skip_verify: boolean; enabled: boolean; created_at: string; updated_at: string;
}
// Partial: an omitted field keeps its value; an empty token_secret keeps the stored one.
export type ProxmoxServerInput = Partial<Pick<ProxmoxServer, "name" | "base_url" | "token_id" | "skip_verify" | "enabled">> & { token_secret?: string };
export const proxmoxAPI = {
  listServers: () => api.getList<ProxmoxServer>("/api/proxmox/servers"),
  createServer: (body: ProxmoxServerInput) => api.post<ProxmoxServer>("/api/proxmox/servers", body),
  updateServer: (id: number, body: ProxmoxServerInput) => api.put<ProxmoxServer>(`/api/proxmox/servers/${id}`, body),
  deleteServer: (id: number) => api.delete<{ status: string }>(`/api/proxmox/servers/${id}`),
  // A stored server (server_id) and/or unsaved values, which win; nothing is persisted.
  test: (body: { server_id?: number; base_url?: string; token_id?: string; token_secret?: string; skip_verify?: boolean }) =>
    api.post<{ success: boolean; version?: string; error?: string }>("/api/proxmox/test", body),
  // Reads every enabled server in turn and upserts its nodes/guests as hosts — can outlive the 120s default.
  sync: () => request<{ servers: ProxmoxServerSyncResult[] }>("/api/proxmox/sync", { method: "POST" }, 30 * 60_000),
};

// Users (admin)
export const usersAPI = {
  list: () => api.getList<import("./types").User>("/api/users"),
  create: (data: {
    kind?: "person" | "service";
    username: string; password: string; display_name: string; role: string;
    entidade_ids?: number[]; primary_entidade_id?: number | null;
  }) => api.post<import("./types").User>("/api/users", data),
  update: (
    id: number,
    data: Partial<Omit<import("./types").User, "entidades">> & {
      password?: string; entidade_ids?: number[]; primary_entidade_id?: number | null;
    },
  ) => api.put<import("./types").User>(`/api/users/${id}`, data),
  delete: (id: number) => api.delete(`/api/users/${id}`),
};

// ── Entidades (org tree + per-asset visibility grants) ─────────────────────
export const entidadesAPI = {
  list: () => api.getList<import("./types").Entidade>("/api/entidades"),
  create: (data: Pick<import("./types").Entidade, "name" | "parent_id"> & { slug?: string; description?: string }) =>
    api.post<import("./types").Entidade>("/api/entidades", data),
  update: (id: number, data: Pick<import("./types").Entidade, "name" | "slug" | "parent_id" | "description">) =>
    api.put<import("./types").Entidade>(`/api/entidades/${id}`, data),
  delete: (id: number) => api.delete(`/api/entidades/${id}`),
  unassigned: (assetType: import("./types").AssetType, page = 1, perPage = 50) =>
    api.getListPaginated<{ id: number; name: string }>(
      `/api/entidades/unassigned?asset_type=${assetType}&page=${page}&per_page=${perPage}`,
    ),
  bulkAssign: (data: { asset_type: import("./types").AssetType; asset_ids: number[] } & import("./types").AssetGrantsInput) =>
    api.post<{ status: string; count: number }>("/api/entidades/bulk-assign", data),
};

export const assetEntidadesAPI = {
  get: (type: import("./types").AssetType, id: number) =>
    api.get<import("./types").AssetGrants>(`/api/assets/${type}/${id}/entidades`),
  put: (type: import("./types").AssetType, id: number, data: import("./types").AssetGrantsInput) =>
    api.put<import("./types").AssetGrants>(`/api/assets/${type}/${id}/entidades`, data),
};

// Offerings (Service Catalog)
export const offeringsAPI = {
  list: (params?: { active?: boolean; category?: string; q?: string }) => {
    const q = new URLSearchParams();
    if (params?.active != null) q.set("active", String(params.active));
    if (params?.category) q.set("category", params.category);
    if (params?.q) q.set("q", params.q);
    const qs = q.toString();
    return api.getList<import("./types").Offering>(`/api/offerings${qs ? `?${qs}` : ""}`);
  },
  get: (id: number) => api.get<import("./types").Offering>(`/api/offerings/${id}`),
  create: (data: Partial<import("./types").Offering> & import("./types").AssetGrantsInput) =>
    api.post<import("./types").Offering>("/api/offerings", data),
  update: (id: number, data: Partial<import("./types").Offering> & import("./types").AssetGrantsInput) =>
    api.put<import("./types").Offering>(`/api/offerings/${id}`, data),
  delete: (id: number) => api.delete(`/api/offerings/${id}`),
};

// Catalog (unified discovery: offerings + existing assets)
export const catalogAPI = {
  search: (params: { q?: string; kind?: "all" | "offering" | "asset"; sort?: string; dir?: "asc" | "desc"; page?: number; per_page?: number }) => {
    const q = new URLSearchParams();
    if (params.q) q.set("q", params.q);
    if (params.kind) q.set("kind", params.kind);
    if (params.sort) q.set("sort", params.sort);
    if (params.dir) q.set("dir", params.dir);
    if (params.page != null) q.set("page", String(params.page));
    if (params.per_page != null) q.set("per_page", String(params.per_page));
    const qs = q.toString();
    return api.getListPaginated<import("./types").CatalogHit>(`/api/catalog/search${qs ? `?${qs}` : ""}`);
  },
};

// Service Requests
export const requestsAPI = {
  listPaginated: (params: { view?: "mine" | "approve" | "fulfill" | "all"; status?: string; offering_id?: number; q?: string; page?: number; per_page?: number }) => {
    const q = new URLSearchParams();
    if (params.view) q.set("view", params.view);
    if (params.status) q.set("status", params.status);
    if (params.offering_id != null) q.set("offering_id", String(params.offering_id));
    if (params.q) q.set("q", params.q);
    if (params.page != null) q.set("page", String(params.page));
    if (params.per_page != null) q.set("per_page", String(params.per_page));
    const qs = q.toString();
    return api.getListPaginated<import("./types").ServiceRequest>(`/api/service-requests${qs ? `?${qs}` : ""}`);
  },
  get: (id: number) => api.get<import("./types").RequestDetail>(`/api/service-requests/${id}`),
  /** `requester_entidade_id` names which of the caller's OWN entidades the
   *  request is filed under — it drives who else can see it. The server must
   *  re-check membership rather than trust this (see B4/B5): a client-supplied
   *  entidade is a request, not a fact. Omitted ⇒ server picks the primary. */
  create: (data: { offering_id: number; title: string; priority?: string; requester_entidade_id?: number; contact_name?: string; contact_phone?: string; form_data: Record<string, unknown> }) =>
    api.post<import("./types").ServiceRequest>("/api/service-requests", data),
  patch: (id: number, data: Partial<Pick<import("./types").ServiceRequest, "title" | "priority" | "form_data">>) =>
    api.patch<import("./types").ServiceRequest>(`/api/service-requests/${id}`, data),
  transition: (id: number, data: { to: import("./types").RequestStatus; note?: string; assignee_user_id?: number; fulfilled_asset_type?: string; fulfilled_asset_id?: number }) =>
    api.post<import("./types").ServiceRequest>(`/api/service-requests/${id}/transition`, data),
  comment: (id: number, body: string) =>
    api.post<import("./types").RequestEvent>(`/api/service-requests/${id}/comments`, { body }),
  glpiRefresh: (id: number) =>
    api.post<import("./types").ServiceRequest>(`/api/service-requests/${id}/glpi/refresh`, {}),
};
