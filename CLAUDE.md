<claude-mem-context>
# Recent Activity

### Feb 26, 2026

| ID | Time | T | Title | Read |
|----|------|---|-------|------|
| #680 | 9:17 AM | ✅ | Reinstalled sshcm from source | ~253 |
</claude-mem-context>

# Bridge

Bridge is an internal infrastructure-management platform for a Brazilian
state government org (GovPI / SEAD-PI). It inventories hosts, services, DNS
records, projects, API specs (the "Atlas" module), secrets, external tools
and contacts. Access is scoped by a hierarchical org-unit tree called
**entidades**.

## Commands

| Task | Command |
|---|---|
| Backend vet | `go vet ./...` |
| Backend tests | `go test -race -buildvcs=false ./...` — starts real Postgres via testcontainers, so **Docker must be running**. No `test` target exists in the Makefile. |
| Run both halves | `make dev` (or `make dev-api` / `make dev-frontend` individually, `make build`) |
| Frontend typecheck | `cd frontend && npx tsc --noEmit` — no `typecheck` script exists |
| Frontend lint | `cd frontend && npm run lint` |
| Frontend i18n check | `cd frontend && node scripts/i18n-check.mjs` — every literal `t("…")` key exists in both catalogues, en/pt-BR parity, probable untranslated values |
| Frontend build | `cd frontend && npm run build` |
| Frontend dev | `cd frontend && npm run dev` |
| Frontend dev, no Go backend | `cd frontend && npm run dev:mock` — sets `NEXT_PUBLIC_USE_MOCK_API=1`, which repoints `API_BASE` at the in-app mock (`src/app/mock/api/[...path]/route.ts` + `src/mocks/`). **Required for `/catalog` and `/requests`**: those routes have no Go backend yet, so plain `npm run dev` proxies them to Go and gets 404. `POST /mock/api/__user {role, entidade_slug}` switches persona, `POST /mock/api/__reset` re-seeds, `POST /mock/api/__signoz {enabled}` turns the mock SigNoz off or on, `POST /mock/api/__gateway {state: "ok"|"needs_rescan"|"error"}` puts the mock gateway's route reading in that state (default `ok`; neither is reset by `__reset`). |
| Frontend unit tests | No runner is installed. Run each `*.test.ts` file individually with Node's built-in runner (Node 24 strips TS natively), e.g. `node --test src/lib/entidades.test.ts`. Files: `src/lib/{entidades,requests,aiDraft,offeringSchema,releases,shareBundles,markdown,breadcrumbs,constants,vulns,sshCustomOps,webDns,backupPreview,scanSections}.test.ts`, `src/mocks/scope.test.ts`, `src/app/{hosts,dns,services}/_components/{host,dns,service}Insights.test.ts`, `src/app/atlas/{apis,databases}/_components/{api,database}Insights.test.ts`, `src/app/atlas/gateway/_components/gatewayModel.test.ts`, `src/app/_home/homeModel.test.ts`, `src/components/ai/chatModel.test.ts` (insight modules stay runtime-import free so Node can run them) |

## Architecture

Layering: `internal/api` (transport, thin handlers) → `internal/service`
(domain logic) → `internal/store` (repos; own all SQL).

- The service layer exists **only** for host, service, project and dns
  today. Every other entity is repo + thin handler — that's acceptable, not
  a gap to "fix" opportunistically.
- `internal/models/issue.go` is a known pre-refactor leftover that puts raw
  SQL inside the model package. Don't copy that pattern in new code.
- New handler code must not contain raw SQL — route through `internal/store`
  repos. A handful of existing handlers still do (`ai_handlers.go`'s
  dashboard-stat counters, `glpi_handlers.go`, `secret_host_link_handlers.go`
  each have an inline query); don't use them as a template.

**Routing:** each handler struct has a `registerRoutes(rr routeRegistrar)`
method. `routeRegistrar` (`internal/api/routes.go`) exposes `.public`,
`.auth`, `.role(role)`, `.perm(permission)`. The DI container is
`internal/api/app.go` (`App`, `newApp`) plus `internal/api/deps.go` (`Deps`).

**RBAC:** three roles on `users.role` — `viewer < editor < admin`
(`hasMinRole` in `internal/auth/middleware.go`) — plus a
`permissions`/`role_permissions` table for finer-grained codes like
`hosts.view`, `ssh.operate`, `ai.use`.

## The entidades contract

This is the most important section — read it before adding any new scoped
asset type. Full spec: `internal/spec/entidades.md`.

**Visibility rule:** a user's visible set is every entidade they belong to
**plus all descendants** ("above sees all that below sees"). An asset is
visible iff the caller is admin, or a grant row is `global`, or a grant's
entidade is in the visible set. **No grant rows means admin-only.** Grants
are `(asset_type, asset_id, entidade_id, relation)` with
`relation ∈ {creator, responsible, global}`.

**Adding a new scoped asset type must:**

1. Register in `assetRegistry` (`internal/store/scope.go`, ~line 37).
2. Widen the `asset_type` CHECK constraint on `asset_entidades`
   (`internal/database/migrations_postgres.go`, ~line 1314) with a new
   migration, using the existing `DROP CONSTRAINT` / `ADD CONSTRAINT` idiom.
3. Filter every read with `store.VisibleExpr` / `VisibleExprDyn`. Link
   reads too: per id through `visibleLinkIDs`, lists built on
   `GraphRepo.Links` (unscoped) through `store.VisibleSet` + `KeepVisible`,
   a repo's own batch link query with `l.<col> IN (liveVisibleIDs(...))`
   (`APICatalogRepo.LinksBulk`, `DatabaseRepo.enrich`).
4. Gate every write through `store.ResolveGrants`
   (`internal/store/asset_entidade.go`). Link setters go through
   `replaceVisibleLinks`, never DELETE-all + insert: a scoped save would
   drop links to assets the caller's picker never showed.
5. Return **404, never 403**, when an asset is invisible — existence is not
   leaked.
6. Embed `<EntidadeScopeFields>` (`frontend/src/components/entidades/`) in
   its form and spread `...grants` into the payload.

## Database & migrations

Postgres only (`internal/database/dialect.go`); `SSHCM_DB_DSN` is required.
Migrations are Go string literals appended to the `migrationsPostgres` slice
in `internal/database/migrations_postgres.go`, one `// Version N` comment
per element, currently at **v143**. Use idempotent idioms:
`CREATE TABLE IF NOT EXISTS`, `CREATE INDEX IF NOT EXISTS`,
`INSERT ... ON CONFLICT DO NOTHING`.
A test about one migration must find it **by its content**, never as "the last
element" of the slice — the next migration breaks that test (v99's did when v100 landed).

## Conventions

- Portuguese domain nouns stay Portuguese in identifiers and schema:
  `Entidade`, `Responsavel`, `Avulso`, `Chamado`, `Situacao`. Do not
  "helpfully" translate them.
