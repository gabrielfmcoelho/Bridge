"use client";

import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Modal from "@/components/ui/Modal";
import Button from "@/components/ui/Button";
import Input from "@/components/ui/Input";
import FormError from "@/components/ui/FormError";
import { shareBundlesAPI, secretsAPI, outlineAPI, type OutlineDocumentNode } from "@/lib/api";
import { useLocale } from "@/contexts/LocaleContext";
import type { ApiCatalog, ShareItemInput } from "@/lib/types";
import { itemInput } from "@/lib/shareBundles";
import RecipientField, { EMPTY_RECIPIENT, recipientPayload } from "@/components/share/RecipientField";
import { ShareLinkCreated, type SendTarget } from "@/components/share/ShareSendModal";

type Mode = "all" | "tags" | "operations";

// WikiPickerNodes recursively renders an Outline collection's document tree with
// a checkbox per document, so individual pages can be attached to the bundle.
export function WikiPickerNodes({
  nodes,
  selected,
  onToggle,
}: {
  nodes: OutlineDocumentNode[];
  selected: Set<string>;
  onToggle: (id: string) => void;
}) {
  return (
    <ul className="space-y-0.5">
      {nodes.map((n) => (
        <li key={n.id}>
          <label className="flex items-center gap-2 text-xs text-[var(--text-secondary)]">
            <input type="checkbox" checked={selected.has(n.id)} onChange={() => onToggle(n.id)} />
            {n.emoji ? `${n.emoji} ` : ""}
            <span className="truncate">{n.title}</span>
          </label>
          {n.children && n.children.length > 0 && (
            <div className="pl-4 border-l border-[var(--border-subtle)] ml-1.5">
              <WikiPickerNodes nodes={n.children} selected={selected} onToggle={onToggle} />
            </div>
          )}
        </li>
      ))}
    </ul>
  );
}

