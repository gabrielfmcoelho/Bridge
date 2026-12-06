"use client";

import { useState } from "react";
import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { gatewayAPI } from "@/lib/api";
import type { Backend, BackendTraffic, Caller, Door, Gateway } from "@/lib/types";
import { useLocale } from "@/contexts/LocaleContext";
import { getTimeAgo } from "@/lib/utils";
import Lozenge, { type LozengeAppearance } from "@/components/ui/Lozenge";
import PillButton from "@/components/ui/PillButton";
import SectionCard from "@/components/ui/SectionCard";
import StatusAlert from "@/components/ui/StatusAlert";
import { SkeletonTable } from "@/components/ui/Skeleton";
import { ListRow, RowGroupTitle, RowList, RowText } from "@/components/ui/RowList";
import { TONE_LOZENGE } from "./GatewayRoutesTable";
import { directShare, gapsReliable, modeTone, sortDoors } from "./gatewayModel";

// The Requisições tab's windows (RequestsTab), less 1h.
const RANGES = ["24h", "7d", "30d"] as const;
const DOOR_LOZENGE: Record<Door["exposure"], LozengeAppearance> = { public: "removed", not_probed: "moved", internal: "default" };

/** Desvios: for each backend behind a gateway route, the other doors to it
 *  (public ones flagged), then who called it directly. The traffic half reads
 *  SigNoz on its own: when SigNoz is off or fails, only that panel says so.
 *  Both lists start from the gateway routes: unread routes read as "nothing
 *  here", so that is said first, like Lacunas does. */
export default function GatewayBypassPanel({ gateways }: { gateways: Gateway[] }) {
  const { t } = useLocale();
  const { data, isLoading, isError, error } = useQuery({ queryKey: ["gateway", "bypass"], queryFn: gatewayAPI.bypass });
  const backends = data ?? [];
  const names = new Map(backends.map((b) => [b.target_service_id, b.target_service_name]));

  return (
    <div className="space-y-6">
      {!gapsReliable(gateways) && (
        <StatusAlert variant="warning">{gateways.length === 0 ? t("gateway.bypass.noGateway") : t("gateway.bypass.unreliable")}</StatusAlert>
      )}
      {isLoading ? (
        <SkeletonTable rows={6} />
      ) : isError ? (
        <StatusAlert variant="error">{error.message}</StatusAlert>
      ) : (
        <SectionCard title={t("gateway.bypass.doors")} description={t("gateway.bypass.doorsHint")} count={backends.length}
          body="flush" empty={backends.length ? undefined : t("gateway.bypass.doorsEmpty")}>
          {backends.map((b, i) => <BackendDoors key={`${b.route_id}-${b.target_service_id ?? 0}-${i}`} b={b} />)}
        </SectionCard>
      )}
      <TrafficPanel names={names} />
    </div>
  );
}

/** A backend's group header: the route's path and mode, and the service it reaches. */
function BackendTitle({ path, mode, serviceId, serviceName }: { path: string; mode?: Backend["mode"]; serviceId?: number; serviceName?: string }) {
  const { t } = useLocale();
  return (
    <RowGroupTitle>
      <span className="inline-flex flex-wrap items-center gap-2">
        <span className="font-mono text-[var(--text-primary)]">{path || "/"}</span>
        {mode && <Lozenge appearance={TONE_LOZENGE[modeTone(mode)]}>{t(`gateway.mode.${mode}`)}</Lozenge>}
        {serviceId && serviceName ? <Link href={`/services/${serviceId}`} className="text-[var(--accent)] hover:underline">{serviceName}</Link> : null}
      </span>
    </RowGroupTitle>
  );
}

function BackendDoors({ b }: { b: Backend }) {
  const { t } = useLocale();
  const doors = sortDoors(b.doors);
  return (
    <div>
      <BackendTitle path={b.path} mode={b.mode} serviceId={b.target_service_id} serviceName={b.target_service_name} />
      <RowList>
        {b.reason ? (
          <ListRow><RowText muted title={t("gateway.bypass.targetNotResolved")} /></ListRow>
        ) : doors.length === 0 ? (
          <ListRow><RowText muted title={t("gateway.bypass.noDoors")} /></ListRow>
        ) : (
          doors.map((d) => <DoorRow key={`${d.kind}-${d.name}`} d={d} />)
        )}
      </RowList>
    </div>
  );
}

