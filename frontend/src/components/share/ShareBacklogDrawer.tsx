"use client";

import { useState } from "react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { shareBundlesAPI } from "@/lib/api";
import { bundleStatus, itemInput, parseIssuesFilter, recipientText } from "@/lib/shareBundles";
import type { IssueStatus, ShareItemInput } from "@/lib/types";
import { useLocale } from "@/contexts/LocaleContext";
import { useFlag } from "@/contexts/FlagContext";
import Drawer from "@/components/ui/Drawer";
import Input from "@/components/ui/Input";
import NativeSelect from "@/components/ui/NativeSelect";
import RadioGroup from "@/components/ui/RadioGroup";
import Checkbox from "@/components/ui/Checkbox";
import CheckboxList from "@/components/ui/CheckboxList";
import FormError from "@/components/ui/FormError";
import FormFooter from "@/components/ui/FormFooter";
import SectionHeading from "@/components/ui/SectionHeading";
import StatusAlert from "@/components/ui/StatusAlert";
import RecipientField, { EMPTY_RECIPIENT, recipientPayload, type Recipient } from "@/components/share/RecipientField";
import { ShareLinkCreated, shareOrigin, type SendTarget } from "@/components/share/ShareSendModal";
import ShareBacklog from "@/components/share/ShareBacklog";
import { STATUSES, getStatusLabels } from "@/components/issues/issueStatus";

const VALIDITY_DAYS = [7, 30, 60, 90];

/**
 * "Compartilhar backlog": puts a project's board on a share link — a new one,
 * or one the caller already has (same URL, its other items kept). The preview
 * is the server's own read of what a guest gets with the filter on screen, and
 * nothing is created before it has loaded. Taking a backlog off a link is the
 * edit drawer's job (/shares).
 */
