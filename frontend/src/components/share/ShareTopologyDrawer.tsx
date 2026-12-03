"use client";

import { useState } from "react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { shareBundlesAPI } from "@/lib/api";
import { bundleStatus, itemInput, parseTopologyOptions, recipientText } from "@/lib/shareBundles";
import type { ShareItemInput } from "@/lib/types";
import { useLocale } from "@/contexts/LocaleContext";
import { useFlag } from "@/contexts/FlagContext";
import Drawer from "@/components/ui/Drawer";
import Input from "@/components/ui/Input";
import NativeSelect from "@/components/ui/NativeSelect";
import RadioGroup from "@/components/ui/RadioGroup";
import Checkbox from "@/components/ui/Checkbox";
import FormError from "@/components/ui/FormError";
import FormFooter from "@/components/ui/FormFooter";
import SectionHeading from "@/components/ui/SectionHeading";
import StatusAlert from "@/components/ui/StatusAlert";
import RecipientField, { EMPTY_RECIPIENT, recipientPayload, type Recipient } from "@/components/share/RecipientField";
import { ShareLinkCreated, shareOrigin, type SendTarget } from "@/components/share/ShareSendModal";
import ShareTopology from "@/components/share/ShareTopology";

const VALIDITY_DAYS = [7, 30, 60, 90];

/**
 * "Compartilhar topologia": puts a project's topology on a share link — a new
 * one, or one the caller already has (same URL, its other items kept), like
 * ShareBacklogDrawer. The preview is the server's own read of what a guest
 * gets, as the caller sees the project, and nothing is created before it has
 * loaded. Taking a topology off a link is the edit drawer's job (/shares).
 */
export default function ShareTopologyDrawer({ projectId, projectName, onClose }: { projectId: number; projectName: string; onClose: () => void }) {
  const { t } = useLocale();
  const flag = useFlag();
  const qc = useQueryClient();
  const defaultTitle = t("shares.topology.defaultTitle", { name: projectName });

  const [mode, setMode] = useState<"new" | "existing">("new");
  const [linkId, setLinkId] = useState("");
  const [recipient, setRecipient] = useState<Recipient>(EMPTY_RECIPIENT);
  const [title, setTitle] = useState(defaultTitle);
  const [days, setDays] = useState("30");
  const [passphrase, setPassphrase] = useState("");
  // Addresses stay in unless the owner asks: the server's default, spelled out.
  const [addresses, setAddresses] = useState(false);
  const [error, setError] = useState("");
  const [created, setCreated] = useState<{ url: string; target: SendTarget } | null>(null);

  // The caller's links that still open; the /shares query.
  const { data: bundles = [] } = useQuery({ queryKey: ["share-bundles", "all"], queryFn: shareBundlesAPI.list });
  const links = bundles.filter((b) => bundleStatus(b) === "live");
  const link = mode === "existing" ? links.find((b) => String(b.id) === linkId) : undefined;
  // This project's topology, when the chosen link already carries it.
  const current = link?.items.find((it) => it.type === "topology" && it.ref_id === projectId);

  function pickLink(id: string) {
    setLinkId(id);
    // A link that already shows this topology starts from the option it has;
    // any other from the default, so one link's addresses never ride to the next.
    const has = links.find((b) => String(b.id) === id)?.items.find((it) => it.type === "topology" && it.ref_id === projectId);
    setAddresses(parseTopologyOptions(has?.selector).addresses);
  }

  const preview = useQuery({
    queryKey: ["share-topology-preview", projectId, addresses],
    queryFn: () => shareBundlesAPI.previewTopology(projectId, addresses),
    placeholderData: keepPreviousData,
    // Never a cached topology: each opening reads it again.
    gcTime: 0,
  });
  const previewed = preview.isSuccess && !preview.isPlaceholderData;

  const share = useMutation({
    mutationFn: async () => {
      const item: ShareItemInput = { type: "topology", ref_id: projectId, topology: { addresses } };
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
      // project's topology takes the new option where it was, or joins at the end.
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
      flag({ appearance: "success", title: t("shares.topology.added"), description: link?.title || undefined });
      onClose();
    },
    onError: (e) => setError(e.message),
  });

  function submit() {
    if (mode === "existing" && !link) return setError(t("shares.topology.needLink"));
    if (preview.isError) return setError(preview.error.message);
    if (!previewed) return setError(t("shares.topology.needPreview"));
    setError("");
    share.mutate();
  }

  return (
    <Drawer
      open
      wide
      onClose={onClose}
      title={t("shares.topology.share")}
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
              name="share-topology-mode"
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
              hint={t(current ? "shares.topology.replaces" : "shares.topology.existingHint")}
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

          <div>
            <Checkbox label={t("shares.topology.showAddresses")} checked={addresses} onChange={setAddresses} />
            <p className="mt-1 text-xs text-[var(--text-muted)]">{t("shares.topology.showAddressesHint")}</p>
          </div>

          <section>
            <SectionHeading as="h3" variant="rule" hint={t("shares.topology.previewRules")}>{t("shares.backlog.preview")}</SectionHeading>
            <div className="space-y-3">
              <StatusAlert variant="warning">{t("shares.topology.previewWarning")}</StatusAlert>
              {preview.isError ? (
                <StatusAlert variant="error">{preview.error.message}</StatusAlert>
              ) : !preview.data ? (
                <p className="text-sm text-[var(--text-muted)]">{t("common.loading")}</p>
              ) : (
                <div className={`transition-opacity duration-150 ${preview.isPlaceholderData ? "opacity-60" : ""}`}>
                  <ShareTopology topology={preview.data} />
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