/** One door: its name, what kind of door it is (the proxy or URL behind it) and whether it is public. */
function DoorRow({ d }: { d: Door }) {
  const { t } = useLocale();
  const via = d.kind === "proxy" ? [d.proxy_host_name, d.proxy_service_name].filter(Boolean).join(" · ") : d.kind === "catalog" ? d.url : "";
  return (
    <ListRow href={d.dns_id ? `/dns/${d.dns_id}` : undefined}>
      <RowText mono title={d.name}
        meta={<><span>{t(`gateway.bypass.kind.${d.kind}`)}</span>{via && <span className="font-mono truncate">{via}</span>}</>} />
      <Lozenge appearance={DOOR_LOZENGE[d.exposure]}>{t(`gateway.exposure.${d.exposure}`)}</Lozenge>
    </ListRow>
  );
}

function TrafficPanel({ names }: { names: Map<number | undefined, string | undefined> }) {
  const { t } = useLocale();
  const [range, setRange] = useState<(typeof RANGES)[number]>("24h");
  const { data, isLoading, isError, error } = useQuery({
    queryKey: ["gateway", "bypass", "traffic", range],
    queryFn: () => gatewayAPI.bypassTraffic(range),
    retry: false,
    staleTime: 60_000,
  });
  const list = data?.available ? data.backends : [];
  const alert = isError ? (
    <StatusAlert variant="error">{error.message}</StatusAlert>
  ) : data && !data.available ? (
    <StatusAlert variant={data.reason === "not_configured" ? "info" : "error"}>
      {data.reason === "not_configured" ? t("gateway.bypass.notConfigured") : t("gateway.bypass.trafficError")}
    </StatusAlert>
  ) : null;

  return (
    <SectionCard
      title={t("gateway.bypass.traffic")}
      description={t("gateway.bypass.trafficHint")}
      count={data?.available ? list.length : undefined}
      controls={RANGES.map((r) => (
        <PillButton key={r} size="sm" active={range === r} onClick={() => setRange(r)}>
          {t(`telemetry.range.${r}`)}
        </PillButton>
      ))}
      body={alert || isLoading ? "padded" : "flush"}
      empty={data?.available && list.length === 0 ? t("gateway.bypass.trafficEmpty") : undefined}
    >
      {isLoading ? <SkeletonTable rows={4} /> : alert ?? list.map((bt) => <BackendCalls key={bt.target_service_id} bt={bt} name={names.get(bt.target_service_id)} />)}
    </SectionCard>
  );
}

/** A backend's calls: through the gateway vs direct, then its direct callers. */
function BackendCalls({ bt, name }: { bt: BackendTraffic; name?: string }) {
  const { t, locale } = useLocale();
  const num = (n: number) => n.toLocaleString(locale);
  const share = directShare(bt);
  return (
    <div>
      <BackendTitle path={bt.path} serviceId={bt.target_service_id} serviceName={name} />
      <RowList>
        {!bt.observed ? (
          <ListRow><RowText muted title={t("gateway.bypass.notObserved")} meta={t("gateway.bypass.notObservedHint")} /></ListRow>
        ) : (
          <>
            <ListRow>
              <RowText title={t("gateway.bypass.counts", { via: num(bt.via_gateway), direct: num(bt.direct) })}
                meta={<>
                  {bt.truncated && <span className="text-[var(--warning)]">{t("gateway.bypass.truncated")}</span>}
                  <span className="font-mono truncate">{bt.domains.join(", ")}</span>
                </>} />
              {share === null ? (
                <span className="text-xs text-[var(--text-muted)]">{t("gateway.bypass.noCalls")}</span>
              ) : (
                <Lozenge appearance={bt.direct ? "moved" : "success"}>
                  {t("gateway.bypass.directShare", { pct: share.toLocaleString(locale, { style: "percent", maximumSignificantDigits: 2 }) })}
                </Lozenge>
              )}
            </ListRow>
            {bt.callers.map((c) => <CallerRow key={c.addr} c={c} />)}
          </>
        )}
      </RowList>
    </div>
  );
}

/** A direct caller: the host it resolved to (linked) or its address alone, with its count and last call. */
function CallerRow({ c }: { c: Caller }) {
  const { locale, formatDateTime } = useLocale();
  const meta = c.host_name || c.paths.length ? (
    <>
      {c.host_name && <span className="font-mono">{c.addr}</span>}
      {c.paths.length > 0 && <span className="font-mono truncate">{c.paths.join(", ")}</span>}
    </>
  ) : undefined;
  return (
    <ListRow href={c.host_slug ? `/hosts/${c.host_slug}` : undefined}>
      <RowText mono title={c.host_name || c.addr} meta={meta} />
      <span className="shrink-0 text-right text-xs">
        <span className="block font-mono tabular-nums text-[var(--text-primary)]">{c.count.toLocaleString(locale)}</span>
        <span className="block text-[var(--text-muted)]" title={formatDateTime(c.last_seen)}>{getTimeAgo(c.last_seen, locale)}</span>
      </span>
    </ListRow>
  );
}
