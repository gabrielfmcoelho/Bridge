"use client";

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { dnsAPI } from "@/lib/api";
import { useLocale } from "@/contexts/LocaleContext";
import { useFlag } from "@/contexts/FlagContext";
import Drawer from "@/components/ui/Drawer";
import Input from "@/components/ui/Input";
import Button from "@/components/ui/Button";
import IconButton from "@/components/ui/IconButton";
import Icon from "@/components/ui/Icon";
import FormError from "@/components/ui/FormError";
import FormFooter from "@/components/ui/FormFooter";
import { Skeleton } from "@/components/ui/Skeleton";
import { ICON_PATHS } from "@/lib/icon-paths";
import type { DNSProxyAlias } from "@/lib/types";

const blank = (): DNSProxyAlias => ({ target: "", alias: "" });

/** Admin: names the entry point behind each DNS target (address or CNAME
 *  target). The list is saved whole; every record's proxy follows at once. */
export default function ProxyAliasesDrawer({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useLocale();
  const { data } = useQuery({ queryKey: ["dns-proxy-aliases"], queryFn: dnsAPI.proxyAliases, enabled: open });
  return (
    <Drawer open={open} onClose={onClose} title={t("dns.proxyAliases")}>
      {/* Mounted once the list is here, so the draft starts from it; the
          drawer unmounts its content on close, which resets the draft. */}
      {data ? <Editor initial={data} onClose={onClose} /> : <Skeleton className="h-24" />}
    </Drawer>
  );
}

function Editor({ initial, onClose }: { initial: DNSProxyAlias[]; onClose: () => void }) {
  const { t } = useLocale();
  const flag = useFlag();
  const queryClient = useQueryClient();
  const [rows, setRows] = useState<DNSProxyAlias[]>(initial.length ? initial : [blank()]);
  const setRow = (i: number, patch: Partial<DNSProxyAlias>) => setRows((rs) => rs.map((r, j) => (j === i ? { ...r, ...patch } : r)));

  const save = useMutation({
    // Rows left wholly blank are dropped; a half-filled one is the server's to refuse.
    mutationFn: () => dnsAPI.setProxyAliases(rows.filter((r) => r.target.trim() || r.alias.trim())),
    onSuccess: () => {
      for (const key of ["dns-proxy-aliases", "dns", "dns-table"]) queryClient.invalidateQueries({ queryKey: [key] });
      flag({ appearance: "success", title: t("dns.proxyAliasesSaved") });
      onClose();
    },
  });

  return (
    <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); save.mutate(); }}>
      <p className="text-xs text-[var(--text-muted)]">{t("dns.proxyAliasesHint")}</p>
      {save.isError && <FormError message={save.error.message} />}
      <div className="space-y-2">
        {rows.map((row, i) => (
          <div key={i} className="flex items-center gap-2">
            <div className="flex-1 min-w-0">
              <Input className="font-mono" placeholder={t("dns.proxyAliasTarget")} value={row.target} onChange={(e) => setRow(i, { target: e.target.value })} />
            </div>
            <div className="w-36 shrink-0">
              <Input placeholder={t("dns.proxyAliasName")} value={row.alias} onChange={(e) => setRow(i, { alias: e.target.value })} />
            </div>
            <IconButton label={t("dns.proxyAliasRemove")} onClick={() => setRows((rs) => rs.filter((_, j) => j !== i))}>
              <Icon path={ICON_PATHS.trashOutline} />
            </IconButton>
          </div>
        ))}
      </div>
      <Button type="button" variant="secondary" size="sm" onClick={() => setRows((rs) => [...rs, blank()])}>+ {t("dns.proxyAliasAdd")}</Button>
      <FormFooter onCancel={onClose} submitLabel={t("common.save")} submitType="submit" loading={save.isPending} />
    </form>
  );
}
