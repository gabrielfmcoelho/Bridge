"use client";

import Badge from "@/components/ui/Badge";
import { useLocale } from "@/contexts/LocaleContext";
import type { DNSRecord } from "@/lib/types";

type T = (key: string) => string;

/** A record's proxy as text: its alias, "Outros" for a target no alias
 *  claims ("outros" is the API's value), "" when the name resolved nowhere. */
export function proxyLabel(d: DNSRecord, t: T): string {
  return d.proxy === "outros" ? t("dns.proxyOther") : d.proxy || "";
}

/** The address behind the proxy: the outside answer when there is one. */
export const proxyTarget = (d: DNSRecord) => d.ext_target || d.obs_target || "";

export default function ProxyBadge({ dns }: { dns: DNSRecord }) {
  const { t } = useLocale();
  const label = proxyLabel(dns, t);
  if (!label) return <span className="text-[var(--text-faint)]">-</span>;
  return (
    <span title={proxyTarget(dns)} className="inline-flex">
      <Badge color={dns.proxy === "outros" ? "default" : "info"}>{label}</Badge>
    </span>
  );
}
