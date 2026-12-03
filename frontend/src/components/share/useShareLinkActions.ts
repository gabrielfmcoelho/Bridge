import { useMutation, useQueryClient } from "@tanstack/react-query";
import { shareBundlesAPI } from "@/lib/api";
import type { ShareBundleView } from "@/lib/types";
import { useLocale } from "@/contexts/LocaleContext";
import { useConfirm } from "@/contexts/ConfirmContext";
import { useFlag } from "@/contexts/FlagContext";

const RENEW_SECONDS = 30 * 86400;

/** Renew and revoke a share link, as every list of links offers them (owner or admin). */
export function useShareLinkActions() {
  const { t } = useLocale();
  const confirm = useConfirm();
  const flag = useFlag();
  const qc = useQueryClient();
  const refresh = () => qc.invalidateQueries({ queryKey: ["share-bundles"] });
  const onError = (title: string) => (e: Error) => flag({ appearance: "error", title, description: e.message });

  const renew = useMutation({
    mutationFn: (id: number) => shareBundlesAPI.renew(id, { ttl_seconds: RENEW_SECONDS }),
    onSuccess: () => { refresh(); flag({ appearance: "success", title: t("shares.renewed") }); },
    onError: onError(t("shares.renew")),
  });
  const revoke = useMutation({
    mutationFn: (id: number) => shareBundlesAPI.revoke(id),
    onSuccess: () => { refresh(); flag({ appearance: "success", title: t("shares.revoked") }); },
    onError: onError(t("shares.revoke")),
  });

  async function confirmRevoke(b: Pick<ShareBundleView, "id" | "title">) {
    if (await confirm({ title: t("shares.revokeConfirmTitle", { title: b.title || `#${b.id}` }), danger: true, confirmLabel: t("shares.revoke") })) revoke.mutate(b.id);
  }

  return { renew: (id: number) => renew.mutate(id), confirmRevoke, refresh, onError };
}
