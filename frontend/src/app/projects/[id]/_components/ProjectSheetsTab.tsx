"use client";

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ApiError, shareBundlesAPI, shareFilesAPI } from "@/lib/api";
import { bundleStatus, deliveryState, fileSize, lastActivity, recipientText, type DeliveryState } from "@/lib/shareBundles";
import type { ShareBundleView, ShareFile } from "@/lib/types";
import { useLocale } from "@/contexts/LocaleContext";
import { useAuth } from "@/contexts/AuthContext";
import { useConfirm } from "@/contexts/ConfirmContext";
import { useFlag } from "@/contexts/FlagContext";
import SectionCard from "@/components/ui/SectionCard";
import { ListRow, RowList, RowText } from "@/components/ui/RowList";
import IconButton from "@/components/ui/IconButton";
import Icon from "@/components/ui/Icon";
import Lozenge, { type LozengeAppearance } from "@/components/ui/Lozenge";
import RowActions from "@/components/ui/RowActions";
import DropZone from "@/components/ui/DropZone";
import Drawer from "@/components/ui/Drawer";
import Input from "@/components/ui/Input";
import NativeSelect from "@/components/ui/NativeSelect";
import CheckboxList from "@/components/ui/CheckboxList";
import FormError from "@/components/ui/FormError";
import FormFooter from "@/components/ui/FormFooter";
import StatusAlert from "@/components/ui/StatusAlert";
import RecipientField, { EMPTY_RECIPIENT, recipientPayload, type Recipient } from "@/components/share/RecipientField";
import ShareSendModal, { ShareLinkCreated, shareOrigin, type SendTarget } from "@/components/share/ShareSendModal";
import SubmissionsPanel from "@/components/share/SubmissionsPanel";
import { useShareLinkActions } from "@/components/share/useShareLinkActions";
import { AccessLogPanel } from "@/components/atlas/apis/ShareBundleModal";
import { ICON_PATHS } from "@/lib/icon-paths";

/** The project's links, whoever created them. 404: the caller is not on its responsible side. */
export const projectSharesQuery = (projectId: number) => ({
  // Under "share-bundles": every edit, renewal and revocation of a link refreshes it.
  queryKey: ["share-bundles", "project", projectId],
  queryFn: () => shareBundlesAPI.listForProject(projectId),
  retry: false,
});

const STATE_TONE: Record<DeliveryState, LozengeAppearance> = {
  sent: "default",
  opened: "inprogress",
  received: "success",
  expired: "moved",
  revoked: "removed",
};

// The API's caps (internal/vault/share_files.go).
const MAX_TEMPLATE_BYTES = 20 << 20;
const MAX_UPLOAD_FILES = 50;
const MAX_UPLOAD_MB = 20;
const VALIDITY_DAYS = [7, 30, 60, 90];

/**
 * The Planilhas tab: the project's template workbooks and one share link per
 * órgão, which downloads the templates and sends the filled ones back. Only
 * for editors on the project's responsible side (the API answers 404 to the rest).
 */
