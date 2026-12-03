"use client";

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ApiError, shareBundlesAPI } from "@/lib/api";
import { fileSize, fingerprint } from "@/lib/shareBundles";
import type { ShareBundleView, ShareSubmission } from "@/lib/types";
import { useLocale } from "@/contexts/LocaleContext";
import { useAuth } from "@/contexts/AuthContext";
import { useConfirm } from "@/contexts/ConfirmContext";
import { useFlag } from "@/contexts/FlagContext";
import SectionHeading from "@/components/ui/SectionHeading";
import Lozenge, { type LozengeAppearance } from "@/components/ui/Lozenge";
import RowActions from "@/components/ui/RowActions";
import ResponsiveModal from "@/components/ui/ResponsiveModal";
import FormFooter from "@/components/ui/FormFooter";
import FormError from "@/components/ui/FormError";
import Input from "@/components/ui/Input";
import StatusAlert from "@/components/ui/StatusAlert";
import { ICON_PATHS } from "@/lib/icon-paths";

const STATUS_TONE: Record<ShareSubmission["status"], LozengeAppearance> = {
  received: "new",
  downloaded: "inprogress",
  processed: "success",
  rejected: "moved",
};

/**
 * The workbooks a share link received: download, record what was done with
 * each (imported / returned for correction) and, for the link's owner or an
 * admin, purge the content. A purged file keeps its row and fingerprint.
 */
