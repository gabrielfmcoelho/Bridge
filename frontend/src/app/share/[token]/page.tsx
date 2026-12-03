"use client";

import { use, useCallback, useEffect, useState } from "react";
import Button from "@/components/ui/Button";
import Input from "@/components/ui/Input";
import Card from "@/components/ui/Card";
import SectionCard from "@/components/ui/SectionCard";
import StatusAlert from "@/components/ui/StatusAlert";
import ApiReference from "@/components/atlas/apis/ApiReference";
import ShareIndexSidebar from "@/components/share/ShareIndexSidebar";
import ShareWikiSection from "@/components/share/ShareWikiSection";
import ShareKeyScopes from "@/components/share/ShareKeyScopes";
import ShareGuestFiles from "@/components/share/ShareGuestFiles";
import ShareBacklog from "@/components/share/ShareBacklog";
import ShareTopology from "@/components/share/ShareTopology";
import { RequestsPanel } from "@/components/telemetry/RequestsTab";
import { sharePassHeader } from "@/lib/api";
import type { BundlePayload } from "@/lib/types";
import { useTheme } from "@/contexts/ThemeContext";
import { useAppearance } from "@/contexts/AppearanceContext";
import { useLocale } from "@/contexts/LocaleContext";
import Divider from "@/components/ui/Divider";
import Icon from "@/components/ui/Icon";
import IconButton from "@/components/ui/IconButton";
import { ICON_PATHS } from "@/lib/icon-paths";

// Public reveal page for a share bundle (GET /api/share-bundle/{token}); a
// single-secret share is a one-item bundle too. The token IS the credential;
// an optional passphrase gates the reveal on top of it.
//
//   200 { ... }   -> reveal
//   401 { error } -> passphrase required or incorrect
//   404 { error } -> expired / revoked / exhausted / unknown
//   429 { error } -> too many requests, or locked after 10 wrong passphrases
//                    (Retry-After: seconds)
// We branch on HTTP status, never message text.

// Same switch as lib/api.ts: `npm run dev:mock` serves the redeem from /mock.
const API_BASE =
  process.env.NEXT_PUBLIC_USE_MOCK_API === "1" ? "/mock" : process.env.NEXT_PUBLIC_API_URL || "";

type ViewState =
  | { kind: "loading" }
  | { kind: "needsPassphrase"; incorrect: boolean }
  | { kind: "bundle"; payload: BundlePayload }
  | { kind: "gone" }
  /** minutes to wait; 0 when the server didn't say. */
  | { kind: "locked"; minutes: number }
  | { kind: "error"; message: string };

// The bundle content is organized into category tabs (Secrets / API / Wiki /
// Backlog / Files); only categories with content get a tab.
type BundleTab = "secrets" | "api" | "wiki" | "backlog" | "topology" | "usage" | "files";

async function redeem(token: string, passphrase?: string): Promise<ViewState> {
  let res: Response;
  try {
    // The passphrase rides in a header: a URL stays in proxy and access logs.
    res = await fetch(`${API_BASE}/api/share-bundle/${encodeURIComponent(token)}`, { headers: sharePassHeader(passphrase) });
  } catch {
    return { kind: "error", message: "share.connectionError" };
  }
  if (res.ok) {
    const data = (await res.json().catch(() => null)) as BundlePayload | null;
    return data ? { kind: "bundle", payload: data } : { kind: "error", message: "share.connectionError" };
  }
  if (res.status === 401) return { kind: "needsPassphrase", incorrect: Boolean(passphrase) };
  if (res.status === 404) return { kind: "gone" };
  if (res.status === 429) return { kind: "locked", minutes: Math.ceil((Number(res.headers.get("Retry-After")) || 0) / 60) };
  const body = await res.json().catch(() => ({}));
  return { kind: "error", message: body.error || `share.requestFailed:${res.status}` };
}

interface ParsedPayloadField {
  label: string;
  value: string;
  isCode?: boolean;
  isSensitive?: boolean;
  isLink?: boolean;
}

interface ParsedPayload {
  detectedType: "password" | "cred" | "sshkey" | "app_login" | "raw";
  fields: ParsedPayloadField[];
}