export default function ShareBacklogDrawer({ projectId, projectName, onClose }: { projectId: number; projectName: string; onClose: () => void }) {
  const { t } = useLocale();
  const flag = useFlag();
  const qc = useQueryClient();
  const statusLabel = getStatusLabels(t);
  const defaultTitle = t("shares.backlog.defaultTitle", { name: projectName });

  const [mode, setMode] = useState<"new" | "existing">("new");
  const [linkId, setLinkId] = useState("");
  const [recipient, setRecipient] = useState<Recipient>(EMPTY_RECIPIENT);
  const [title, setTitle] = useState(defaultTitle);
  const [days, setDays] = useState("30");
  const [passphrase, setPassphrase] = useState("");
  // Every column but done, no names: the server's defaults, spelled out.
  const [statuses, setStatuses] = useState<IssueStatus[]>(() => parseIssuesFilter().statuses);
  const [assignees, setAssignees] = useState(false);
  const [error, setError] = useState("");
  const [created, setCreated] = useState<{ url: string; target: SendTarget } | null>(null);

  // The caller's links that still open (an admin's list holds everyone's); the /shares query.
  const { data: bundles = [] } = useQuery({ queryKey: ["share-bundles", "all"], queryFn: shareBundlesAPI.list });
  const links = bundles.filter((b) => bundleStatus(b) === "live");
  const link = mode === "existing" ? links.find((b) => String(b.id) === linkId) : undefined;
  // This project's backlog, when the chosen link already carries it.
  const current = link?.items.find((it) => it.type === "issues" && it.ref_id === projectId);

  function pickLink(id: string) {
    setLinkId(id);
    // A link that already shows this board starts from the filter it has; any
    // other from the defaults, so one link's wider filter never rides to the next.
    const has = links.find((b) => String(b.id) === id)?.items.find((it) => it.type === "issues" && it.ref_id === projectId);
    const f = parseIssuesFilter(has?.selector);
    setStatuses(f.statuses);
    setAssignees(f.assignees);
  }

  const preview = useQuery({
    queryKey: ["share-backlog-preview", projectId, statuses, assignees],
    queryFn: () => shareBundlesAPI.previewBacklog(projectId, { statuses, assignees }),
    // No column ticked would read as "every column but done" on the server.
    enabled: statuses.length > 0,
    placeholderData: keepPreviousData,
    // Never a cached board: each opening reads it again.
    gcTime: 0,
  });
  const previewed = statuses.length > 0 && preview.isSuccess && !preview.isPlaceholderData;

  const share = useMutation({
    mutationFn: async () => {
      const item: ShareItemInput = { type: "issues", ref_id: projectId, issues: { statuses, assignees } };
      if (!link) {
        return shareBundlesAPI.create({
          title: title.trim() || defaultTitle,
          ttl_seconds: Number(days) * 86400,
          passphrase: passphrase.trim() || undefined,
          ...recipientPayload(recipient),
          items: [item],
        });
      }
      // The whole set is replaced: every other item goes back as it is, this
      // project's backlog takes the new filter where it was, or joins at the end.
      const items = link.items.map((it) => (it === current ? item : itemInput(it)));
      await shareBundlesAPI.updateItems(link.id, current ? items : [...items, item]);
      return null;
    },
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: ["share-bundles"] });
      if (res) {
        setCreated({
          url: shareOrigin() + res.url,
          target: { id: res.id, title: res.title, has_passphrase: res.has_passphrase, recipient_contact_id: recipient.contactId },
        });
        return;
      }
      flag({ appearance: "success", title: t("shares.backlog.added"), description: link?.title || undefined });
      onClose();
    },
    onError: (e) => setError(e.message),
  });

  function submit() {
    if (statuses.length === 0) return setError(t("shares.backlog.needColumn"));
    if (mode === "existing" && !link) return setError(t("shares.backlog.needLink"));
    if (preview.isError) return setError(preview.error.message);
    if (!previewed) return setError(t("shares.backlog.needPreview"));
    setError("");
    share.mutate();
  }

  return (
    <Drawer
      open
      onClose={onClose}
      title={t("shares.backlog.share")}
      footer={created ? undefined : (
        <FormFooter
          onCancel={onClose}
          submitLabel={t(mode === "existing" ? "shares.backlog.addToLink" : "atlas.apis.createLink")}
          onSubmit={submit}
          loading={share.isPending}
        />
      )}
    >
      {created ? (
        <ShareLinkCreated url={created.url} target={created.target} onClose={onClose} />
      ) : (
        <div className="space-y-5">
          {links.length > 0 && (
            <RadioGroup
              label={t("shares.backlog.where")}
              name="share-backlog-mode"
              value={mode}
              onChange={(v) => setMode(v as "new" | "existing")}
              options={[
                { value: "new", label: t("shares.backlog.modeNew") },
                { value: "existing", label: t("shares.backlog.modeExisting") },
              ]}
            />
          )}

          {mode === "existing" ? (
            <NativeSelect
              label={t("shares.link")}
              hint={t(current ? "shares.backlog.replaces" : "shares.backlog.existingHint")}
              value={linkId}
              onChange={(e) => pickLink(e.target.value)}
            >
              <option value="">{t("shares.backlog.pickLink")}</option>
              {links.map((b) => (
                <option key={b.id} value={b.id}>{[b.title || `#${b.id}`, recipientText(b)].filter(Boolean).join(" · ")}</option>
              ))}
            </NativeSelect>
          ) : (
            <div className="space-y-4">
              <RecipientField value={recipient} onChange={setRecipient} />
              <Input label={t("shares.col.title")} hint={t("shares.delivery.titleHint")} value={title} onChange={(e) => setTitle(e.target.value)} />
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <NativeSelect label={t("shares.edit.validity")} value={days} onChange={(e) => setDays(e.target.value)}>
                  {VALIDITY_DAYS.map((d) => <option key={d} value={d}>{t("shares.edit.expiryDays", { n: String(d) })}</option>)}
                </NativeSelect>
                <Input
                  type="password"
                  autoComplete="new-password"
                  label={t("atlas.apis.passphraseOptional")}
                  value={passphrase}
                  onChange={(e) => setPassphrase(e.target.value)}
                />
              </div>
            </div>
          )}

          <div className="space-y-3">
            {/* CheckboxList keys by number: a column's place on the board stands in for it. */}
            <CheckboxList
              label={t("shares.backlog.columns")}
              items={STATUSES.map((s, i) => ({ id: i, name: statusLabel[s] }))}
              selected={statuses.map((s) => STATUSES.indexOf(s))}
              onChange={(picked) => setStatuses(STATUSES.filter((_, i) => picked.includes(i)))}
            />
            <div>
              <Checkbox label={t("shares.backlog.showAssignees")} checked={assignees} onChange={setAssignees} />
              <p className="mt-1 text-xs text-[var(--text-muted)]">{t("shares.backlog.showAssigneesHint")}</p>
            </div>
          </div>

          <section>
            <SectionHeading as="h3" variant="rule" hint={t("shares.backlog.previewRules")}>{t("shares.backlog.preview")}</SectionHeading>
            <div className="space-y-3">
              <StatusAlert variant="warning">{t("shares.backlog.previewWarning")}</StatusAlert>
              {statuses.length === 0 ? (
                <p className="text-sm text-[var(--text-muted)]">{t("shares.backlog.needColumn")}</p>
              ) : preview.isError ? (
                <StatusAlert variant="error">{preview.error.message}</StatusAlert>
              ) : !preview.data ? (
                <p className="text-sm text-[var(--text-muted)]">{t("common.loading")}</p>
              ) : (
                <div className={`space-y-3 transition-opacity duration-150 ${preview.isPlaceholderData ? "opacity-60" : ""}`}>
                  {preview.data.issues.length === 0 && <StatusAlert variant="info">{t("shares.backlog.previewEmpty")}</StatusAlert>}
                  <ShareBacklog backlog={preview.data} />
                </div>
              )}
            </div>
          </section>

          <FormError message={error} />
        </div>
      )}
    </Drawer>
  );
}