export default function SubmissionsPanel({ bundle }: { bundle: Pick<ShareBundleView, "id" | "created_by"> }) {
  const { t, formatDate, formatDateTime } = useLocale();
  const { user } = useAuth();
  const confirm = useConfirm();
  const flag = useFlag();
  const qc = useQueryClient();
  const canPurge = user?.role === "admin" || user?.id === bundle.created_by;

  const key = ["share-bundle-submissions", bundle.id];
  const { data: subs = [], isLoading, error } = useQuery({ queryKey: key, queryFn: () => shareBundlesAPI.submissions(bundle.id) });
  // Every action here also lands in the link's access log.
  const refresh = () => {
    qc.invalidateQueries({ queryKey: key });
    qc.invalidateQueries({ queryKey: ["share-bundle-access-log", bundle.id] });
  };

  // The status being recorded and its note: the import batch, or why it goes back.
  const [asking, setAsking] = useState<{ sub: ShareSubmission; status: "processed" | "rejected" } | null>(null);
  const [note, setNote] = useState("");
  const setStatus = useMutation({
    mutationFn: (a: NonNullable<typeof asking>) => shareBundlesAPI.setSubmissionStatus(bundle.id, a.sub.id, { status: a.status, note: note.trim() }),
    onSuccess: (s) => {
      refresh();
      setAsking(null);
      flag({ appearance: "success", title: t(`shares.files.status.${s.status}`), description: s.filename });
    },
  });
  const ask = (sub: ShareSubmission, status: "processed" | "rejected") => {
    setStatus.reset();
    setNote("");
    setAsking({ sub, status });
  };

  const purge = useMutation({
    mutationFn: (sid: number) => shareBundlesAPI.purgeSubmission(bundle.id, sid),
    onSuccess: () => { refresh(); flag({ appearance: "success", title: t("shares.files.purged") }); },
    onError: (e: Error) => flag({ appearance: "error", title: t("shares.files.purge"), description: e.message }),
  });
  async function confirmPurge(s: ShareSubmission) {
    if (await confirm({ title: t("shares.files.purgeConfirmTitle", { name: s.filename }), message: t("shares.files.purgeConfirmMessage"), danger: true, confirmLabel: t("shares.files.purge") })) purge.mutate(s.id);
  }

  async function download(s: ShareSubmission) {
    try {
      await shareBundlesAPI.downloadSubmission(bundle.id, s);
      refresh(); // a file nobody had touched becomes "downloaded"
    } catch (e) {
      const gone = e instanceof ApiError && e.status === 410;
      flag({ appearance: "error", title: t("shares.files.download"), description: gone ? t("shares.files.gone") : (e as Error).message });
    }
  }

  // A rejection needs its reason; the import batch may be unknown.
  const noteMissing = asking?.status === "rejected" && !note.trim();

  return (
    <div className="space-y-1.5 py-1">
      <SectionHeading variant="label" as="h3" count={subs.length}>{t("shares.files.received")}</SectionHeading>
      {error ? (
        <StatusAlert variant="error">{(error as Error).message}</StatusAlert>
      ) : isLoading ? (
        <p className="text-xs text-[var(--text-muted)]">{t("common.loading")}</p>
      ) : subs.length === 0 ? (
        <p className="text-xs text-[var(--text-muted)]">{t("shares.files.empty")}</p>
      ) : (
        <ul className="divide-y divide-[var(--border-subtle)]">
          {subs.map((s) => (
            <li key={s.id} className="flex items-start gap-3 py-2">
              <div className="min-w-0 flex-1 space-y-0.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className={`text-sm font-medium break-all ${s.purged ? "text-[var(--text-muted)]" : "text-[var(--text-primary)]"}`}>{s.filename}</span>
                  <Lozenge appearance={STATUS_TONE[s.status]}>{t(`shares.files.status.${s.status}`)}</Lozenge>
                  {s.purged && <Lozenge>{t("shares.files.purgedTag")}</Lozenge>}
                </div>
                <div className="flex flex-wrap gap-x-3 text-2xs text-[var(--text-muted)]">
                  <span>{fileSize(s.size_bytes)}</span>
                  <span>{formatDateTime(s.received_at)}</span>
                  <span title={s.sha256}>{t("share.files.code")}: <span className="font-mono">{fingerprint(s.sha256)}</span></span>
                  {s.remote_ip && <span className="font-mono">{s.remote_ip}</span>}
                  {!s.purged && <span>{t("shares.files.keptUntil", { when: formatDate(s.purge_after) })}</span>}
                </div>
                {s.note && <p className="text-xs text-[var(--text-secondary)]">{t("shares.files.guestNote", { note: s.note })}</p>}
                {(s.status_note || s.status_by_name) && (
                  <p className="text-xs text-[var(--text-secondary)]">
                    {[s.status_note, s.status_by_name, s.status_at && formatDateTime(s.status_at)].filter(Boolean).join(" · ")}
                  </p>
                )}
              </div>
              <RowActions
                name={s.filename}
                actions={[
                  { label: t("shares.files.download"), icon: ICON_PATHS.download, onClick: () => download(s), hidden: s.purged },
                  { label: t("shares.files.markProcessed"), icon: ICON_PATHS.checkCircle, onClick: () => ask(s, "processed") },
                  { label: t("shares.files.markRejected"), icon: ICON_PATHS.back, onClick: () => ask(s, "rejected") },
                  { label: t("shares.files.purge"), icon: ICON_PATHS.trash, onClick: () => confirmPurge(s), danger: true, hidden: !canPurge || s.purged },
                ]}
              />
            </li>
          ))}
        </ul>
      )}

      <ResponsiveModal
        size="sm"
        open={asking != null}
        onClose={() => setAsking(null)}
        title={asking?.status === "rejected" ? t("shares.files.markRejected") : t("shares.files.markProcessed")}
        footer={
          <FormFooter
            onCancel={() => setAsking(null)}
            submitLabel={t("common.confirm")}
            onSubmit={() => asking && setStatus.mutate(asking)}
            loading={setStatus.isPending}
            disabled={noteMissing}
          />
        }
      >
        {asking && (
          <div className="space-y-3">
            <p className="text-sm text-[var(--text-secondary)] break-all">{asking.sub.filename}</p>
            <Input
              autoFocus
              label={asking.status === "rejected" ? t("shares.files.rejectReason") : t("shares.files.batchNumber")}
              hint={asking.status === "rejected" ? undefined : t("shares.files.batchHint")}
              required={asking.status === "rejected"}
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
            {setStatus.isError && <FormError message={setStatus.error.message} />}
          </div>
        )}
      </ResponsiveModal>
    </div>
  );
}