function parseSecretPayload(payload: string, type?: string): ParsedPayload {
  const trimmed = payload.trim();

  // If not JSON, it's raw
  if (!trimmed.startsWith("{") && !trimmed.startsWith("[")) {
    return {
      detectedType: "raw",
      fields: [{ label: "share.fields.secretValue", value: payload }]
    };
  }

  try {
    const data = JSON.parse(trimmed);
    if (typeof data !== "object" || data === null) {
      return { detectedType: "raw", fields: [{ label: "share.fields.secretValue", value: payload }] };
    }

    // Determine the type
    let resolvedType = type || "";
    if (!resolvedType) {
      if ("value" in data && Object.keys(data).length === 1) {
        resolvedType = "password";
      } else if ("username" in data && "password" in data && "private_key_pem" in data) {
        resolvedType = "sshkey";
      } else if ("username" in data && "app_name" in data && ("password" in data || "login_link" in data)) {
        resolvedType = "app_login";
      } else if ("username" in data && "password" in data) {
        resolvedType = "cred";
      } else if ("private_key_pem" in data) {
        resolvedType = "sshkey";
      } else {
        resolvedType = "raw";
      }
    }

    const fields: ParsedPayloadField[] = [];

    if (resolvedType === "password") {
      fields.push({ label: "share.fields.password", value: data.value || "", isSensitive: true });
    } else if (resolvedType === "cred") {
      fields.push({ label: "share.fields.username", value: data.username || "" });
      fields.push({ label: "share.fields.password", value: data.password || "", isSensitive: true });
    } else if (resolvedType === "sshkey") {
      if (data.username) fields.push({ label: "share.fields.username", value: data.username });
      if (data.private_key_pem) fields.push({ label: "share.fields.privateKey", value: data.private_key_pem, isCode: true });
      if (data.public_key) fields.push({ label: "share.fields.publicKey", value: data.public_key, isCode: true });
    } else if (resolvedType === "app_login") {
      if (data.app_name) fields.push({ label: "share.fields.appName", value: data.app_name });
      if (data.url) fields.push({ label: "share.fields.url", value: data.url });
      if (data.username) fields.push({ label: "share.fields.username", value: data.username });
      if (data.password) fields.push({ label: "share.fields.password", value: data.password || "", isSensitive: true });
      if (data.login_link) fields.push({ label: "share.fields.loginLink", value: data.login_link, isSensitive: true, isLink: true });
      if (data.notes) fields.push({ label: "share.fields.notes", value: data.notes, isCode: String(data.notes).includes("\n") });
    } else {
      // Generic JSON: list key-values nicely
      for (const [k, v] of Object.entries(data)) {
        const valStr = typeof v === "object" ? JSON.stringify(v, null, 2) : String(v);
        const isMultiline = valStr.includes("\n") || valStr.length > 80;
        fields.push({
          label: k.split("_").map((w) => w.charAt(0).toUpperCase() + w.slice(1)).join(" "),
          value: valStr,
          isCode: isMultiline,
          isSensitive: k.toLowerCase().includes("password") || k.toLowerCase().includes("key") || k.toLowerCase().includes("token") || k.toLowerCase().includes("secret")
        });
      }
    }

    return {
      detectedType: resolvedType as any,
      fields
    };
  } catch {
    return {
      detectedType: "raw",
      fields: [{ label: "share.fields.secretValue", value: payload }]
    };
  }
}

// Show / hide and copy are icons: the row is a value, not a toolbar. The label
// is the accessible name and the tooltip; "copied" answers in place. CopyIcon
// is ui/CopyButton's iconOnly look for this page's shared copied state.
function RevealIcon({ revealed, onClick }: { revealed: boolean; onClick: () => void }) {
  const { t } = useLocale();
  return (
    <IconButton label={revealed ? t("common.hide") : t("common.show")} aria-pressed={revealed} onClick={onClick} className="shrink-0">
      <Icon path={revealed ? ICON_PATHS.eyeOff : ICON_PATHS.eye} className="w-4 h-4" />
    </IconButton>
  );
}

function CopyIcon({ copied, onClick }: { copied: boolean; onClick: () => void }) {
  const { t } = useLocale();
  return (
    <IconButton label={copied ? t("common.copied") : t("common.copy")} onClick={onClick} className="shrink-0">
      <Icon path={copied ? ICON_PATHS.check : ICON_PATHS.copy} className={`w-4 h-4 ${copied ? "text-[var(--success)]" : ""}`} />
      <span className="sr-only" aria-live="polite">{copied ? t("common.copied") : ""}</span>
    </IconButton>
  );
}

