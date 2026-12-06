"use client";

import { Fragment, useState } from "react";
import Link from "next/link";
import { useLocale } from "@/contexts/LocaleContext";
import { ICON_PATHS } from "@/lib/icon-paths";
import type { GatewayRoute } from "@/lib/types";
import Icon from "@/components/ui/Icon";
import Lozenge, { type LozengeAppearance } from "@/components/ui/Lozenge";
import { tableClasses } from "@/components/ui/Table";
import { exposure, modeTone, routeLinkStatus, type LinkStatus, type Tone } from "./gatewayModel";

export const TONE_LOZENGE: Record<Tone, LozengeAppearance> = { success: "success", info: "inprogress", warning: "moved", accent: "new" };
const LINK_LOZENGE: Record<Exclude<LinkStatus, "none">, LozengeAppearance> = {
  linked: "success", no_service: "moved", not_scanned: "moved", unknown_host: "removed",
};

const dash = <span className="text-[var(--text-faint)]">–</span>;

/** A gateway's routes: path, mode, exposure, who made it, where it forwards,
 *  the catalog API it fronts and how its targets link. A row opens to its
 *  hosts and plugins. */
export default function GatewayRoutesTable({ routes }: { routes: GatewayRoute[] }) {
  const { t } = useLocale();
  const [open, setOpen] = useState<string | null>(null);
  return (
    <div className="overflow-x-auto">
      <table className={tableClasses.table}>
        <thead>
          <tr className={tableClasses.headRow}>
            <th className={tableClasses.th}>{t("gateway.col.path")}</th>
            <th className={tableClasses.th}>{t("gateway.col.mode")}</th>
            <th className={tableClasses.th}>{t("gateway.col.exposure")}</th>
            <th className={tableClasses.th}>{t("gateway.col.origin")}</th>
            <th className={tableClasses.th}>{t("gateway.col.targets")}</th>
            <th className={tableClasses.th}>{t("gateway.col.api")}</th>
            <th className={tableClasses.th}>{t("gateway.col.link")}</th>
          </tr>
        </thead>
        <tbody>
          {routes.map((r, i) => {
            const key = `${r.id}-${i}`;
            const expanded = open === key;
            const link = routeLinkStatus(r);
            return (
              <Fragment key={key}>
                <tr className={`${tableClasses.row} ${i % 2 === 1 ? tableClasses.rowAlt : ""}`}>
                  <td className={tableClasses.td}>
                    <button type="button" onClick={() => setOpen(expanded ? null : key)} aria-expanded={expanded}
                      className="inline-flex items-center gap-2 text-left">
                      <Icon path={ICON_PATHS.chevronRight} className={`w-3.5 h-3.5 shrink-0 text-[var(--text-muted)] transition-transform ${expanded ? "rotate-90" : ""}`} />
                      <span className="font-mono text-[var(--text-primary)] break-all">{r.path || "/"}</span>
                    </button>
                    {r.disabled && <Lozenge className="ml-2">{t("gateway.disabled")}</Lozenge>}
                  </td>
                  <td className={tableClasses.td}>
                    <Lozenge appearance={TONE_LOZENGE[modeTone(r.mode)]}>{t(`gateway.mode.${r.mode}`)}</Lozenge>
                  </td>
                  <td className={`${tableClasses.td} text-xs text-[var(--text-secondary)] whitespace-nowrap`}>{t(`gateway.exposure.${exposure(r)}`)}</td>
                  <td className={tableClasses.td}>
                    {r.managed
                      ? <span className="text-xs text-[var(--text-secondary)]">{t("gateway.managed")}</span>
                      : <Lozenge appearance="moved">{t("gateway.handMade")}</Lozenge>}
                  </td>
                  <td className={tableClasses.td}><Targets r={r} /></td>
                  <td className={tableClasses.td}>
                    {r.api_id ? <Link href={`/atlas/apis/${r.api_id}`} className="text-[var(--accent)] hover:underline">{r.api_name}</Link> : dash}
                  </td>
                  <td className={tableClasses.td}>
                    {link === "none" ? dash : <Lozenge appearance={LINK_LOZENGE[link]}>{t(`gateway.link.${link}`)}</Lozenge>}
                  </td>
                </tr>
                {expanded && (
                  <tr className={tableClasses.rowAlt}>
                    <td className={tableClasses.td} />
                    <td className={`${tableClasses.td} text-xs`} colSpan={6}>
                      <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1">
                        <dt className="text-[var(--text-muted)]">{t("gateway.hosts")}</dt>
                        <dd className="font-mono text-[var(--text-secondary)] break-all">
                          {r.hosts.length ? r.hosts.join(", ") : t("gateway.exposure.all_hosts")}
                        </dd>
                        <dt className="text-[var(--text-muted)]">{t("gateway.plugins")}</dt>
                        <dd className="font-mono text-[var(--text-secondary)] break-all">{r.plugins.length ? r.plugins.join(", ") : dash}</dd>
                      </dl>
                    </td>
                  </tr>
                )}
              </Fragment>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/** Each target: the host and service it reaches when the scan linked it, else as written. */
function Targets({ r }: { r: GatewayRoute }) {
  if (r.targets.length === 0) return dash;
  return (
    <ul className="space-y-0.5 text-xs">
      {r.targets.map((target) => {
        const l = r.links.find((x) => x.target === target && x.target_host_slug);
        return (
          <li key={target} className="flex flex-wrap items-center gap-x-1.5" title={target}>
            {l ? (
              <>
                <Link href={`/hosts/${l.target_host_slug}`} className="font-mono text-[var(--accent)] hover:underline">{l.target_host_name}</Link>
                {l.target_service_id ? (
                  <>
                    <span className="text-[var(--text-faint)]">·</span>
                    <Link href={`/services/${l.target_service_id}`} className="text-[var(--accent)] hover:underline">{l.target_service_name}</Link>
                  </>
                ) : null}
              </>
            ) : (
              <span className="font-mono text-[var(--text-secondary)] break-all">{target}</span>
            )}
          </li>
        );
      })}
    </ul>
  );
}