// AccessLogPanel lazily loads (only when expanded) and renders a bundle's
// access log: guest openings (time / IP / browser, with a lock when a
// passphrase gated them — network metadata only, the links are anonymous),
// admin reveals of the link (who) and email sends (who, to where). Also used
// by the /shares page.
export function AccessLogPanel({ bundleId }: { bundleId: number }) {
  const { t } = useLocale();
  const { data: entries = [], isLoading } = useQuery({
    queryKey: ["share-bundle-access-log", bundleId],
    queryFn: () => shareBundlesAPI.accessLog(bundleId),
  });

  return (
    <div className="mt-1.5 border-t border-[var(--border-subtle)] pt-1.5">
      {isLoading ? (
        <p className="text-2xs text-[var(--text-muted)]">{t("common.loading")}</p>
      ) : entries.length === 0 ? (
        <p className="text-2xs text-[var(--text-muted)]">{t("atlas.apis.accessLogEmpty")}</p>
      ) : (
        <ul className="space-y-1 max-h-32 overflow-y-auto">
          {entries.map((e, i) => e.action === "reveal" ? (
            <li key={i} className="flex items-center gap-2 text-2xs text-[var(--warning)]">
              <span className="text-[var(--text-faint)] shrink-0">
                {new Date(e.accessed_at).toLocaleString()}
              </span>
              <span>{t("shares.revealedBy", { name: e.actor_name || "—" })}</span>
            </li>
          ) : e.action === "send" ? (
            <li key={i} className="flex items-center gap-2 text-2xs text-[var(--info)]">
              <span className="text-[var(--text-faint)] shrink-0">
                {new Date(e.accessed_at).toLocaleString()}
              </span>
              <span>{t("shares.send.loggedBy", { name: e.actor_name || "—", to: e.sent_to || "—" })}</span>
            </li>
          ) : e.action && e.action !== "redeem" ? (
            // denied (detail: why) and the file events (detail: the file); a guest's carry
            // its address, staff's their name (none: the retention sweep).
            <li key={i} className={`flex items-center gap-2 text-2xs ${e.action === "denied" ? "text-[var(--danger)]" : "text-[var(--text-secondary)]"}`}>
              <span className="text-[var(--text-faint)] shrink-0">
                {new Date(e.accessed_at).toLocaleString()}
              </span>
              <span>
                {t(`shares.log.${e.action}`, {
                  name: e.actor_name || t("shares.log.retention"),
                  detail: e.action === "denied"
                    ? t(`shares.log.reason.${e.detail}`)
                    // submission_status logs "<file>: <status>": the status gets its label.
                    : (e.detail || "—").replace(/: (received|downloaded|processed|rejected)$/, (_, s) => `: ${t(`shares.files.status.${s}`)}`),
                })}
              </span>
              {e.remote_ip && <span className="font-mono shrink-0 text-[var(--text-muted)]">{e.remote_ip}</span>}
            </li>
          ) : (
            <li key={i} className="flex items-center gap-2 text-2xs text-[var(--text-secondary)]">
              <span className="text-[var(--text-faint)] shrink-0">
                {new Date(e.accessed_at).toLocaleString()}
              </span>
              <span className="font-mono shrink-0">{e.remote_ip || "—"}</span>
              <span className="truncate text-[var(--text-muted)]" title={e.user_agent}>
                {e.user_agent || "—"}
              </span>
              {e.used_passphrase && (
                <span title={t("atlas.apis.accessLogPassphrase")} className="shrink-0">🔒</span>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export default function ShareBundleModal({
  open,
  onClose,
  api,
}: {
  open: boolean;
  onClose: () => void;
  api: ApiCatalog;
}) {
  const { t } = useLocale();
  const qc = useQueryClient();
  const [mode, setMode] = useState<Mode>("all");
  // Per-link renew duration (seconds) keyed by bundle id; default 24h.
  const [renewChoice, setRenewChoice] = useState<Record<number, number>>({});
  // Which existing link's access-log panel is expanded (bundle id, or null).
  const [openLog, setOpenLog] = useState<number | null>(null);
  const [selTags, setSelTags] = useState<Set<string>>(new Set());
  const [selOps, setSelOps] = useState<Set<string>>(new Set());
  const [selSecrets, setSelSecrets] = useState<Set<number>>(new Set());
  // Attachable Outline content (keyed by string UUID): whole collections and/or
  // individual documents.
  const [selWikiCols, setSelWikiCols] = useState<Set<string>>(new Set());
  const [selWikiDocs, setSelWikiDocs] = useState<Set<string>>(new Set());
  // Editable nickname + free-text note (nickname defaults to the API name).
  const [title, setTitle] = useState(api.name);
  const [description, setDescription] = useState("");
  const [ttlHours, setTtlHours] = useState("24");
  const [passphrase, setPassphrase] = useState("");
  // Optional: paste a token from a lost /share URL to rebuild that exact link.
  const [reuseToken, setReuseToken] = useState("");
  const [neverExpiry, setNeverExpiry] = useState(false);
  const [recipient, setRecipient] = useState(EMPTY_RECIPIENT);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [result, setResult] = useState<string | null>(null);
  // What the "send by email" step needs; null for a link the server gave no id for.
  const [created, setCreated] = useState<SendTarget | null>(null);
  // When set, the top form is editing an existing link's items in place (same
  // URL) rather than creating a new one; `notice` shows a transient confirmation.
  const [editingId, setEditingId] = useState<number | null>(null);
  // What the edited link carries that this picker doesn't show (other APIs, files,
  // a project's backlog): resent as it is, or saving would take it off the link.
  const [keptItems, setKeptItems] = useState<ShareItemInput[]>([]);
  const [notice, setNotice] = useState<string | null>(null);

  const ops = useMemo(() => api.operations || [], [api.operations]);
  const tags = useMemo(() => {
    const s = new Set<string>();
    for (const op of ops) for (const tag of op.tags || []) s.add(tag);
    return Array.from(s).sort();
  }, [ops]);

  // Secrets of the projects and services this API is linked to (standalone
  // secrets for an unlinked API) are the attachable set — both personal
  // (owner-only) and shared, since shared secrets are externally shareable by
  // anyone who can reveal them. The backend re-checks access.
  const { data: allSecrets = [] } = useQuery({
    queryKey: ["secrets", "shareable"],
    queryFn: () => secretsAPI.list(),
    enabled: open,
  });
  const secrets = useMemo(() => {
    const projects = api.project_ids ?? [];
    const services = api.service_ids ?? [];
    const unlinked = projects.length + services.length === 0;
    return allSecrets.filter((s) =>
      s.parent_id != null && ((s.scope === "projeto" && projects.includes(s.parent_id)) || (s.scope === "service" && services.includes(s.parent_id)))
        || (unlinked && s.scope === "avulso"));
  }, [allSecrets, api.project_ids, api.service_ids]);

  // Outline collections (+ their document trees) available to attach. Soft-fails
  // when the integration is off/unconfigured — the section just stays empty.
  const { data: wikiTree } = useQuery({
    queryKey: ["wiki-tree", "share-picker"],
    queryFn: outlineAPI.commonWikiTree,
    enabled: open,
    retry: false,
  });
  const wikiSections = wikiTree?.sections ?? [];

  // Links already emitted for THIS API (server-side filtered; matches
  // multi-item bundles that include this api_doc too).
  const linksKey = ["share-bundles", "api", api.id] as const;
  const { data: existingLinks = [] } = useQuery({
    queryKey: linksKey,
    queryFn: () => shareBundlesAPI.listForItem("api_doc", api.id),
    enabled: open,
  });
  const renew = useMutation({
    mutationFn: ({ id, ttl }: { id: number; ttl: number }) =>
      shareBundlesAPI.renew(id, { ttl_seconds: ttl }),
    onSuccess: () => qc.invalidateQueries({ queryKey: linksKey }),
  });
  const revoke = useMutation({
    mutationFn: (id: number) => shareBundlesAPI.revoke(id),
    onSuccess: () => qc.invalidateQueries({ queryKey: linksKey }),
  });

  function toggle<T>(set: Set<T>, val: T): Set<T> {
    const next = new Set(set);
    if (next.has(val)) next.delete(val);
    else next.add(val);
    return next;
  }

  function reset() {
    setMode("all");
    setSelTags(new Set());
    setSelOps(new Set());
    setSelSecrets(new Set());
    setSelWikiCols(new Set());
    setSelWikiDocs(new Set());
    setTitle(api.name);
    setDescription("");
    setTtlHours("24");
    setPassphrase("");
    setReuseToken("");
    setNeverExpiry(false);
    setRecipient(EMPTY_RECIPIENT);
    setError(null);
    setSubmitting(false);
    setResult(null);
    setCreated(null);
    setOpenLog(null);
    setEditingId(null);
    setNotice(null);
  }

  function close() {
    reset();
    onClose();
  }

  // Load an existing link's items into the top picker and switch to edit mode,
  // so saving replaces that link's items in place (same URL).
  function beginEdit(link: (typeof existingLinks)[number]) {
    setResult(null);
    setError(null);
    setNotice(null);
    const cols = new Set<string>();
    const docs = new Set<string>();
    const secretIds = new Set<number>();
    let nextMode: Mode = "all";
    const nextTags = new Set<string>();
    const nextOps = new Set<string>();
    for (const it of link.items) {
      if (it.type === "secret") secretIds.add(it.ref_id);
      else if (it.type === "wiki_collection" && it.ref_key) cols.add(it.ref_key);
      else if (it.type === "wiki_doc" && it.ref_key) docs.add(it.ref_key);
      else if (it.type === "api_doc" && it.selector) {
        try {
          const sel = JSON.parse(it.selector) as { mode?: Mode; tags?: string[]; op_keys?: string[] };
          if (sel.mode === "tags") {
            nextMode = "tags";
            (sel.tags ?? []).forEach((tg) => nextTags.add(tg));
          } else if (sel.mode === "operations") {
            nextMode = "operations";
            (sel.op_keys ?? []).forEach((k) => nextOps.add(k));
          }
        } catch {
          /* malformed selector — fall back to whole API */
        }
      }
    }
    setMode(nextMode);
    setSelTags(nextTags);
    setSelOps(nextOps);
    setSelSecrets(secretIds);
    setSelWikiCols(cols);
    setSelWikiDocs(docs);
    setTitle(link.title || api.name);
    setKeptItems(link.items.filter((it) => it.type === "file" || it.type === "issues" || it.type === "topology" || (it.type === "api_doc" && it.ref_id !== api.id)).map(itemInput));
    setEditingId(link.id);
  }

  function cancelEdit() {
    setEditingId(null);
    setNotice(null);
    setMode("all");
    setSelTags(new Set());
    setSelOps(new Set());
    setSelSecrets(new Set());
    setSelWikiCols(new Set());
    setSelWikiDocs(new Set());
    setTitle(api.name);
  }

  async function submit() {
    setError(null);
    if (mode === "tags" && selTags.size === 0) return setError(t("atlas.apis.selectSomething"));
    if (mode === "operations" && selOps.size === 0) return setError(t("atlas.apis.selectSomething"));

    const selector =
      mode === "all"
        ? { mode: "all" }
        : mode === "tags"
        ? { mode: "tags", tags: Array.from(selTags) }
        : { mode: "operations", op_keys: Array.from(selOps) };

    const items = [
      { type: "api_doc" as const, ref_id: api.id, selector },
      ...Array.from(selSecrets).map((id) => ({ type: "secret" as const, ref_id: id })),
      ...Array.from(selWikiCols).map((id) => ({ type: "wiki_collection" as const, ref_key: id })),
      ...Array.from(selWikiDocs).map((id) => ({ type: "wiki_doc" as const, ref_key: id })),
    ];

    // ttl_seconds: -1 signals "never expires"; otherwise hours→seconds (blank
    // falls back to the backend's 24h default).
    const ttl = Number(ttlHours);
    const ttlSeconds = neverExpiry ? -1 : ttl > 0 ? ttl * 3600 : undefined;
    setSubmitting(true);
    try {
      const bundleTitle = title.trim() || api.name;
      const bundleDescription = description.trim() || undefined;
      // Edit mode: replace the existing link's items in place (same URL). ttl/
      // passphrase/reuse don't apply — only the item set changes.
      if (editingId != null) {
        await shareBundlesAPI.updateItems(editingId, [...items, ...keptItems]);
        qc.invalidateQueries({ queryKey: linksKey });
        setNotice(t("atlas.apis.itemsUpdated"));
        setEditingId(null);
        return;
      }
      const token = reuseToken.trim();
      if (token) {
        // Restore a lost link: rebuild under the token the holder still has, so
        // the exact /share/<token> URL works again.
        const v = await shareBundlesAPI.reissue({
          token,
          title: bundleTitle,
          description: bundleDescription,
          ttl_seconds: ttlSeconds,
          passphrase: passphrase.trim() || undefined,
          ...recipientPayload(recipient),
          items,
        });
        setResult(`${window.location.origin}/share/${token}`);
        setCreated({ id: v.id, title: v.title, has_passphrase: v.has_passphrase, recipient_contact_id: recipient.contactId });
      } else {
        const res = await shareBundlesAPI.create({
          title: bundleTitle,
          description: bundleDescription,
          ttl_seconds: ttlSeconds,
          passphrase: passphrase.trim() || undefined,
          ...recipientPayload(recipient),
          items,
        });
        setResult(`${window.location.origin}${res.url}`);
        setCreated({ id: res.id, title: res.title, has_passphrase: res.has_passphrase, recipient_contact_id: recipient.contactId });
      }
      qc.invalidateQueries({ queryKey: linksKey });
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSubmitting(false);
    }
  }


  const ModeBtn = ({ m, label }: { m: Mode; label: string }) => (
    <button
      type="button"
      onClick={() => setMode(m)}
      className={`px-3 py-1.5 text-xs rounded-[var(--radius-md)] border ${
        mode === m
          ? "border-[var(--accent)] text-[var(--accent)] bg-[var(--accent)]/10"
          : "border-[var(--border-default)] text-[var(--text-secondary)] hover:bg-[var(--bg-elevated)]"
      }`}
    >
      {label}
    </button>
  );

  return (
    <Modal open={open} onClose={close} title={t("atlas.apis.shareTitle")}>
      {result ? (
        <ShareLinkCreated url={result} target={created} onClose={close} />
      ) : (
        <div className="space-y-4">
          <div>
            <label className="block text-sm mb-1.5 text-[var(--text-secondary)]">{t("atlas.apis.shareScopeLabel")}</label>
            <div className="flex gap-2">
              <ModeBtn m="all" label={t("atlas.apis.shareWhole")} />
              {tags.length > 0 && <ModeBtn m="tags" label={t("atlas.apis.shareByTags")} />}
              <ModeBtn m="operations" label={t("atlas.apis.shareByOps")} />
            </div>
          </div>

          {mode === "tags" && (
            <div className="max-h-40 overflow-y-auto space-y-1 border border-[var(--border-subtle)] rounded-[var(--radius-md)] p-2">
              {tags.map((tag) => (
                <label key={tag} className="flex items-center gap-2 text-sm text-[var(--text-secondary)]">
                  <input type="checkbox" checked={selTags.has(tag)} onChange={() => setSelTags((s) => toggle(s, tag))} />
                  {tag}
                </label>
              ))}
            </div>
          )}

          {mode === "operations" && (
            <div className="max-h-48 overflow-y-auto space-y-1 border border-[var(--border-subtle)] rounded-[var(--radius-md)] p-2">
              {ops.map((op) => (
                <label key={op.op_key} className="flex items-center gap-2 text-xs text-[var(--text-secondary)]">
                  <input type="checkbox" checked={selOps.has(op.op_key)} onChange={() => setSelOps((s) => toggle(s, op.op_key))} />
                  <span className="font-bold w-12 inline-block">{op.method}</span>
                  <span className="font-mono truncate">{op.path}</span>
                </label>
              ))}
            </div>
          )}

          <div>
            <label className="block text-sm mb-1.5 text-[var(--text-secondary)]">{t("atlas.apis.attachSecrets")}</label>
            {secrets.length === 0 ? (
              <p className="text-xs text-[var(--text-muted)]">{t("atlas.apis.noShareableSecrets")}</p>
            ) : (
              <div className="max-h-32 overflow-y-auto space-y-1 border border-[var(--border-subtle)] rounded-[var(--radius-md)] p-2">
                {secrets.map((s) => (
                  <label key={s.id} className="flex items-center gap-2 text-sm text-[var(--text-secondary)]">
                    <input type="checkbox" checked={selSecrets.has(s.id)} onChange={() => setSelSecrets((set) => toggle(set, s.id))} />
                    <span className="text-2xs px-1.5 py-0.5 rounded border border-[var(--border-default)] bg-[var(--bg-overlay)] text-[var(--text-muted)]">{s.type}</span>
                    {s.name}
                  </label>
                ))}
              </div>
            )}
          </div>

          {wikiSections.length > 0 && (
            <div>
              <label className="block text-sm mb-1.5 text-[var(--text-secondary)]">
                {t("atlas.apis.attachWiki")}
              </label>
              <div className="max-h-48 overflow-y-auto space-y-2 border border-[var(--border-subtle)] rounded-[var(--radius-md)] p-2">
                {wikiSections.map((section) => (
                  <div key={section.collection_id}>
                    <label className="flex items-center gap-2 text-xs font-semibold text-[var(--text-secondary)]">
                      <input
                        type="checkbox"
                        checked={selWikiCols.has(section.collection_id)}
                        onChange={() => setSelWikiCols((s) => toggle(s, section.collection_id))}
                      />
                      <span className="truncate">{section.collection?.name ?? section.collection_id}</span>
                      <span className="text-3xs font-normal text-[var(--text-faint)]">
                        {t("share.wikiCollection")}
                      </span>
                    </label>
                    {!selWikiCols.has(section.collection_id) && (section.nodes?.length ?? 0) > 0 && (
                      <div className="pl-4 mt-0.5">
                        <WikiPickerNodes
                          nodes={section.nodes ?? []}
                          selected={selWikiDocs}
                          onToggle={(id) => setSelWikiDocs((s) => toggle(s, id))}
                        />
                      </div>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}

          <Input
            label={t("atlas.apis.shareTitleLabel")}
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder={api.name}
          />

          {editingId == null && <RecipientField value={recipient} onChange={setRecipient} enabled={open} />}

          <div>
            <label className="block text-sm mb-1.5 text-[var(--text-secondary)]">
              {t("atlas.apis.shareDescriptionLabel")}
            </label>
            <textarea
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder={t("atlas.apis.shareDescriptionPlaceholder")}
              rows={2}
              className="w-full rounded-[var(--radius-md)] border border-[var(--border-default)] bg-[var(--bg-surface)] px-3 py-2 text-sm text-[var(--text-primary)] placeholder:text-[var(--text-faint)] focus:border-[var(--accent)] focus:outline-none resize-y"
            />
          </div>

          <div className="grid grid-cols-2 gap-3">
            <Input
              label={t("atlas.apis.ttlHours")}
              type="number"
              value={ttlHours}
              onChange={(e) => setTtlHours(e.target.value)}
              disabled={neverExpiry}
            />
            <Input label={t("atlas.apis.passphraseOptional")} type="password" value={passphrase} onChange={(e) => setPassphrase(e.target.value)} />
          </div>

          <label className="flex items-center gap-2 text-xs text-[var(--text-secondary)]">
            <input
              type="checkbox"
              checked={neverExpiry}
              onChange={(e) => setNeverExpiry(e.target.checked)}
            />
            {t("atlas.apis.neverExpires")}
          </label>
          {neverExpiry && (
            <p className="-mt-2 text-2xs text-[var(--warning)]">{t("atlas.apis.neverExpiresHint")}</p>
          )}

          <Input
            label={t("atlas.apis.reuseTokenLabel")}
            value={reuseToken}
            onChange={(e) => setReuseToken(e.target.value)}
            placeholder={t("atlas.apis.reuseTokenPlaceholder")}
            className="font-mono text-xs"
          />

          {notice && <p className="text-xs text-[var(--success)]">{notice}</p>}
          {editingId != null && (
            <p className="text-xs text-[var(--text-muted)]">{t("atlas.apis.editingNotice")}</p>
          )}

          {error && <FormError message={error} />}

          <div className="flex justify-end gap-2 pt-2">
            {editingId != null ? (
              <Button variant="ghost" type="button" onClick={cancelEdit}>
                {t("atlas.apis.cancelEdit")}
              </Button>
            ) : (
              <Button variant="ghost" type="button" onClick={close}>
                {t("common.cancel")}
              </Button>
            )}
            <Button type="button" onClick={submit} loading={submitting}>
              {submitting
                ? t("atlas.apis.creating")
                : editingId != null
                  ? t("atlas.apis.saveChanges")
                  : reuseToken.trim()
                    ? t("atlas.apis.restoreLink")
                    : t("atlas.apis.createLink")}
            </Button>
          </div>

          {/* Links already emitted for this API — renew (same URL) or revoke. */}
          <div className="border-t border-[var(--border-subtle)] pt-3">
            <label className="block text-sm mb-1.5 text-[var(--text-secondary)]">
              {t("atlas.apis.existingLinks")}
            </label>
            {existingLinks.length === 0 ? (
              <p className="text-xs text-[var(--text-muted)]">{t("atlas.apis.noLinks")}</p>
            ) : (
              <div className="max-h-48 overflow-y-auto space-y-2">
                {existingLinks.map((link) => {
                  const archived = link.deleted_at != null;
                  const expired =
                    link.expires_at != null &&
                    new Date(link.expires_at).getTime() < Date.now();
                  const revoked = link.revoked_at != null;
                  const exhausted =
                    link.max_views != null && link.view_count >= link.max_views;
                  const dead = archived || expired || revoked || exhausted;
                  const ttl = renewChoice[link.id] ?? 86400;
                  return (
                    <div
                      key={link.id}
                      className="text-xs p-2 rounded-[var(--radius-md)] border border-[var(--border-subtle)] bg-[var(--bg-elevated)]"
                    >
                    <div className="flex items-center justify-between gap-2">
                      <div className="min-w-0 flex-1">
                        {link.title && (
                          <div className="font-medium text-[var(--text-secondary)] truncate">
                            {link.title}
                          </div>
                        )}
                        <div className="flex items-center gap-2 flex-wrap">
                          <span className="text-[var(--text-secondary)]">
                            {link.view_count}
                            {link.max_views != null ? `/${link.max_views}` : ""}{" "}
                            {t("atlas.apis.views")}
                          </span>
                          {link.has_passphrase && (
                            <span className="text-2xs text-[var(--warning)]">
                              {t("atlas.apis.withPassphrase")}
                            </span>
                          )}
                          {archived && (
                            <span className="text-2xs text-[var(--text-muted)]">
                              {t("atlas.apis.statusArchived")}
                            </span>
                          )}
                          {revoked && (
                            <span className="text-2xs text-[var(--danger)]">
                              {t("atlas.apis.statusRevoked")}
                            </span>
                          )}
                          {!archived && !revoked && expired && (
                            <span className="text-2xs text-[var(--danger)]">
                              {t("atlas.apis.statusExpired")}
                            </span>
                          )}
                          {!archived && !revoked && !expired && exhausted && (
                            <span className="text-2xs text-[var(--danger)]">
                              {t("atlas.apis.statusExhausted")}
                            </span>
                          )}
                          {!dead && (
                            <span className="text-2xs text-[var(--success)]">
                              {t("atlas.apis.statusLive")}
                            </span>
                          )}
                        </div>
                        <div className="text-2xs text-[var(--text-faint)] mt-0.5">
                          {link.expires_at
                            ? `${t("atlas.apis.expiresLabel")} ${new Date(link.expires_at).toLocaleString()}`
                            : t("atlas.apis.expiryNever")}
                        </div>
                      </div>
                      <div className="flex items-center gap-1 shrink-0">
                        {!dead && (
                          <button
                            type="button"
                            onClick={() => beginEdit(link)}
                            className={`text-2xs px-1.5 py-0.5 rounded-[var(--radius-sm)] border cursor-pointer ${
                              editingId === link.id
                                ? "border-[var(--accent)] text-[var(--accent)] bg-[var(--accent)]/10"
                                : "border-[var(--border-subtle)] text-[var(--text-secondary)] hover:bg-[var(--bg-overlay)]"
                            }`}
                          >
                            {t("atlas.apis.edit")}
                          </button>
                        )}
                        <button
                          type="button"
                          aria-expanded={openLog === link.id}
                          onClick={() =>
                            setOpenLog((cur) => (cur === link.id ? null : link.id))
                          }
                          className="text-2xs px-1.5 py-0.5 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] text-[var(--text-secondary)] hover:bg-[var(--bg-overlay)] cursor-pointer"
                        >
                          {openLog === link.id
                            ? t("atlas.apis.accessLogHide")
                            : t("atlas.apis.accessLog")}
                        </button>
                        <select
                          aria-label={t("atlas.apis.renewExtend")}
                          value={ttl}
                          onChange={(e) =>
                            setRenewChoice((m) => ({ ...m, [link.id]: Number(e.target.value) }))
                          }
                          className="text-2xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-[var(--radius-sm)] px-1 py-0.5 text-[var(--text-secondary)]"
                        >
                          <option value={3600}>1h</option>
                          <option value={86400}>24h</option>
                          <option value={604800}>7d</option>
                        </select>
                        <Button
                          size="sm"
                          variant="secondary"
                          type="button"
                          onClick={() => renew.mutate({ id: link.id, ttl })}
                          disabled={renew.isPending}
                        >
                          {renew.isPending ? t("atlas.apis.renewing") : t("atlas.apis.renew")}
                        </Button>
                        {!dead && (
                          <Button
                            size="sm"
                            variant="danger"
                            type="button"
                            onClick={() => revoke.mutate(link.id)}
                            disabled={revoke.isPending}
                          >
                            {t("atlas.apis.revoke")}
                          </Button>
                        )}
                      </div>
                    </div>
                    {openLog === link.id && <AccessLogPanel bundleId={link.id} />}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </Modal>
  );
}