function SecretPayloadViewer({
  payload,
  type,
  onCopy,
  copiedKeyPrefix,
  copiedKey,
}: {
  payload: string;
  type?: string;
  onCopy: (val: string, key: string) => void;
  copiedKeyPrefix: string;
  copiedKey: string | null;
}) {
  const { t } = useLocale();
  const { fields, detectedType } = parseSecretPayload(payload, type);
  const [revealedSensitives, setRevealedSensitives] = useState<Record<number, boolean>>({});

  const toggleReveal = (idx: number) => {
    setRevealedSensitives((prev) => ({ ...prev, [idx]: !prev[idx] }));
  };

  // If raw single-line secret
  if (detectedType === "raw" && fields.length === 1 && !fields[0].value.includes("\n")) {
    const val = fields[0].value;
    const currentKey = `${copiedKeyPrefix}-raw`;
    const isRevealed = revealedSensitives[0] ?? false;
    return (
      <div className="flex items-center gap-2 bg-[var(--bg-overlay)] border border-[var(--border-subtle)] rounded-[var(--radius-md)] p-2.5">
        <span className="font-mono text-xs text-[var(--text-primary)] select-all truncate flex-1 pl-1">
          {isRevealed ? val : "••••••••••••••••"}
        </span>
        <RevealIcon revealed={isRevealed} onClick={() => toggleReveal(0)} />
        <CopyIcon copied={copiedKey === currentKey} onClick={() => onCopy(val, currentKey)} />
      </div>
    );
  }

  return (
    <div className="space-y-3 mt-2">
      {fields.map((f, idx) => {
        const fieldKey = `${copiedKeyPrefix}-${idx}`;
        const isCopied = copiedKey === fieldKey;
        const isSensitive = f.isSensitive;
        const isRevealed = revealedSensitives[idx];

        return (
          <div key={idx} className="space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="text-2xs font-semibold text-[var(--text-secondary)]">
                {f.label.startsWith("share.fields.") ? t(f.label) : f.label}
              </span>
              <div className="flex items-center gap-1">
                {isSensitive && <RevealIcon revealed={!!isRevealed} onClick={() => toggleReveal(idx)} />}
                <CopyIcon copied={isCopied} onClick={() => onCopy(f.value, fieldKey)} />
              </div>
            </div>
            {f.isCode ? (
              <pre className="overflow-x-auto whitespace-pre font-mono text-xs text-[var(--text-primary)] bg-[var(--bg-overlay)] border border-[var(--border-subtle)] rounded-[var(--radius-md)] p-3">
                {isSensitive && !isRevealed ? "••••••••••••••••\n••••••••••••••••\n••••••••••••••••" : f.value}
              </pre>
            ) : (
              <div className="bg-[var(--bg-overlay)] border border-[var(--border-subtle)] rounded-[var(--radius-md)] px-3 py-2 font-mono text-xs text-[var(--text-primary)] flex items-center justify-between">
                {isSensitive && !isRevealed ? (
                  <span className="select-all truncate">••••••••••••••••</span>
                ) : f.isLink ? (
                  <a href={f.value} target="_blank" rel="noopener noreferrer" className="truncate text-[var(--accent)] hover:underline">{f.value}</a>
                ) : (
                  <span className="select-all truncate">{f.value}</span>
                )}
              </div>
            )}
          </div>
        );
      })}

      {detectedType !== "raw" && (
        <div className="flex justify-end pt-1">
          <button
            type="button"
            onClick={() => onCopy(payload, `${copiedKeyPrefix}-raw-json`)}
            className="text-2xs text-[var(--text-muted)] hover:text-[var(--text-secondary)] hover:underline cursor-pointer"
          >
            {copiedKey === `${copiedKeyPrefix}-raw-json` ? t("share.copiedRawJson") : t("share.copyRawJson")}
          </button>
        </div>
      )}
    </div>
  );
}

const SECTOR_BRANDING = {
  enabled: true,
  name: "SEAD",
  subName: "Secretaria de Administração do Piauí",
  logoUrl: "", // Path to your logo (e.g. "/sead-logo.svg")
};

function DepartmentIcon() {
  return (
    <Icon path={ICON_PATHS.building} className="w-3.5 h-3.5 text-[var(--text-secondary)]" />
  );
}