- Every new user-facing string ships in **both**
  `frontend/src/messages/en.json` and `pt-BR.json`. Parity is currently
  exact — keep it that way. Default locale is pt-BR. Components hold no
  copy: reach for `const { t } = useLocale()` and a key, never a literal.
  `node scripts/i18n-check.mjs` enforces it — every literal `t("…")` must
  exist in both files, and it flags pt values still identical to en. A
  missing key is otherwise invisible: `t()` falls back to the key, so the
  UI silently renders `dns.listing`. Brand and protocol names (GLPI,
  HTTPS, `ssh-ed25519 AAAA…`) stay hardcoded — same text in both
  languages.
- Frontend forms are hand-rolled: `useState` per field, manual validation,
  `useMutation`, `<FormError>`. `react-hook-form` and `next-intl` are in
  `package.json` but **100% unused** in `frontend/src` — do not start using
  them. Forms stay hand-rolled (no zod or other schema library).
- Feedback: `useFlag()` (`contexts/FlagContext`) for the outcome of
  something the user started (a sync, a save) — bottom-left, success/info
  auto-dismiss after 8s, errors stay; `StatusAlert` for a problem with the
  page or section itself; `FormError` inline in forms. Confirmations are
  `await useConfirm()({ title, danger, requireText? })`
  (`contexts/ConfirmContext`) — never `window.confirm`/`alert`/`prompt`.
- Styling is Tailwind v4 with **no config file**; design tokens are CSS
  custom properties in `frontend/src/app/globals.css`. Never hardcode a hex
  value or a raw palette class (`text-emerald-400`): use `--success` /
  `--warning` / `--danger` / `--info` / `--accent` with opacity modifiers
  (`bg-[var(--danger)]/10`), so the light theme keeps working.
- Build UI from `frontend/src/components/ui/` (`Card`, `PageHeader`,
  `SectionHeading`, `FormField`, `FormFooter`, `Icon` + `lib/icon-paths.ts`,
  `PillButton`, `StatusDot`, ...). No inline `<svg>`, no hand-written page
  headers or field labels. `frontend/src/DESIGN_SYSTEM.md` has the rules;
  `/design-system` in the app (admin, works under `dev:mock`) shows every
  primitive next to the ad-hoc copies still to migrate;
  `frontend/scripts/ds-counts.sh` reprints the drift tallies.
- Update endpoints are **partial**: an omitted field keeps its value (pointer
  fields in the request struct, `nil` = keep), `""`/`[]` clears. `PUT
  /api/api-catalog/{id}` follows this; new update handlers must too — a plain
  `string` field silently blanks the column when a caller omits it.
- SSH host keys (v131, `internal/service/host_key.go`): every dial goes
  through `service.DialHost`, never `sshtest.Dial` directly. The first
  successful login pins the key the host showed (`hosts.ssh_host_key`, an
  authorized_keys line; a failed login pins nothing); later dials offer that
  key's algorithms first and refuse any other key with "host key changed
  (expected SHA256:…, got SHA256:…)", which the test path saves as a failed
  test. `HostRepo.Update` never writes the pin, so a stale host can't undo
  one. An admin re-trusts a host with `POST /api/hosts/{slug}/ssh-host-key/reset`
  (SSH config drawer, operation log `host-key-reset`); `GET
  /api/ssh/host-keys/duplicates` lists keys pinned on several hosts (VMs
  cloned from one template), warned about in Settings › SSH operations.
  Pins fill in on each host's next connection: rollout locks no one out.
- Atlas API keys (`internal/api/api_key_handlers.go`, Keycloak integration in
  `internal/integrations/kcadmin`): the scope prefix `bridge` is reserved for
  Bridge's own entry; a key's secret is returned **once** (also stored in the
  vault). Operating the SEAD gateway/Keycloak around it: the `sead-api-gateway`
  skill.
- LLM calls go through `service.LLMClient` (settings group `llm`, OpenAI-compatible).
  The CVE catalog (`cve_catalog`, fetched from NVD by `internal/integrations/nvd`)
  keeps one generic pt-BR + en analysis per CVE, shared by every finding with
  that CVE and visible only through those findings.
  A finding's case-specific fix plan (`vuln_fix_plans`, `internal/api/vuln_fixplan.go`)
  lets the model explore, with read-only tools, only the GitLab repos and host
  scans of the finding's visible topology; tool loops share `runToolLoop`.
  GitLab links: a projeto (`project_gitlab_links`) or a host (`gitlab_repo_links`,
  `kind` group, hosts only — DNS takes single repos) can hold a whole group;
  every repo under it, subgroups included, belongs to it (fix plan expands it
  with `ListGroupProjects`; the Repositórios GitLab tab shows it as "via grupo").
- Dependency inventory (`dependency_inventory`, Vulnerabilities › Dependencies):
  each host scan probes the host and, through `docker exec`, one running
  container per image (`internal/sshtest/deps.go`); `service.NormalizeDependencies`
  decides per row whether advisories come from OSV (distro package) or NVD
  (upstream build). Kernel packages (`linux-*`, `kernel-*`) are kept only on
  the host: a container runs the host's kernel. Container env is **never** read — versions from env come
  from the *image* config, filtered to `*_VERSION` keys on the remote side.
  The admin "Evaluate CVEs" button (`service.EvaluateDependencies`, settings
  group `dependencies`) caches OSV / NVD / endoflife.date answers in
  `dependency_advisories` for 24h; every scan re-applies the cache offline
  (`ApplyCache`) and every matched CVE is an `inventory` finding.
  It runs in the background (`POST …/dependencies/evaluate` answers 202, `GET`
  the status; one run at a time, in memory) for up to 45 min: NVD and
  endoflife go first, OSV advisory details (one call each — a first run on
  many Debian/Ubuntu hosts needs ~20k) fill the rest, outbound calls stop
  10 min before the end so the fleet-wide findings rewrite (~120k rows) always
  runs, and what doesn't fit is reported as `*_deferred` for the next run.
  The list (Vulnerabilidades › Dependências, and the host's Vulnerabilidades
  tab with `host_id`) reads `GET …/dependencies/groups`: one row per
  kind/name/version, worst CVEs first, with its hosts and installations.
