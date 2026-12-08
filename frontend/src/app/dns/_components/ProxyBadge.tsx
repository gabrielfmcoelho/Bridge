"use client";

import Badge from "@/components/ui/Badge";
import { useLocale } from "@/contexts/LocaleContext";
import type { DNSRecord } from "@/lib/types";

type T = (key: string) => string;

/** A record's proxy as text: its alias, "sslip.io" for an sslip.io name,
 *  "Outros" for a target no alias claims ("outros" is the API's value), ""
 *  when the name resolved nowhere. */
export function proxyLabel(d: DNSRecord, t: T): string {
  return d.proxy === "outros" ? t("dns.proxyOther") : d.proxy || "";
}

/** The record's targets, the inside view first ("10.0.100.58 · 200.23.153.160");
 *  written once when both views agree. */
export const proxyTarget = (d: DNSRecord) => [...new Set([d.obs_target, d.ext_target].filter(Boolean))].join(" · ");

export default function ProxyBadge({ dns }: { dns: DNSRecord }) {
  const { t } = useLocale();
  const label = proxyLabel(dns, t);
  if (!label) return <span className="text-[var(--text-faint)]">-</span>;
  return (
    <span title={proxyTarget(dns)} className="inline-flex">
      {/* Neutral when no proxy alias names it: "outros", or sslip.io (direct). */}
      <Badge color={dns.proxy === "outros" || dns.proxy === "sslip.io" ? "default" : "info"}>{label}</Badge>
    </span>
  );
}