export default function ProjectSheetsTab({ projectId, projectName }: { projectId: number; projectName: string }) {
  const { t, formatDate, formatDateTime } = useLocale();
  const { user } = useAuth();
  const confirm = useConfirm();
  const flag = useFlag();
  const qc = useQueryClient();
  const { renew, confirmRevoke } = useShareLinkActions();

  const filesKey = ["share-files", projectId];
  const { data: templates = [], error: filesError } = useQuery({ queryKey: filesKey, queryFn: () => shareFilesAPI.list(projectId) });
  const { data: links = [], error: linksError } = useQuery(projectSharesQuery(projectId));
  const [open, setOpen] = useState<number | null>(null);
  const [creating, setCreating] = useState(false);
  const [sending, setSending] = useState<ShareBundleView | null>(null);

  const failure = (e: unknown) => (e instanceof ApiError && e.status === 503 ? t("shares.files.noStorage") : (e as Error).message);

  const upload = useMutation({
    // One at a time: the first refusal stops the rest and names its file.
    mutationFn: async (picked: File[]) => {
      for (const f of picked) {
        if (f.size > MAX_TEMPLATE_BYTES) throw new Error(t("shares.files.templateTooLarge", { name: f.name }));
        await shareFilesAPI.upload(f, projectId);
      }
    },
    onSuccess: () => flag({ appearance: "success", title: t("shares.files.templateAdded") }),
    onError: (e) => flag({ appearance: "error", title: t("shares.files.templateAdd"), description: failure(e) }),
    onSettled: () => qc.invalidateQueries({ queryKey: filesKey }),
  });
  const remove = useMutation({
    mutationFn: (id: number) => shareFilesAPI.delete(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: filesKey });
      qc.invalidateQueries({ queryKey: ["share-bundles"] }); // the file drops out of its links
      flag({ appearance: "success", title: t("shares.files.templateDeleted") });
    },
    onError: (e) => flag({ appearance: "error", title: t("common.delete"), description: failure(e) }),
  });
  async function confirmRemove(f: ShareFile) {
    if (await confirm({ title: t("confirm.deleteTitle", { name: `"${f.filename}"` }), message: t("shares.files.templateDeleteMessage"), danger: true, confirmLabel: t("common.delete") })) remove.mutate(f.id);
  }
  const download = (f: ShareFile) =>
    shareFilesAPI.download(f).catch((e) => flag({ appearance: "error", title: t("shares.files.download"), description: failure(e) }));

  return (
    <div className="space-y-5">
      <SectionCard as="h3" title={t("shares.files.templates")} description={t("shares.files.templatesDesc")} count={templates.length} body="flush">
        {filesError && <div className="px-5 pt-4"><StatusAlert variant="error">{(filesError as Error).message}</StatusAlert></div>}
        <RowList>
          {templates.map((f) => (
            <ListRow key={f.id}>
              <Icon path={ICON_PATHS.document} className="text-[var(--text-muted)]" />
              <RowText
                title={<span title={f.filename}>{f.filename}</span>}
                meta={<><span>{fileSize(f.size_bytes)}</span><span>{f.created_by_name}</span><span>{formatDateTime(f.created_at)}</span></>}
              />
              <IconButton label={t("shares.files.downloadNamed", { name: f.filename })} onClick={() => download(f)}>
                <Icon path={ICON_PATHS.download} />
              </IconButton>
              <IconButton variant="danger" label={t("shares.files.deleteNamed", { name: f.filename })} onClick={() => confirmRemove(f)}>
                <Icon path={ICON_PATHS.trash} />
              </IconButton>
            </ListRow>
          ))}
        </RowList>
        <div className="p-5">
          <DropZone
            multiple
            label={upload.isPending ? t("shares.files.templateUploading") : t("shares.files.templateDrop")}
            hint={t("shares.files.templateDropHint")}
            disabled={upload.isPending}
            onFiles={(picked) => upload.mutate(picked)}
          />
        </div>
      </SectionCard>

      <SectionCard
        as="h3"
        title={t("shares.delivery.title")}
        description={t("shares.delivery.desc")}
        count={links.length}
        body="flush"
        empty={!linksError && links.length === 0 ? t("shares.delivery.empty") : undefined}
        controls={
          <IconButton label={t("shares.delivery.new")} onClick={() => setCreating(true)}>
            <Icon path={ICON_PATHS.plus} />
          </IconButton>
        }
      >
        {linksError && <div className="px-5 py-4"><StatusAlert variant="error">{(linksError as Error).message}</StatusAlert></div>}
        <RowList>
          {links.map((b) => {
            const status = bundleStatus(b);
            const state = deliveryState(b);
            const last = lastActivity(b);
            const name = recipientText(b) || b.title || `#${b.id}`;
            // Someone else's link is read-only here, apart from what it received.
            const mine = user?.role === "admin" || user?.id === b.created_by;
            return (
              <div key={b.id}>
                <div className="flex items-center gap-3 px-5 py-2.5">
                  <button
                    type="button"
                    aria-expanded={open === b.id}
                    onClick={() => setOpen((c) => (c === b.id ? null : b.id))}
                    className="flex min-w-0 flex-1 items-center gap-3 text-left cursor-pointer"
                  >
                    <Icon path={ICON_PATHS.chevronRight} className={`w-3.5 h-3.5 text-[var(--text-muted)] transition-transform duration-150 ${open === b.id ? "rotate-90" : ""}`} />
                    <RowText
                      title={name}
                      meta={<>
                        {b.title && b.title !== name && <span>{b.title}</span>}
                        {b.expires_at && <span>{t(status === "expired" ? "share.expiredOn" : "share.expiresOn", { when: formatDate(b.expires_at) })}</span>}
                        <span>{last ? t("shares.delivery.lastActivity", { when: formatDateTime(last) }) : t("shares.delivery.noActivity")}</span>
                      </>}
                    />
                  </button>
                  <Lozenge appearance={STATE_TONE[state]}>{t(`shares.delivery.state.${state}`)}</Lozenge>
                  <span className="text-xs tabular-nums whitespace-nowrap text-[var(--text-secondary)]">
                    {t("shares.files.count", { n: String(b.submission_count), max: String(b.upload_max_files) })}
                  </span>
                  {mine && (
                    <RowActions
                      name={name}
                      actions={[
                        { label: t("shares.send.action"), icon: ICON_PATHS.send, onClick: () => setSending(b), hidden: status !== "live" || !b.recoverable },
                        { label: t("shares.renew"), icon: ICON_PATHS.refresh, onClick: () => renew(b.id) },
                        { label: t("shares.revoke"), icon: ICON_PATHS.xCircle, onClick: () => confirmRevoke(b), danger: true, hidden: status === "revoked" },
                      ]}
                    />
                  )}
                </div>
                {open === b.id && (
                  <div className="px-5 pb-3">
                    <SubmissionsPanel bundle={b} />
                    <AccessLogPanel bundleId={b.id} />
                  </div>
                )}
              </div>
            );
          })}
        </RowList>
      </SectionCard>

      {creating && <NewDeliveryDrawer projectId={projectId} projectName={projectName} templates={templates} onClose={() => setCreating(false)} />}
      <ShareSendModal target={sending} onClose={() => setSending(null)} />
    </div>
  );
}

