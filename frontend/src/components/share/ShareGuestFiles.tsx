"use client";

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { shareGuestAPI } from "@/lib/api";
import { fileErrorKey, fileSize, fingerprint, uploadPrecheck } from "@/lib/shareBundles";
import type { BundleFileItem, BundlePayload, SubmissionReceipt } from "@/lib/types";
import { useLocale } from "@/contexts/LocaleContext";
import SectionCard from "@/components/ui/SectionCard";
import { ListRow, RowList, RowText } from "@/components/ui/RowList";
import Button from "@/components/ui/Button";
import DropZone from "@/components/ui/DropZone";
import Textarea from "@/components/ui/Textarea";
import FormError from "@/components/ui/FormError";
import StatusAlert from "@/components/ui/StatusAlert";
import Icon from "@/components/ui/Icon";
import { ICON_PATHS } from "@/lib/icon-paths";

/**
 * The guest page's "Arquivos" tab: the files to download and, on a link that
 * accepts them, sending .xlsx workbooks back. What was sent is listed by name,
 * time and fingerprint only — it can't be downloaded from here.
 */
export default function ShareGuestFiles({ token, passphrase, bundle }: { token: string; passphrase: string; bundle: BundlePayload }) {
  const { t, formatDateTime } = useLocale();
  const qc = useQueryClient();
  const maxFiles = bundle.upload_max_files ?? 0;
  const maxBytes = bundle.upload_max_bytes ?? 0;
  const size = fileSize(maxBytes);
  const errorText = (e: unknown) => t(fileErrorKey(e as { status?: number; code?: string }), { size });

  const [downloading, setDownloading] = useState<number | null>(null);
  const [downloadError, setDownloadError] = useState("");
  async function download(f: BundleFileItem) {
    setDownloading(f.id);
    setDownloadError("");
    try {
      await shareGuestAPI.downloadFile(token, passphrase, f);
    } catch (e) {
      setDownloadError(errorText(e));
    } finally {
      setDownloading(null);
    }
  }

  const sentKey = ["share-guest-submissions", token];
  const { data: sent = [] } = useQuery({
    queryKey: sentKey,
    queryFn: () => shareGuestAPI.submissions(token, passphrase),
    enabled: bundle.accepts_uploads,
  });
  const full = maxFiles > 0 && sent.length >= maxFiles;

  const [file, setFile] = useState<File | null>(null);
  const [note, setNote] = useState("");
  const [error, setError] = useState("");
  const [receipt, setReceipt] = useState<SubmissionReceipt | null>(null);
  const send = useMutation({
    mutationFn: (f: File) => shareGuestAPI.upload(token, passphrase, f, note.trim()),
    onSuccess: (r) => {
      setReceipt(r);
      setFile(null);
      setNote("");
      qc.invalidateQueries({ queryKey: sentKey });
    },
    onError: (e) => setError(errorText(e)),
  });
  const pick = ([f]: File[]) => {
    const why = uploadPrecheck(f, maxBytes);
    setReceipt(null);
    setError(why ? t(why, { size }) : "");
    setFile(why ? null : f);
  };

  return (
    <div className="space-y-5">
      {bundle.files.length > 0 && (
        <SectionCard title={t("share.files.download.title")} description={t("share.files.download.desc")} count={bundle.files.length} body="flush">
          <RowList>
            {bundle.files.map((f) => (
              <ListRow key={f.id}>
                <Icon path={ICON_PATHS.document} className="text-[var(--text-muted)]" />
                <RowText title={<span title={f.name}>{f.name}</span>} meta={fileSize(f.size_bytes)} />
                <Button
                  variant="secondary"
                  size="sm"
                  loading={downloading === f.id}
                  onClick={() => download(f)}
                  aria-label={t("share.files.download.named", { name: f.name })}
                >
                  <Icon path={ICON_PATHS.download} className="w-3.5 h-3.5" />
                  {t("share.files.download.action")}
                </Button>
              </ListRow>
            ))}
          </RowList>
          {downloadError && <div className="px-5 pb-4"><FormError message={downloadError} /></div>}
        </SectionCard>
      )}

      {bundle.accepts_uploads && (
        <>
          <SectionCard title={t("share.files.upload.title")} description={t("share.files.upload.limits", { count: String(maxFiles), size })}>
            <div className="space-y-4">
              <p className="text-sm text-[var(--text-secondary)]">{t("share.files.upload.noReturn")}</p>
              {receipt && (
                <StatusAlert variant="success">
                  <strong className="block font-semibold">{t("share.files.upload.receiptTitle")}</strong>
                  {t("share.files.upload.receipt", { name: receipt.filename, when: formatDateTime(receipt.received_at) })}
                  <span className="block">
                    {t("share.files.code")}: <span className="font-mono">{fingerprint(receipt.sha256)}</span>
                  </span>
                </StatusAlert>
              )}
              {full ? (
                <StatusAlert variant="warning">{t("share.files.error.limit_reached")}</StatusAlert>
              ) : (
                <>
                  <DropZone
                    accept=".xlsx"
                    label={file ? `${file.name} (${fileSize(file.size)})` : t("share.files.upload.drop")}
                    hint={file ? t("share.files.upload.change") : t("share.files.upload.dropHint", { size })}
                    disabled={send.isPending}
                    onFiles={pick}
                  />
                  <Textarea
                    label={t("share.files.upload.note")}
                    placeholder={t("share.files.upload.notePlaceholder")}
                    value={note}
                    onChange={(e) => setNote(e.target.value)}
                    rows={2}
                    maxLength={500}
                  />
                  <FormError message={error} />
                  <div className="flex justify-end">
                    <Button
                      disabled={!file}
                      loading={send.isPending}
                      onClick={() => {
                        setError("");
                        if (file) send.mutate(file);
                      }}
                    >
                      {t("share.files.upload.submit")}
                    </Button>
                  </div>
                </>
              )}
            </div>
          </SectionCard>

          <SectionCard
            title={t("share.files.sent.title")}
            description={t("share.files.sent.desc")}
            count={sent.length}
            body="flush"
            empty={sent.length === 0 ? t("share.files.sent.empty") : undefined}
          >
            <RowList>
              {sent.map((s) => (
                <ListRow key={s.id}>
                  <Icon path={ICON_PATHS.checkCircle} className="text-[var(--success)]" />
                  <RowText
                    title={<span title={s.filename}>{s.filename}</span>}
                    meta={<>
                      <span>{formatDateTime(s.received_at)}</span>
                      <span>{t("share.files.code")}: <span className="font-mono">{fingerprint(s.sha256)}</span></span>
                      {s.note && <span className="truncate">{s.note}</span>}
                    </>}
                  />
                </ListRow>
              ))}
            </RowList>
          </SectionCard>
        </>
      )}
    </div>
  );
}