function LocaleToggle() {
  const { locale, setLocale } = useLocale();
  return (
    <div className="flex h-8 rounded-[var(--radius-md)] border border-[var(--border-default)] overflow-hidden">
      <button
        onClick={() => setLocale("en")}
        className={`px-3 text-xs font-medium transition duration-150 cursor-pointer ${
          locale === "en"
            ? "bg-[var(--accent-muted)] text-[var(--accent)]"
            : "text-[var(--text-muted)] hover:text-[var(--text-secondary)] hover:bg-[var(--bg-elevated)]"
        }`}
      >
        EN
      </button>
      <button
        onClick={() => setLocale("pt-BR")}
        className={`px-3 text-xs font-medium border-l border-[var(--border-default)] transition duration-150 cursor-pointer ${
          locale === "pt-BR"
            ? "bg-[var(--accent-muted)] text-[var(--accent)]"
            : "text-[var(--text-muted)] hover:text-[var(--text-secondary)] hover:bg-[var(--bg-elevated)]"
        }`}
      >
        PT
      </button>
    </div>
  );
}

function ThemeToggle() {
  const { theme, toggleTheme } = useTheme();
  const { t } = useLocale();
  return (
    <button
      onClick={toggleTheme}
      aria-label={t("header.toggleTheme")}
      title={theme === "dark" ? t("share.switchToLight") : t("share.switchToDark")}
      className="w-8 h-8 flex items-center justify-center rounded-[var(--radius-md)] border border-[var(--border-default)] text-[var(--text-muted)] hover:text-[var(--accent)] hover:bg-[var(--bg-elevated)] transition-colors cursor-pointer"
    >
      {theme === "dark" ? (
        <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" strokeWidth={2}>
          <path strokeLinecap="round" strokeLinejoin="round" d="M12 3v2m0 14v2M5.05 5.05l1.41 1.41M17.54 17.54l1.41 1.41M3 12h2m14 0h2M5.05 18.95l1.41-1.41M17.54 6.46l1.41-1.41" />
          <circle cx="12" cy="12" r="4" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      ) : (
        <Icon path={ICON_PATHS.moon} />
      )}
    </button>
  );
}

// Shared background: accent glow (always) + Piauí state logo. The logo wrapper
// carries `piaui-backdrop` so it can be stripped during an electoral blackout
// (descaracterização eleitoral) via a CSS rule the server layout toggles —
// see app/share/layout.tsx and the [data-descaracterizacao] rule in globals.css.
// Rendered identically by both the bundle and single-secret views.
function BackgroundDecoration() {
  const { theme } = useTheme();
  const { appColor } = useAppearance();
  return (
    <div className="fixed inset-0 overflow-hidden pointer-events-none z-0">
      <div className="absolute top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2 w-[600px] h-[600px] rounded-full opacity-30"
        style={{ background: `radial-gradient(circle, ${appColor || 'var(--accent)'}14 0%, transparent 70%)` }}
      />
      <div
        className="piaui-backdrop absolute -right-36 -bottom-36 select-none pointer-events-none transition-opacity duration-300"
        style={{
          width: "700px",
          height: "1000px",
          opacity: theme === "light" ? 0.15 : 0.10
        }}
      >
        <img src="/LOGO%20PIAU%C3%8D.svg" alt="" className="w-full h-full object-contain" />
      </div>
    </div>
  );
}