/**
 * "Novo envio": one link for one órgão, carrying the chosen templates and
 * accepting the filled workbooks back. Always tied to the project.
 */
function NewDeliveryDrawer({ projectId, projectName, templates, onClose }: {
  projectId: number;
  projectName: string;
  templates: ShareFile[];
  onClose: () => void;
}) {
  const { t } = useLocale();
  const qc = useQueryClient();
  const [recipient, setRecipient] = useState<Recipient>(EMPTY_RECIPIENT);
  const [title, setTitle] = useState(projectName);
  const [fileIds, setFileIds] = useState<number[]>(() => templates.map((f) => f.id));
  const [days, setDays] = useState("30");
  const [maxFiles, setMaxFiles] = useState("10");
  const [maxMB, setMaxMB] = useState("5");
  const [error, setError] = useState("");
  const [created, setCreated] = useState<{ url: string; passphrase: string; target: SendTarget } | null>(null);

  const create = useMutation({
    mutationFn: () =>
      shareBundlesAPI.create({
        title: title.trim(),
        ttl_seconds: Number(days) * 86400,
        // No passphrase is sent: Bridge generates one and answers it once.
        ...recipientPayload(recipient),
        accepts_uploads: true,
        upload_max_files: Number(maxFiles),
        upload_max_bytes: Number(maxMB) << 20,
        project_id: projectId,
        items: fileIds.map((id) => ({ type: "file" as const, ref_id: id })),
      }),
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: ["share-bundles"] });
      setCreated({
        url: shareOrigin() + res.url,
        passphrase: res.passphrase,
        target: { id: res.id, title: res.title, has_passphrase: res.has_passphrase, recipient_contact_id: recipient.contactId, accepts_uploads: true },
      });
    },
    onError: (e) => setError(e instanceof ApiError && e.status === 503 ? t("shares.files.noStorage") : e.message),
  });

  function submit() {
    const within = (v: string, max: number) => Number.isInteger(Number(v)) && Number(v) >= 1 && Number(v) <= max;
    if (recipient.contactId == null && !recipient.label.trim()) return setError(t("shares.delivery.needRecipient"));
    if (!within(maxFiles, MAX_UPLOAD_FILES)) return setError(t("shares.delivery.badMaxFiles", { max: String(MAX_UPLOAD_FILES) }));
    if (!within(maxMB, MAX_UPLOAD_MB)) return setError(t("shares.delivery.badMaxSize", { max: String(MAX_UPLOAD_MB) }));
    setError("");
    create.mutate();
  }

  return (
    <Drawer
      open
      onClose={onClose}
      title={t("shares.delivery.new")}
      footer={created ? undefined : <FormFooter onCancel={onClose} submitLabel={t("shares.delivery.create")} onSubmit={submit} loading={create.isPending} />}
    >
      {created ? (
        <ShareLinkCreated url={created.url} target={created.target} passphrase={created.passphrase} onClose={onClose} />
      ) : (
        <div className="space-y-4">
          <RecipientField value={recipient} onChange={setRecipient} />
          <Input label={t("shares.col.title")} hint={t("shares.delivery.titleHint")} value={title} onChange={(e) => setTitle(e.target.value)} />
          {templates.length > 0 ? (
            <CheckboxList
              label={t("shares.delivery.templates")}
              items={templates.map((f) => ({ id: f.id, name: f.filename }))}
              selected={fileIds}
              onChange={setFileIds}
            />
          ) : (
            <p className="text-sm text-[var(--text-muted)]">{t("shares.delivery.noTemplates")}</p>
          )}
          <NativeSelect label={t("shares.edit.validity")} value={days} onChange={(e) => setDays(e.target.value)}>
            {VALIDITY_DAYS.map((d) => <option key={d} value={d}>{t("shares.edit.expiryDays", { n: String(d) })}</option>)}
          </NativeSelect>
          <StatusAlert variant="info">{t("shares.delivery.passphraseHint")}</StatusAlert>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <Input type="number" min={1} max={MAX_UPLOAD_FILES} label={t("shares.delivery.maxFiles")} value={maxFiles} onChange={(e) => setMaxFiles(e.target.value)} />
            <Input type="number" min={1} max={MAX_UPLOAD_MB} label={t("shares.delivery.maxSize")} value={maxMB} onChange={(e) => setMaxMB(e.target.value)} />
          </div>
          <FormError message={error} />
        </div>
      )}
    </Drawer>
  );
}