- Web servers in the scan (`internal/sshtest/webservers.go`): one session runs
  `nginx -T`, `apachectl -S` and the php-fpm pool grep on the host (as root with
  the stored password when there is one) and in every running container (cap
  30). Sites land in the scan JSON (`web_servers`); `service.RecordWebDNS` then
  links each valid name to its DNS record, the host and the services serving it
  or receiving its `proxy_pass`/`fastcgi_pass` — creating the record when the
  name resolves from the Bridge server. Only adds; trashed records are never
  recreated; stopped host servers contribute nothing. `LinkableName` and
  `frontend/src/lib/webDns.ts` `linkableName` are twins.
  The same pass keeps the host's **web routes** (`web_routes`, v134,
  `store.WebRouteRepo`): one row per site name × nginx location path × target
  (`path ''` = whole site), with the host and service it reaches. They are
  scan-owned: each scan replaces the proxy host's rows, except that a server
  with an `error` keeps its own previous rows (by its proxy service; the whole
  host's when it has none) and a scan with no web server at all keeps them all. Targets
  resolve like the links: exactly one live host by `hostname`, the service by
  port from that host's latest scan — `service_inventory` `host_ports`, then
  `port_owners` of a published container. `service.LinkInboundRoutes`
  (in `recordScan`, right after) is the backend's side: rows aimed at the
  scanned host's address are resolved again and their DNS record gains the
  host/service links, so whichever side is scanned last closes the link.
  Reads (`web_routes` on host and DNS detail; `proxies to` graph edges) follow
  the **proxy** host's visibility and blank the ends the caller can't see.
  Status: `linked` · `no_service` · `not_scanned` · `unknown_host`. Ports a
  Rancher 1.x host publishes through iptables DNAT are in no scan
  (`no_service`).
- Kong in the scan (`internal/sshtest/kong.go`, part of the web probe): each
  running node — an OpenResty master whose `-p` prefix holds a `.kong_env` —
  is asked its Admin API on localhost (of `.kong_env` only `admin_listen` is
  read: the file also holds `pg_password`), through curl or, in Kong images
  that have none, the bundled `resty`. It becomes a web server of kind `kong`:
  its routes are sites (route host → site, `_` when none; route path →
  location) forwarding to the service, or to every target of the upstream the
  service names, so `RecordWebDNS` and `web_routes` treat Kong like nginx.
  The node (`WebServer.kong`: version, database, DB reachable, traffic,
  listeners, upstream target health) shows in the scan pane. Kong's OpenResty
  is "nginx" in `ps`/`ss`: the nginx catalog entry skips Kong processes
  (`SkipProc`), `claimKongPorts` gives a reached host node's listeners to the
  `kong` service, and next to Kong an error-only `nginx -T` is dropped. Kong
  gains a `service_dependencies` row (only added) on the service owning its
  `pg_host:pg_port`. Kong JSON encodes an empty list as `{}` (`kongList`).
  Plugins and consumers are not read (plugin config can hold secrets).
- Git checkouts in the scan (`internal/sshtest/gitremotes.go`): one session
  walks every local filesystem (depth 6; pseudo, docker — wherever `docker
  info` puts its data root —, podman, cache and snapshot trees and
  `node_modules` pruned; 100 checkouts max) for `.git` directories on the
  host (as root with the stored password when there is one, else in one
  `sudo -n` shell when that needs no password) and in every running container
  (cap 30). Of each `.git/config` only section headers (all but
  `[remote "…"]` blanked, case-insensitive like git) and `url =` lines leave
  the VM, `user:password@` cut on both sides; Go keeps only remote urls.
  Per checkout it also reads HEAD from the files (`commit`, `branch`; a ref
  only under `refs/heads` with no `..`, since the walk may run as root) and
  `pulled_at`/`pull_kind`: the reflog's last clone/pull, or `FETCH_HEAD`'s
  mtime when a fetch came later. Only hash, branch, time and kind leave the
  VM, never a reflog line (author, clone URL). Every file is read only after
  `[ -f ]` (a FIFO planted at HEAD, a ref, `packed-refs` or `logs/HEAD` would
  block the walk), and a reflog line counts only with an all-digit time and the
  word exactly `pull` or `clone` (`TestGitInnerScriptRuns` plants both). Each
  container frame ends with its `docker exec` status (`@@exit N`, taken off
  by `splitCtrFrames`): a walk that never started counts as done only for
  126/127 (no shell in the image). In the synchronous scan it must stay well
  inside the browser's 120 s scan request or the whole scan is lost:
  host walk 20 s, containers started within 30 s (8 s each), unprivileged
  deadline 60 s; a background scan (`CaptureJob`, below) gets 180 s, 300 s and
  9 min. `git_remotes` is `null` when the probe didn't run, `[]` when
  it found none; `git_remotes_partial` marks a list that may be short (find
  exit > 1, cap, a container skipped, cut, paused or restarting, or the
  unprivileged fallback after a failed root run).
  `service.RecordGitLinks` turns remotes on the configured GitLab into the
  host's **scan links** (`gitlab_repo_links.source = 'scan'`, v123):
  `gitlab_project_id` 0, keyed by lowercase path, so a repo the token can't
  see is linked too. It adds what's found (never next to a manual link of the
  same repo) and prunes only scan links, only on a complete list; manual links
  are never touched. Readers resolve id 0 by path (the inventory's `repoFor`,
  the fix plan's `SearchProjectByPath`); the fix plan takes scan links last,
  after every curated source, so they never crowd out a chosen repo.
  Settings › Repositórios GitLab (`GET /api/settings/gitlab/repos`) reads
  every live host's latest scan (`HostScanRepo.LatestGitRemotes`): `found`
  on each repo (host, its `hostname` as `host_address`, path, commit, last
  pull; the "found on VMs" and "outside this GitLab" lists export it as CSV;
  scan links show
  there, not as host refs; one the latest scan couldn't check shows as the
  host with no path), found repos the token doesn't list in `unlisted`, and
  remotes on other servers in `foreign`, grouped by `gitlab.RemoteHostPath`.
  **Trust boundary:** scan links come from data the VM controls — any user
  who can write a `.git/config`, any container's own shell. They are hints
  about what runs where, never authorization: the fix-plan model reads every
  scan-linked repo the token can see (after the curated ones), so never give
  scan links more weight than that.
- Disk in the scan (`internal/sshtest/storage.go`): every local filesystem
  (`df -lPTB1`, no tmpfs/overlay/snap/container mounts, bind mounts once),
  network mounts (listed, never counted), raw disks (`lsblk`, "unused" when
  nothing is on them) and LVM free space (`vgs`, as root with the stored
  password). `Storage`/`StorageUsed` (→ `RecursoArmazenamento`, hosts-page
  totals) sum the local filesystems; `DiskPercent` (card, sorting,
  `alerta-recursos`, `sub-utilizado`, `host_scans.disk_pct`) is the **fullest**
  one (`DiskFullest`), like Sentinel; `df /` is only the fallback.
  Corruption: `fs_errors` (`osupdate.go`, shared by this probe and the update
  scripts) reads ext4's superblock error counter from `/sys/fs/ext4/*/errors_count`
  (no root; dm names resolved through `/proc/mounts`). Non-zero → `Filesystem.errors`
  / `errors_since`, release warning `fs_errors`, host tag `filesystem-corrompido`
  (the fleet filter). Only fsck at boot clears it. ext4 only, XFS keeps no counter.
- OS map and updates (Hosts › Sistemas operacionais): a host's OS is its own
  `dependency_inventory` row with `kind='os' AND container = ''` (`scope=host`
  on the dependency endpoints); the scan adds `arch` and `reboot_required`.
  Update runs (`/api/ssh/os-updates/*`, admin, `internal/api/os_update_job.go`)
  run `check | packages | security` on a set of hosts in the background and
  write every step to `os_update_runs` / `os_update_results` (a restart marks
  what it cut `interrupted`). On the host one script (`sshtest/osupdate.go`)
  picks apt / dnf / yum / apk itself, runs **detached** as root (setsid, log and
  exit code in `/var/lib/bridge-osupdate/run-<id>.*`, world-readable so polling
  needs no sudo) and reports through `@@key value` lines; never run apt on the
  SSH session itself — a dropped session kills dpkg halfway. On a corrupted
  filesystem (`fs_errors`) `packages`, `security` and `release` (its precheck too)
  skip before touching anything (`fs_guard`); `check` still runs, and every
  failure or skip names the filesystems (`fsNote`). apt's own errors there
  ("Structure needs cleaning", errno 117) never say why. Containers are
  never upgraded (rebuild the image). Each host is rescanned through
  `sshHandlers.recordScan`, the scan's own post-capture path.
  `release` (`osReleaseScript`) is one host per run, always reboots, 3 h:
  Ubuntu LTS → LTS, Debian N → N+1 (codename rewritten in the apt sources,
  `/etc/apt` backed up and restored only if the new lists can't be fetched),
  Alpine 3.x → 3.x+1; RHEL family is skipped. It skips, changing nothing,
  with a reboot pending, < 5 GB on `/` or packages still waiting (what
  `apt-get -s upgrade --with-new-pkgs` would install — Ubuntu's phased updates
  stay in `apt list --upgradable` after an update). Those checks run first,
  as their own detached pass (`ReleasePrecheck`, `@@ready` right before the
  first change), so a refusal never costs a backup. `update_first` (v128)
  chains a package update and, when it asks, a reboot before the release in
  the same run. With MinIO set up a release backs up unless the request says
  `backup: false` **and** either the host has a kept backup that isn't a
  restore's undo (`lastFullBackup`, checked in MinIO) or `allow_no_backup`
  is true (no backup at all, said out loud in the modal); otherwise 400. Its tests
  run it on a fake root through `BRIDGE_ROOT`.
  Release risks (`internal/sshtest/releaserisk.go`, `VMInfo.ReleaseRisks`,
  `null` when the probe didn't run): what SAPASP-CONCURSO's 20.04 → 22.04
  tripped over. It lists:
  - packages from a PPA / another release / no source (`[installed,local]`);
  - disabled or leftover sources, and locally modified conffiles (md5 of
    `dpkg-query ${Conffiles}`, not `dpkg --verify`, which hashes everything);
  - pending `*.dpkg-dist`/`*.ucf-dist`, failed units, `dpkg --audit`;
  - Apache `Listen` ports and each FCGIWrapper / `proxy:unix` PHP handler,
    with whether the binary its wrapper execs (or the socket) exists.
  Only names, paths and ports leave the VM. Warnings are derived at capture
  (with `web_servers`: a vhost on a port Apache doesn't `Listen` on is never
  served) and only rendered by the UI. They never block: a release first
  takes a fresh scan (`TestCapture` + `recordScan`) and keeps its warnings in
  the result's report. Every failure path of both update scripts goes through
  `fail` → `diagnose`, which prints `@@dpkg_broken` and `@@dpkg_error pkg: msg`
  from the part of `term.log` / the dist-upgrade logs written during the run;
  `exitReason` names them. Every kind but check and backup stores
  `os_update_results.report` (v129, `service.ReleaseReport`): dpkg's errors,
  `CompareScans(before, after)` (stopped services, new failed units, new
  `*.dist`, lost PHP handlers, new foreign packages) and the host's DNS names'
  `/` before and after (`ProbeSites`, body read for PHP error text, never
  stored). shortcut: only `/` of each name.
  `repair` (v135, `sshtest/osrepair.go`) is one host per run, detached like the
  others, rebooting only when asked: `dpkg --configure -a` keeping local
  conffiles (failure → `fail`/`diagnose`, stop), `apt-get -f install` only when
  `apt-get check` fails, `@@dist_file <path> <n>` per `*.dpkg-dist`/`*.ucf-dist`
  (changed-line count only, never contents; applying one stays manual),
  `@@unit_restart <unit> ok|failed` per failed unit but `user@*` (judged by
  `systemctl is-active`, not the restart's exit code), `@@reboot yes` when one
  is pending or a newer kernel sits in `/boot`. The report adds
  `unit_restarts` / `dist_files`. The Manutenção tab offers it when the scan's
  `release_risks` has `dpkg_broken`, failed units or pending dist files; a run
  result whose report has dpkg errors links to it.
  Host backups — who owns what: the **MinIO integration** (`internal/integrations/minio`,
  settings group `minio`) is the connection only (endpoint, public URL, keys,
  bucket; its test changes nothing). The **host backups feature**
  (`service.BackupDefaults`, group `osbackup`, Settings › Hosts) owns the
  prefix, retention and default paths. A host's **profile**
  (`host_backup_profiles`, v127, `GET/PUT /api/hosts/{slug}/backup-profile`)
  overrides the paths; a **run** may override them once (`backup_include` /
  `backup_exclude`). Each list resolves on its own: run → host → defaults
  (`service.EffectivePaths`); an empty list inherits; each result records the
  paths it took. A host's files (minus every pseudo / container / network
  mount from `/proc/mounts`) leave the VM as one `tar | zstd` stream on the
  SSH session's stdout (`sshtest.StreamBackup`) straight into MinIO (multipart
  64 MiB parts) — nothing is written on the host and no credentials go to it.
  An exclude wins over an include beneath it (keeping docker volumes means
  excluding docker's other subdirectories, not the root). No backup → no
  update. After a success whose rescan answered, the object is deleted unless
  `keep_backup`; a failed host keeps it, downloadable through a one-hour
  presigned link (`minio_public_url` when browsers can't reach the endpoint).
  Release runs back up when MinIO is set up unless told not to (above); kind
  `backup` only backs up and always keeps. Retention: `osbackup_retention_days` (default 30) is
  Bridge's own lifecycle rule `bridge-os-backups` on the prefix, applied from
  Settings › Hosts and on every backup run — read the bucket's configuration,
  swap only that rule (the datalake's bucket has its own). The rule deletes
  without telling Bridge: `GET …/os-updates/backups?host_id=` checks each kept
  backup in MinIO and marks the gone ones `deleted`; the fleet list
  (`…/backups`, no host) drops them by age. MinIO images now need a login, so
  the tests sign links offline and stream into a fake instead of a container.
  UI: every entry point opens the same modals — the host's admin
  **Manutenção** tab (OS, pending updates, backup profile, kept backups, its
  runs), the hosts list's bulk menu (Atualizar SO… / Fazer backup… over the
  listed hosts), the OS tab (by distro version) and Vulnerabilidades (a
  distro package with OSV CVEs → security update; an EOL OS → release).
  `OSUpdateModal` takes hosts or distro groups; `OSBadges` is the one look of
  EOL / reboot / backup. The backup preview (`lib/backupPreview.ts`) reads the
  latest scan: filesystems, a database running on the host (its data dir),
  docker volumes, files ≥ 1 GiB.
  Restores (v126) are runs of kind `restore` (`POST …/os-updates/restores`,
  `sshtest/osrestore.go`): a kept backup goes back onto its host, into
  `/var/lib/bridge-restore/run-<id>` (root-only) or over the chosen paths —
  those paths are backed up first and kept (the undo); all of `/` in place is
  refused. The host downloads straight from MinIO through a six-hour
  presigned link signed for the internal endpoint, fed to `curl -K -` on
  stdin: a link on a command line is readable by every local user in /proc,
  and it must never reach the world-readable log. Run scripts are `600`.
- Scan on legacy VMs (`internal/sshtest/session.go`): every scan session opens
  through `newSession`, never `client.NewSession` — sshd's default `MaxSessions
  10` refuses the 11th concurrent session with an `OpenChannelError`
  (Prohibited), and Go's client then failed silently, so probes just vanished;
  `newSession` retries that refusal (also `connect failed`, what OpenSSH 7.6+
  answers) and, inside a capture, first waits for one of 8 slots, so the cap
  is not reached. A command that was refused or cut at its deadline is counted
  and ends in the scan's `warnings`: its probe is empty, not "nothing found".
  `docker ps` alone decides `containers_known`; CPU is sampled over its own
  second before any probe (`cpuSampleCmd`). New probes open through `newSession` and
  start their script with `scanPath` (`/usr/sbin`, `/sbin` appended; some older
  scripts inline the same export): a non-interactive CentOS 7 PATH has no
  `ss`, which left `ports` null on every CentOS host. Process details
  (`procdetails.go`) run as root when Bridge has the password; the systemd
  unit comes from `/proc/<pid>/cgroup`, readable without root (`unit`,
  `started_via = systemd`). Cron asks for the daemon name first (RHEL
  `crond`), then is-active/is-enabled for that unit only; a job whose
  absolute binary doesn't exist gets `missing_binary` (a real `/ust/bin/certbot`;
  without root only where the scan user can traverse, never a `$`/`%` path).
  nginx sites keep `locations` (path → targets, upstreams expanded);
  `proxy` stays the flattened union for the old readers.
- Java app servers (`appservers.go`, `services.go`): JBoss AS, WildFly/EAP,
  Tomcat and GlassFish are matched by **main class**, not by process name (host
  processes only: a container PID belongs to its container), and
  yield one service per instance, keyed `<catalog>@<instance>` (the systemd
  unit, else the install dir) — two JBoss on one host stay two services.
  `HostPorts` come from the PID's own ports with the likely HTTP port (80xx) first, so a
  proxy target resolves to the right instance; deployed `.war`/`.ear` (plus
  exploded dirs on Tomcat and WildFly) go in `apps`. `service.RecordWebDNS`
  also links a record whose `proxy_pass` points at **another VM**: to that host
  only when exactly one live host has that hostname (ambiguous → none), and to
  the service whose latest-scan `HostPorts` holds the port. Only adds.
- Secrets in the scan (`service.RecordScanSecrets`, `internal/service/scansecrets.go`):
  a command line is where legacy VMs keep their secrets (`-D…`, `--…`,
  `NAME=…`, URL userinfo, mysql `-p`). Each one goes to the vault
  (`vault.UpsertScanSecret`: `env_var`, host-scoped shared, `group_label`
  `scan-<origin>`, upper-snake name, origin taken from the command line alone
  so the identity is stable) and is replaced in the scan by `{{secret:<id>}}`
  (`{{secret}}` when it can't be registered) **inside `recordScan`, before the
  scan is stored or returned** — a raw value never reaches `host_scans` or the
  response, an error or a log line: a value leaves the vault only through the
  audited reveal (`GET /api/secrets/{id}/reveal`, which writes a
  `secret_audit_log` row) or a share-bundle redemption (`revealRaw`, gated by
  the same permission when the bundle is created, logged in
  `share_bundle_access_log`). A trashed identity is never recreated. Revealing a
  `scan-*` host secret needs `hosts.secrets.reveal` (v130, seeded for editors);
  only admins move a host secret into or out of a `scan-` group. At startup
  `service.RunScanSecretsBackfill` (`cmd/web.go`) redacts old `host_scans`
  rows, synchronously, resuming after a high-water id saved every batch; a
  scan `RecordScanSecrets` wrote carries `secrets_redacted` and is never
  re-read. UI: the host tab **Segredos** (`?tab=secrets`, editors) lists them,
  with reveal only for `hosts.secrets.reveal`, and scan views render the
  tokens as lock chips linking to it (a plain chip for viewers).
- Background scans (`internal/api/scan_job.go`, v132): a scan run is an
  `os_update_runs` row of kind `scan` on the OS update runner — `ListRuns`
  and every OS-update view leave scans out. `POST /api/ssh/scans`
  `{host_ids, concurrency?, method?}` (editor, 202, default concurrency 10),
  `GET /api/ssh/scans[?active=1&host_id=]`, `GET …/{id}`, `POST …/{id}/cancel`;
  a run is seen and cancelled only by its requester and admins (404 otherwise).
  `scanHostRunner` dials like `handleTestConnection` (`scanMethod`, then
  `service.DialHost` and its pinned key; a dropped connection is retried, a
  refused login or changed key never), captures with `sshtest.CaptureJob`,
  reloads the host (an edit made during the scan's minutes survives), then
  `noteTest` (shared with the synchronous scan) and `recordScan`; a result's
  `output` is recordScan's summary as JSON. Past `scanHostTimeout` (20 min) the
  client is closed and **nothing is recorded**: a closed client makes every
  probe come back empty, which would mark the host's services offline.
  `TestCapture(client, pw, mode)`: `CaptureSync` keeps the budgets of the
  browser's 120 s request (`POST /api/ssh/test/{slug}`, still behind SSH
  operations' tests); `CaptureJob` (scan runs, OS-update rescans) raises the
  per-command deadline, the git walk, the containers' start budget and the
  unprivileged git deadline (`budgets`, `test.go`), never the output caps. The
  per-command budget is looked up by client (`budgetOf`), so `runCmd` callers
  take no mode. UI: the hosts list's batch scan and the host's scan button
  start runs and poll them (`useScanRun`); a reopened page picks up the
  caller's active run.
- Share links list (`/shares`, `vault.scanBundleViews`): items, secret and API
  names are read in bulk; wiki titles come from Outline at most once a day per
  page (in-memory `wikiTitleCache`, 24h), so a renamed page shows its old title
  in the list until then. The redeem page always reads Outline live.
- Files on share links (v137, `internal/vault/share_files.go`,
  `internal/api/share_file_handlers.go`): a link can hand files out (item type
  `file` → a `share_files` row of kind `template`) and, with `accepts_uploads`,
  take `.xlsx` workbooks back (`share_bundle_submissions`). The guest never
  gets an account. Content sits in MinIO under `bridge/share-files/`,
  **encrypted by Bridge with the vault key before it leaves the process** (the
  bucket is the datalake's); Postgres keeps name, size, SHA-256 and nonce, and
  a purge deletes the object but keeps the row. Guest uploads must pass
  `vault.CheckXLSX` (extension, declared type, `PK` at offset 0, ZIP directory
  with no duplicate or backslash names; no macros, ActiveX, embedded objects,
  external links or data connections — judged by the content types the file
  **declares**, not by its folders) within the link's caps (default 10 files
  of 5 MB, at most 50 of 20 MB; a file `rejected` for correction frees its
  slot). The object is PUT **before** the short transaction that counts the
  slot under the link's row lock (`recordSubmission`): a slow store must not
  hold the link. Files handed out may be any type and are always served as a
  download (`serveFile`: attachment, octet-stream, nosniff). A link that takes
  files always has a passphrase of at least 12 characters — Bridge generates
  one when none is given, answers it once at creation and **never mails it**
  (`PassphraseApart`).
  **Who works a project's exchange** (its template set, its links, what they
  received, their access log): admins, and editors on the project's
  **responsible** side — an org unit holding the project's `responsible` grant
  is in their visible set. `creator` and `global` grants open the project, not
  its files, so this is `responsibleSideSQL`, not `store.VisibleExpr`; anyone
  else gets 404. That side reads, downloads and sets a file's status; renew,
  revoke, resend and purge stay with the link's owner and admins. Retention:
  content is purged 60 days after receipt at the latest and 30 days after a
  file is marked `processed` (the hourly `ShareLinkJanitor`, `WithFiles`), with
  the bucket rule `bridge-share-submissions` (61 days, set when such a link is
  created) behind it.
- A project's backlog on a share link (v138, `internal/vault/share_backlog.go`):
  item type `issues` (ref_id = the project; filter as JSON in the item's
  `selector`: board columns, empty = all but `done`, and whether assignee
  names go along). Read **live** at every opening, like the rest of a link.
  What leaves Bridge is the board's planning work and nothing else of an
  item: only items whose **parent is the project** (`entity_type = 'project'`
  — not every row naming it in `project_id`, which is a link an item on a
  service or an org unit can carry), only `issues.source` in the allowlist
  `backlogOrigins` (`manual`, `canvas` — never alerts, vulnerability findings
  or an origin added later), not archived, and only the columns `backlog()`
  selects (title, markdown description, status, priority, dates; assignee
  **display names** only on request, never a login) — an item's links to
  hosts, DNS, services and alerts, its creator and `source_ref` are never
  read there. Items come out in reading order (in progress first), so the
  500-item cap cuts ideas, not work in hand. One backlog per project per
  link; a backlog item resent without its filter keeps the stored one
  (`keepIssuesFilters`). Because a board can go out, where an item sits and
  where it came from are the **server's** word in the issue handlers: a
  create or a move needs `CanSee` on the project and on the new parent, and
  `source` is fixed at creation (`settleIssueEdit`; a blank one becomes
  `manual` on a person's edit, and both create routes default to `manual`).
  Whoever sees the project may share its board (`store.VisibleExpr`, the
  board's own rule — unlike received files).
  The owner's preview (`GET /api/projects/{id}/share-backlog`) runs the same
  `backlog()` the guest read does: one rule, no drift. The description is
  shown to outsiders as written, and an edit on the board shows on the next
  opening: nothing internal belongs in it.
- Public share routes (`GET /api/share-bundle/{token}` and the three under it):
  the passphrase travels percent-encoded in `X-Share-Passphrase`, never in the
  URL; `scrubPath` redacts the token in every log line; `openBundle` is the one
  gate ladder (a refusal on a link that exists is logged as `denied` with the
  reason — a wrong passphrase every time, a dead link once a minute; a
  request with no passphrase is the page asking and is neither hashed, logged
  nor counted; only `RedeemBundle` takes a view, in one conditional UPDATE);
  one `auth.KeyMeter` limits them per caller address (checked first: past its
  budget a caller touches no other key) and per link, and locks a link for 15
  minutes after ten wrong passphrases (429) — the try is taken **before** the
  Argon2 hash and given back unless the passphrase was wrong
  (`sharePassphraseSettled`), and at most four hashes run at once. The lock is
  per link: whoever holds only the URL can keep it locked. The upload route
  gates **before** it reads the body (`UploadCap`). The caller address is
  `auth.ClientIP`: the nearest `X-Forwarded-For` hop that is not a trusted
  proxy, counted only when the request itself came from one — every private
  address by default, or only `SSHCM_TRUSTED_PROXIES` (comma-separated CIDRs)
  when set.
- Host page tabs (`frontend/src/app/hosts/[slug]/HostDetail.tsx`): **Operações**
  has two sections, Comandos SSH (editors) and Manutenção (admins only);
  **Vulnerabilidades** (`HostVulns`) is the host's software with each version's
  CVEs inline and then the scanner findings (`DependencyList` expands a row to
  its installations' CVEs on the fleet page too; more than three installations
  open one at a time); **Monitoramento** has Requisições and Sentinel, each under its own
  condition, the tab showing when either applies. `TAB_LINKS` maps every
  `?tab=` value to its tab and section, the keys of the merged tabs included
  (`maintenance`, `sentinel`, `requests`, `dependencies`): a new deep link goes
  there. A link to a tab the caller can't see opens nothing.
- Passwordless sudo (v136, `internal/sshtest/nopasswd.go`): the scan's startup
  batch asks `sudo -n true`; the answer is `sudo_nopasswd` in the scan and on
  the host (`HostRepo.SetSudoNoPasswd` from `recordScan`; scan-owned — `Create`
  and `Update` never write it). A host with no stored password whose root needs
  none (key-only + NOPASSWD) is elevated with `sshtest.NoPassword`: a stand-in
  that passes every `password != ""` guard, while the three places that talk to
  sudo (`sudoInvocation` in `runSudoCmd` / `runSudoCmdPTY`,
  `Privilege.feedsPassword`) run `sudo -n` and feed nothing. API root
  operations take `sudoSecret(host, stored)` instead of the raw password
  (custom ops, docker group / log rotation, nginx cleanup, agent install,
  create / delete user). Still need the real password: testing it, and
  installing a key (it is the login password there). A stored password always
  wins. New root code must go through those sinks, never write a password to
  sudo itself.
- Scan pane (`frontend/src/lib/scanSections.ts`, pure, tested): five groups by
  question (Recursos, Cargas, Web, Acesso e segurança, Sistema e manutenção),
  each showing only the sections with data; a closing note lists what the scan
  found nothing for and what it did not check (`notRun`: quick test's deep
  facts, `containers_known: false`, a cut git walk). `scanWorkloads` makes one
  row per container / service (with its processes) / unclaimed process, each
  with its ports; `siteFacts` puts a site's traffic and code on its web-server
  row. A card whose data all rides on other rows is `elsewhere`: not drawn,
  not listed. A new section needs its rule in `sectionState`, mirroring the
  component's own empty rule.
- DNS proxy (v139, `internal/service/dns_proxy.go`): a record has two
  scan-owned targets — `obs_target`, what Bridge's server resolves (the inside
  view: a backend or a proxy's internal address), and `ext_target`, what the
  name resolves to outside the network. The outside one is posted by hand:
  `sshcm dns-external-scan` (`cmd/dns_external_scan.go`), run on a notebook
  **off the VPN**, lists the domains, resolves them with the probe's own
  `resolve` and posts `POST /api/dns/external-scan` (editor; by domain, only
  records the caller sees, the rest come back in `unknown`). It refuses to post
  when more than a quarter of the answers are private addresses
  (`InternalAnswers`; names that spell their address,
  `…10.0.122.91.sslip.io`, don't count; a few stray ones are posted with a
  note); `--file` posts a
  prepared payload; `--resolver 1.1.1.1` asks that DNS server instead of the
  machine's (some connections' DNS times out on names with no address). A
  lookup that fails is retried, then skipped and listed, never stored as "not
  public". `ext_observed_at` set with an empty target = not public.
  `dns_proxy_aliases` (target → alias, several targets per alias; `GET`/`PUT
  /api/dns/proxy-aliases`, admin writes, edited from the DNS list's bulk menu)
  names the entry point behind a target. `proxy` on every DNS read is computed
  in SQL (`dnsProxyExpr`): `sslip.io` (`models.ProxySslip`) for an sslip.io
  name, before any alias (it reaches the address it spells, no proxy in
  front), else alias of an internal target, else of an external
  one (the team's choice: they work from inside), else `outros` (`models.ProxyOther`) when the record has a target, `""`
  when it resolved nowhere. Never stored, so an alias edit re-labels every
  record at once. `?proxy=` filters by alias, `sslip.io`, `outros` or `none`;
  the aliases `sslip.io` / `outros` / `none` are reserved.
  sslip.io names are never looked up (`service.SpelledIP`, in `resolveWith`):
  the target is the address the name spells (`a.b.c.d` or `a-b-c-d` before
  `.sslip.io`) and the HTTP / cert probes dial it — the FortiGate answers its
  block page (208.91.112.55) for sslip.io from the Bridge server. The Coolify
  DNS sync skips an fqdn that is an IP (v143 trashed the ones it had made).
- Proxies and gateways in the topology (`internal/api/graph_handlers.go`,
  `frontend/src/lib/topology.ts`): a host whose address (`hostname`) is a proxy
  alias's target **is** that proxy — no field marks it. Its graph node carries
  `proxy: <alias>` (card, profile and node show it; `useHostProxy`), and every
  DNS record gets an `enters through` edge to its proxy's host
  (`GraphLinks.DNSProxyHost`). Focused views show the focus node plus its
  neighbours, then what stands in front of what is shown: the proxy host of
  each DNS record and the service with a `proxies to` edge into each service
  (`focusSet`'s `front`, one hop). Services can be boxed by `manager`
  (`serviceManager`: Coolify when its sync knows the resource, else the
  orchestrator tool set by hand).
- Topology on share links (v140, `internal/vault/share_topology.go`,
  `internal/topology`): item type `topology` (ref_id = the project) shows a
  guest the project's topology, read live at every opening, like `issues`.
  The graph builder moved out of the handler into `internal/topology`
  (`Build`, what `GET /api/graph` serves); `ProjectView` is the Go twin of the
  frontend's `focusSet` for a project — change both. What leaves is an
  **allowlist** (`ForGuest`): names, kinds, status, relations, a host's proxy
  alias, a service's manager, a database's engine; never slugs, container
  names, URLs or database names, and a host's address only when the owner
  ticked it (`TopologySelector.Addresses`). It is built with the visibility of
  the user who created the link (`ownerContext`), so a project shared between
  entidades never shows the other side's hosts; an owner who lost their reach
  shows nothing. One topology per project per link; a resent item keeps its
  option (`keepTopologyOptions`). The owner previews the same read through
  `GET /api/projects/{id}/share-topology`. UI: "Compartilhar topologia" on the
  project's Topologia tab (`ShareTopologyDrawer`); the guest page renders it
  with `TopologyGraph readOnly` inside a query client that fetches nothing
  (`ShareTopology`): a guest has no session.
- DNS redirects (v141, `internal/service/dns_observe.go`): the DNS scan follows
  a redirect **one hop** when it leaves the name (another host; http → https
  on the same name and paths don't count). `obs_redirect` is where it leads,
  without its query (it may carry a token); `obs_redirect_error` is what is
  wrong with that destination's certificate (`probeCert`; "" = fine or not
  https). A name with a sound certificate that redirects to a site with a bad
  one is certificate state `redirect` (frontend `lib/dnsCert.ts`), counts in
  the TLS error indicator and matches `cert=error`. An sslip.io name counts
  in neither (`certFailing`, `dnsSslipExpr`): it spells an internal address no
  public CA signs; its card still shows the certificate. A destination that lands
  on one of our own hosts and isn't inventoried is created with that host's
  entidades and a link to it (`DNSService.inventoryRedirect`); one elsewhere
  (a login provider) is never listed, a trashed one never recreated.
- Traefik in the scan (`internal/sshtest/traefik.go`, part of the web probe):
  the applications behind Traefik only see their container's address, so the
  names come from Traefik itself, wherever the `traefik` binary is (its
  container). Its API on port 8080 when it answers (`/api/http/routers` and
  `/api/http/services`; middlewares, where basic-auth users live, are not
  asked), else only the `Host(...)` expressions of its file provider's
  dynamic files — never the files. Web server kind `traefik`; a target
  written as a Swarm service name resolves to its task container
  (`containerIs`). Covers Easypanel (file provider on Swarm; 19 names on
  SAPASP-AVALIE06). Coolify and docker-compose configure Traefik with
  **container labels**, which its container can't see: the host part
  (`traefikLabelsScript`, section `@@traefiklabels`, read only from the host,
  never from a container frame) lists each running container's name and only
  its `traefik.http.routers.*.{rule,service,tls}` and
  `traefik.http.services.*.loadbalancer.server.port` labels — middleware
  labels (basic-auth users) are filtered on the VM. `withTraefikLabels` merges
  them into the Traefik server the probe met (clearing its "API did not
  answer" error), targets being the labeled container on its service port.
- Coolify names (`service.coolifyName`): the Coolify sync gives a scanned
  container still named after itself (its nickname holds the resource uuid —
  no person typed it) its resource's name: the resource for an application or
  database, "<stack> · <member>" for a stack's part, "<db> · proxy" for a
  database proxy, the same rule as placeholders. `RenameIf` only renames while
  the name is unchanged; a scan never rewrites a nickname.
  A pull request's preview container (`<uuid>-pr-7`, `<member>-<uuid>-pr-7`;
  `coolify.ContainerKey` keeps `-pr-7` in the key, `PreviewID`) is a row of
  its own with its app's uuid: the sync stamps the app's fields (no branch: the
  API doesn't give the MR's) and mapped project, names it "<app> · PR #7", and
  leaves it out of the app's matched / placeholder decision and of the app's
  domain links (`ServiceIDsForCoolify`). Its sslip.io name comes from the scan
  (Traefik labels), not from Coolify: the API lists no previews.
  A preview offline for 7 days (`previewGrace`: the scan marked it offline and
  hasn't seen it since) is a closed MR: the sync moves its row and the names
  Coolify gave it (`Resource.PreviewDomains`, the app's
  `preview_url_template` per fqdn host) to the trash, both restorable. A
  compose member's preview keeps its names (not in the API); a reopened MR's
  name stays in the trash (scans never recreate a trashed record).
- Daily routines (`internal/api/routines.go`, Settings › Rotinas, admin): once
  a day at a set time in a set timezone (default 04:00 America/Fortaleza)
  Bridge runs the Coolify sync (`runCoolifySync`, the same as `POST
  /api/coolify/sync`; first, so the DNS scan sees what it links), the DNS scan,
  and starts a background scan run over the hosts with a login that worked.
  Each part has its toggle (`sync_coolify`, on for settings saved before it
  existed). **Off by default.** One goroutine ticks every
  30 s; the instance that first writes today's date
  (`AppSettingsRepo.Claim`, one statement) runs it, so a restart or a second
  instance never runs a day twice. A missed time is caught up for two hours,
  then waits for tomorrow. `POST /api/settings/routines/run` runs it now
  without counting as today's. Settings live in `app_settings` (`routines`
  JSON, `routines_last_day`, `routines_last_result`); `time/tzdata` is
  embedded because minimal images ship no zoneinfo.
- APISIX in the scan (`internal/sshtest/apisix.go`, part of the web probe): each
  running node — an OpenResty master whose `-p` prefix holds `apisix/` — is
  asked its **Control API** on localhost (address read from the generated
  `nginx.conf`; it needs no key — the Admin API's key in `conf/config.yaml` is
  never read). The node's own `resty` fetches and keeps only where each route
  goes; **plugin config never leaves the VM** (client secrets, keys). It
  becomes a web server of kind `apisix`: route host → site (`_` when none),
  uri → location, upstream nodes → targets, so `RecordWebDNS` and `web_routes`
  treat it like Kong. An upstream with `pass_host: rewrite` targets its
  `upstream_host` (the node is a shared reverse proxy, the name is the
  application). A target written as a name resolves through that name's DNS
  record first (`remoteIndex.byName`: its one linked service and host), before
  the address-and-port rule — for every web server kind. The three lists are fetched at
  once, 2 s each (a container gets 6 s for the whole web probe); an upstream a
  route names that the list didn't bring is asked for by id
  (`/v1/upstream/<id>`), and what still fails is kept on the node
  (`APISIXNode.Warnings`, `Unlinked`) instead of reading as "no upstream" —
  on the SEAD gateway the first version read 24 routes and no upstream. The
  test data is the script's real output inside `apache/apisix:3.13.0-debian`
  set up like the gateway's bootstrap, both ways.
- Gateway module (v142, `internal/service/gateway.go`, Atlas › Gateway,
  `GET /api/gateway`, `/gaps`, `/routes?api_id=`): read-only. A **gateway** is a
  host whose latest scan has an `apisix` web server (`LatestWithWebServer`); the
  APISIX probe (`apisix.go`) adds `route_list` per node — id, name, hosts, uris,
  targets, `plugins` (sorted names only; the probe's Lua emits them as
  `plugin_names`, so a capture guard on the word "plugins" still means config)
  and `managed` (`labels["managed-by"] == "gateway-bootstrap"`) — and a node read before that
  field existed has `needs_rescan` (modes show after its next scan). **Plugin
  names may leave the VM; plugin config never does.** `setAPISIXModes`
  (`apisix_mode.go`) derives `mode`: `openid-connect` → `token`; a target on the
  `keycloak` host → `keycloak`; same targets as a token route → `public`; else
  `passthrough`. `internal` = the route has hosts and all are private/loopback
  or `.sslip.io`. A route's `links` are the gateway host's `web_routes` rows,
  joined through `LinkableName`; `matchAPI` ties a route to the catalog API
  whose URL sits on one of its hosts under its path (exact path wins, else the
  shortest URL path; a tie or no hosts matches nothing). `Gaps`: non-external
  APIs no route fronts, routes with no API (except `public` / `keycloak`) and
  hand-made routes (not `managed`) — reliable only when every gateway's routes
  were read (`gapsReliable`). `gateway.view` (editors, admins) gates the list and
  gaps; `/routes` is any authenticated user who can see the API (404 otherwise),
  feeding the API page's `GatewayRoutesCard`. Never writes to the gateway.
  **Desvios** (`gateway_bypass.go`, `GET /api/gateway/bypass`, `gateway.view`):
  one backend per route × target service (a route linked to no service is one
  backend with `reason: target_not_resolved`), with its **doors** — the DNS
  records linked to the service (`origin` when the domain is a host of one of
  the route's targets, else `dns`), other proxies' `web_routes` rows reaching
  the same service on its host (`proxy`; a gateway host's rows are the gateway
  itself, and the backend host's own row for an `origin` name is that origin), and the route's API's base and listed URLs (`catalog`). A name any
  gateway serves (every route host of every gateway, raw and through
  `LinkableName`) is never a door. `doorExposure`: an `.sslip.io` name or a
  private / loopback / link-local IP → `internal`; no record or never observed
  from outside (`ext_observed_at`) → `not_probed`; empty `ext_target` or only
  private addresses in it → `internal`; else `public`. `flagged` = `public`,
  for every kind — a public `origin` is the most direct bypass. Doors come
  flagged first (`sortDoors` in `gatewayModel.ts` ranks flagged, public, not
  probed, internal). Every repo read is scoped, so a hidden record is never
  read: its door stays, judged by its name alone (dropping it would reveal the
  record). **Direct traffic** (`gateway_traffic.go`, `GET …/bypass/traffic?range=`
  1h|24h|7d|30d, else 400): per distinct target service, the Traefik server
  spans of its `service.ServiceDomains` in SigNoz (`signoz.Peers`), grouped by
  direct peer and caller (first `X-Forwarded-For`, else the peer). A peer that
  is a gateway's `Address` gets an empty caller **in SQL**, so each gateway is
  one row before the 100-row limit (`PeersLimit`; reached → `truncated`, the
  counts are lower bounds); those rows are `via_gateway`, the rest `direct`,
  callers summed per address with three paths. `observed` = the service has
  domains and its host's latest scan (visible) has a `traefik` web server —
  without it "no traffic" and "not traced" look alike (legacy APIs). A caller
  is resolved to the one live host whose `hostname` is its address, blanked
  unless the viewer sees it. SigNoz off → `{available: false, reason:
  "not_configured"}`, a failed query (or the set of them past 30 s) → `reason: "error"`
  (logged, never returned); `/bypass` never touches SigNoz, so the doors always
  render (`GatewayBypassPanel` scopes the alert to its traffic panel). Both
  lists start from the routes: unread routes (`!gapsReliable`) put a warning
  above both cards, as on Lacunas.
- List endpoints return `{data, meta:{page,per_page,total}}`
  (`internal/api/list.go`), unwrapped client-side by `getList` /
  `getListPaginated` in `frontend/src/lib/api.ts`.

## Git flow

- `main` is what's released; `dev` is the integration branch. Nothing is
  committed straight to either.
- Every change starts as a branch off `dev` (`feat/<topic>`, `fix/<topic>`)
  and goes back through a pull request **into `dev`**. `dev` reaches `main`
  only through a `dev` → `main` pull request.
- Bring a branch up to date with `git pull --no-rebase origin dev` (merge,
  never rebase — see the global rules).
- Delete the branch (local and remote) once its PR is merged.
- Worktrees: `Bridge-dev` is the main checkout (holds `.git` and the
  `.env`) and sits on `dev` or the feature branch being worked on.
  `Bridge-main` holds `main` — a clean checkout with no `.env`, for
  before/after test runs. A parallel feature gets its own
  `git worktree add ../Bridge-<topic> -b feat/<topic> dev`; remove it
  (`git worktree remove`) when the branch is merged.

## Where to read more

- `internal/spec/entidades.md` — entidades / visibility spec
- `internal/spec/secrets-manager.md` — secrets model spec
- `frontend/README.md` — frontend overview
- `frontend/src/DESIGN_SYSTEM.md` — design tokens and UI rules
- `Plans.md` — historical status log in mixed Japanese/English; useful for
  archaeology, not a source of current truth