export default function SharedSecretPage(props: { params: Promise<{ token: string }> }) {
  // Next 16: route params arrive as a Promise, unwrapped with React's use().
  const { token } = use(props.params);

  const { t } = useLocale();
  const { appName, appColor, appLogo } = useAppearance();
  const [state, setState] = useState<ViewState>({ kind: "loading" });
  const [passphrase, setPassphrase] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [copied, setCopied] = useState<string | null>(null);
  const [activeTab, setActiveTab] = useState<BundleTab | null>(null);

  const attempt = useCallback(
    async (pass?: string) => {
      const next = await redeem(token, pass);
      setState(next);
    },
    [token],
  );

  useEffect(() => {
    void attempt();
  }, [attempt]);

  async function submit(pass?: string) {
    setSubmitting(true);
    await attempt(pass);
    setSubmitting(false);
  }

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (passphrase) void submit(passphrase);
  }

  async function handleCopy(value: string, key: string) {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(key);
      setTimeout(() => setCopied(null), 2000);
    } catch {
      /* clipboard unavailable — user can still select manually */
    }
  }

  // Bundles get a full-width layout (API docs need room); everything else
  // stays in the narrow centered card.
  if (state.kind === "bundle") {
    const b = state.payload;
    // One tab per non-empty category; effectiveTab falls back to the first
    // available so the view is never blank before the user clicks.
    const tabs: { key: BundleTab; label: string; count: number }[] = [];
    if (b.secrets.length) tabs.push({ key: "secrets", label: t("share.secrets"), count: b.secrets.length });
    if (b.api_docs.length) tabs.push({ key: "api", label: t("share.apis"), count: b.api_docs.length });
    if (b.wiki.length) tabs.push({ key: "wiki", label: t("share.wiki"), count: b.wiki.length });
    // ?? []: a server older than this page sends no backlogs.
    const backlogs = b.backlogs ?? [];
    if (backlogs.length) tabs.push({ key: "backlog", label: t("share.backlog.tab"), count: backlogs.reduce((n, x) => n + x.issues.length, 0) });
    // ?? []: a server older than this page sends no topologies.
    const topologies = b.topologies ?? [];
    if (topologies.length) tabs.push({ key: "topology", label: t("share.topology.tab"), count: topologies.length });
    if (b.usage?.length) tabs.push({ key: "usage", label: t("share.usage"), count: b.usage.length });
    if (b.files.length || b.accepts_uploads) tabs.push({ key: "files", label: t("share.files.tab"), count: b.files.length });
    const effectiveTab: BundleTab | null =
      activeTab && tabs.some((x) => x.key === activeTab) ? activeTab : tabs[0]?.key ?? null;
    return (
      <main className="min-h-screen p-6 relative overflow-hidden bg-grid" style={{ background: "var(--bg-base)" }}>
        {/* Background decoration */}
        <BackgroundDecoration />

        <div className="max-w-5xl mx-auto space-y-5 relative z-10">
          {/* Top branding bar */}
          <div className="flex items-center justify-between pb-4 border-b border-[var(--border-subtle)] animate-fade-in">
            <div className="flex items-center flex-wrap gap-2">
              {/* Product branding */}
              <div className="flex items-center gap-2">
                <div className="w-7 h-7 rounded-[var(--radius-sm)] flex items-center justify-center overflow-hidden shrink-0"
                  style={{ backgroundColor: `${appColor}15`, border: `1px solid ${appColor}40` }}>
                  {appLogo ? (
                    <img src={appLogo} alt="" className="w-full h-full object-contain p-0.5" />
                  ) : (
                    <Icon path={ICON_PATHS.prompt} className="w-3.5 h-3.5" style={{ color: appColor }} />
                  )}
                </div>
                <span className="text-sm font-bold text-[var(--text-primary)] font-display">
                  {appName}
                </span>
              </div>

              {/* Co-Branding Divider & Sector Info */}
              {SECTOR_BRANDING.enabled && (
                <>
                  <Divider vertical className="h-4 mx-1" />
                  <div className="flex items-center gap-1.5 pl-0.5">
                    <div className="w-6 h-6 rounded-[var(--radius-sm)] flex items-center justify-center overflow-hidden bg-[var(--bg-elevated)] border border-[var(--border-subtle)] shrink-0">
                      {SECTOR_BRANDING.logoUrl ? (
                        <img src={SECTOR_BRANDING.logoUrl} alt="" className="w-full h-full object-contain p-0.5" />
                      ) : (
                        <DepartmentIcon />
                      )}
                    </div>
                    <div className="flex flex-col min-w-0">
                      <span className="text-xs font-semibold text-[var(--text-primary)] truncate leading-tight">
                        {SECTOR_BRANDING.name}
                      </span>
                      {SECTOR_BRANDING.subName && (
                        <span className="text-3xs text-[var(--text-muted)] truncate leading-none mt-0.5">
                          {SECTOR_BRANDING.subName}
                        </span>
                      )}
                    </div>
                  </div>
                </>
              )}
            </div>
            <div className="flex items-center gap-2">
              <LocaleToggle />
              <ThemeToggle />
            </div>
          </div>

          <div>
            <h1 className="text-lg font-semibold text-[var(--text-primary)]">{b.title || t("share.bundleTitle")}</h1>
            <p className="text-xs text-[var(--text-muted)]">{b.description || t("share.bundleDesc")}</p>
          </div>

          {tabs.length > 0 && (
            <div className="space-y-4">
              {/* Category tabs — only shown when there's more than one to switch. */}
              {tabs.length > 1 && (
                <div className="flex gap-1 border-b border-[var(--border-subtle)]">
                  {tabs.map((tab) => (
                    <button
                      key={tab.key}
                      type="button"
                      onClick={() => setActiveTab(tab.key)}
                      className={`px-4 py-2 text-sm font-medium -mb-px border-b-2 transition-colors ${
                        effectiveTab === tab.key
                          ? "border-[var(--accent)] text-[var(--accent)]"
                          : "border-transparent text-[var(--text-muted)] hover:text-[var(--text-secondary)]"
                      }`}
                    >
                      {tab.label}
                      {tab.count > 0 && <span className="ml-1.5 text-2xs opacity-60">{tab.count}</span>}
                    </button>
                  ))}
                </div>
              )}

              {/* Usage, files and backlog have no index rail: without this the sidebar renders nothing
                  and the panel would land in its 220px column. */}
              <div className={`grid grid-cols-1 gap-5 items-start ${effectiveTab === "usage" || effectiveTab === "files" || effectiveTab === "backlog" || effectiveTab === "topology" ? "" : "lg:grid-cols-[220px_minmax(0,1fr)]"}`}>
                {/* Index rail — scoped to the active tab (with its own search). */}
                <ShareIndexSidebar
                  secrets={effectiveTab === "secrets" ? b.secrets : []}
                  apiDocs={effectiveTab === "api" ? b.api_docs : []}
                  wiki={effectiveTab === "wiki" ? b.wiki : []}
                />

                {/* Content column — only the active tab. */}
                <div className="min-w-0 space-y-5">
                  {effectiveTab === "secrets" && (
                    <div className="space-y-3">
                      {b.secrets.map((s, i) => (
                        <div key={i} id={`secret-${i}`} className="scroll-mt-6">
                          <SectionCard title={s.name} description={t("share.types." + s.type)}>
                            <SecretPayloadViewer
                              payload={s.payload}
                              type={s.type}
                              onCopy={handleCopy}
                              copiedKeyPrefix={`s-${i}`}
                              copiedKey={copied}
                            />
                            {s.key && <ShareKeyScopes info={s.key} />}
                          </SectionCard>
                        </div>
                      ))}
                    </div>
                  )}

                  {effectiveTab === "api" &&
                    b.api_docs.map((doc, i) => (
                      <div key={i} id={`api-${i}`} className="scroll-mt-6">
                        <SectionCard title={doc.name} body="flush">
                          <ApiReference content={doc.spec} showSidebar={false} hideTestRequest />
                        </SectionCard>
                      </div>
                    ))}

                  {effectiveTab === "usage" && (
                    <div className="space-y-5">
                      {b.usage?.map((u, i) => (
                        <SectionCard key={i} title={u.secret} description={`${u.api_name} · ${t("share.usageWindow")}`}>
                          <RequestsPanel data={u} groupBy="route" />
                        </SectionCard>
                      ))}
                    </div>
                  )}

                  {effectiveTab === "wiki" && (
                    <div className="space-y-5">
                      {b.wiki.map((item, i) => (
                        <ShareWikiSection key={i} item={item} index={i} />
                      ))}
                    </div>
                  )}

                  {effectiveTab === "backlog" && (
                    <div className="space-y-5">
                      {backlogs.map((backlog, i) => <ShareBacklog key={i} backlog={backlog} />)}
                    </div>
                  )}

                  {effectiveTab === "topology" && (
                    <div className="space-y-5">
                      <p className="text-sm text-[var(--text-muted)]">{t("share.topology.asOfNow")}</p>
                      {topologies.map((topology) => <ShareTopology key={topology.project_id} topology={topology} />)}
                    </div>
                  )}

                  {effectiveTab === "files" && <ShareGuestFiles token={token} passphrase={passphrase} bundle={b} />}
                </div>
              </div>
            </div>
          )}

          {tabs.length === 0 && <StatusAlert variant="warning">{t("share.noContent")}</StatusAlert>}

          {/* Security note: a footnote in the page's own text colours, not a banner. */}
          <p className="flex items-start gap-2 border-t border-[var(--border-subtle)] pt-3 text-xs text-[var(--text-muted)]">
            <Icon path={ICON_PATHS.lock} className="w-3.5 h-3.5 shrink-0 mt-0.5" />
            <span>
              <span className="font-medium text-[var(--text-secondary)]">{t("share.securityNotice")}</span>{" "}
              {t("share.securityNoticeDesc")}
            </span>
          </p>
        </div>
      </main>
    );
  }

  return (
    <main className="min-h-screen flex items-center justify-center p-6 relative overflow-hidden bg-grid" style={{ background: "var(--bg-base)" }}>
      {/* Background decoration */}
      <BackgroundDecoration />

      <div className="w-full max-w-md relative z-10">
        {/* Branding & Theme Toggle */}
        <div className="flex items-center justify-between mb-6 animate-fade-in">
          <div className="flex items-center flex-wrap gap-2">
            {/* Product branding */}
            <div className="flex items-center gap-2">
              <div className="w-8 h-8 rounded-[var(--radius-sm)] flex items-center justify-center overflow-hidden shrink-0"
                style={{ backgroundColor: `${appColor}15`, border: `1px solid ${appColor}40` }}>
                {appLogo ? (
                  <img src={appLogo} alt="" className="w-full h-full object-contain p-0.5" />
                ) : (
                  <Icon path={ICON_PATHS.prompt} style={{ color: appColor }} />
                )}
              </div>
              <span className="text-base font-bold text-[var(--text-primary)] tracking-wide font-display">
                {appName}
              </span>
            </div>

            {/* Co-Branding Divider & Sector Info */}
            {SECTOR_BRANDING.enabled && (
              <>
                <Divider vertical className="h-5 mx-1" />
                <div className="flex items-center gap-1.5 pl-0.5">
                  <div className="w-6 h-6 rounded-[var(--radius-sm)] flex items-center justify-center overflow-hidden bg-[var(--bg-elevated)] border border-[var(--border-subtle)] shrink-0">
                    {SECTOR_BRANDING.logoUrl ? (
                      <img src={SECTOR_BRANDING.logoUrl} alt="" className="w-full h-full object-contain p-0.5" />
                    ) : (
                      <DepartmentIcon />
                    )}
                  </div>
                  <div className="flex flex-col min-w-0">
                    <span className="text-xs font-semibold text-[var(--text-primary)] truncate leading-tight">
                      {SECTOR_BRANDING.name}
                    </span>
                    {SECTOR_BRANDING.subName && (
                      <span className="text-3xs text-[var(--text-muted)] truncate leading-none mt-0.5">
                        {SECTOR_BRANDING.subName}
                      </span>
                    )}
                  </div>
                </div>
              </>
            )}
          </div>
          <div className="flex items-center gap-2">
            <LocaleToggle />
            <ThemeToggle />
          </div>
        </div>

        <Card>
          <h1 className="text-base font-semibold text-[var(--text-primary)] mb-1">{t("share.secretTitle")}</h1>
          <p className="text-xs text-[var(--text-muted)] mb-5">
            {t("share.secretDesc")}
          </p>

          {state.kind === "loading" && <p className="text-sm text-[var(--text-muted)]">{t("common.loading")}</p>}

          {state.kind === "needsPassphrase" && (
            <form onSubmit={handleSubmit} className="space-y-3">
              <p className="text-sm text-[var(--text-secondary)]">
                {t("share.protected")}
              </p>
              <Input
                type="password"
                autoFocus
                value={passphrase}
                onChange={(e) => setPassphrase(e.target.value)}
                placeholder={t("share.passphrase")}
                autoComplete="off"
                error={state.incorrect ? t("share.incorrectPassphrase") : undefined}
              />
              <Button type="submit" loading={submitting} disabled={!passphrase} className="w-full">
                {t("share.unlock")}
              </Button>
            </form>
          )}

          {state.kind === "gone" && <StatusAlert variant="warning">{t("share.expired")}</StatusAlert>}

          {state.kind === "locked" && (
            <div className="space-y-3">
              <StatusAlert variant="warning">
                {state.minutes > 0 ? t("share.tooMany", { minutes: String(state.minutes) }) : t("share.tooManyLater")}
              </StatusAlert>
              <Button variant="secondary" loading={submitting} className="w-full" onClick={() => submit(passphrase || undefined)}>
                {t("share.tryAgain")}
              </Button>
            </div>
          )}

          {state.kind === "error" && (
            <StatusAlert variant="error">
              {state.message.startsWith("share.requestFailed:")
                ? t("share.requestFailed", { status: state.message.split(":")[1] })
                : state.message.startsWith("share.")
                ? t(state.message)
                : state.message}
            </StatusAlert>
          )}
        </Card>
      </div>
    </main>
  );
}
