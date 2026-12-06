"use client";

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { gatewayAPI, scanAPI } from "@/lib/api";
import type { Gateway } from "@/lib/types";
import { useLocale } from "@/contexts/LocaleContext";
import { useAuth } from "@/contexts/AuthContext";
import { useFlag } from "@/contexts/FlagContext";
import { usePageTab } from "@/hooks/usePageTab";
import { useScanRun } from "@/hooks/useScanRun";
import { getTimeAgo } from "@/lib/utils";
import { ICON_PATHS } from "@/lib/icon-paths";
import PageShell from "@/components/layout/PageShell";
import PageHeader from "@/components/ui/PageHeader";
import Button from "@/components/ui/Button";
import EmptyState from "@/components/ui/EmptyState";
import SectionCard from "@/components/ui/SectionCard";
import StatusAlert from "@/components/ui/StatusAlert";
import { SkeletonTable } from "@/components/ui/Skeleton";
import GatewayRoutesTable from "./_components/GatewayRoutesTable";
import GatewayGapsPanel from "./_components/GatewayGapsPanel";
import GatewayBypassPanel from "./_components/GatewayBypassPanel";

const TABS = ["gaps", "bypass"] as const;

/** Atlas › Gateway: the APISIX nodes in the latest scans of the hosts the
 *  caller sees — their routes (Rotas), where they and the API catalog
 *  disagree (Lacunas) and the ways around them (Desvios). Read-only. */
export default function GatewayPage() {
  const { t } = useLocale();
  const { user } = useAuth();
  const canEdit = user?.role === "admin" || user?.role === "editor";
  const [tab, selectTab] = usePageTab(TABS);
  const list = useQuery({ queryKey: ["gateway"], queryFn: gatewayAPI.list });
  const gateways = list.data ?? [];

  return (
    <PageShell>
      <PageHeader
        title={t("gateway.title")}
        description={t("gateway.subtitle")}
        status={gateways.length > 0 && (
          <div className="flex flex-col gap-1.5">
            {gateways.map((g, i) => <GatewayFacts key={`${g.host_id}-${i}`} g={g} canEdit={canEdit} />)}
          </div>
        )}
        tabs={{
          idBase: "gateway",
          label: t("gateway.title"),
          active: tab,
          onChange: selectTab,
          items: [
            { key: "overview", label: t("gateway.routes"), icon: ICON_PATHS.arrowRight },
            { key: "gaps", label: t("gateway.gaps.title"), icon: ICON_PATHS.alertOutline },
            { key: "bypass", label: t("gateway.bypass.title"), icon: ICON_PATHS.shieldAlert },
          ],
        }}
      >
        {list.isLoading ? (
          <SkeletonTable rows={6} />
        ) : list.isError ? (
          <StatusAlert variant="error">{list.error.message}</StatusAlert>
        ) : tab === "gaps" ? (
          <GatewayGapsPanel gateways={gateways} />
        ) : tab === "bypass" ? (
          <GatewayBypassPanel gateways={gateways} />
        ) : gateways.length === 0 ? (
          <EmptyState icon="key" title={t("gateway.empty")} description={t("gateway.emptyHint")} />
        ) : (
          <div className="space-y-6">
            {gateways.map((g, i) => <GatewayRoutes key={`${g.host_id}-${i}`} g={g} several={gateways.length > 1} />)}
          </div>
        )}
      </PageHeader>
    </PageShell>
  );
}

/** One gateway in the header: its host, address, last scan, version and (editors) a rescan. */
function GatewayFacts({ g, canEdit }: { g: Gateway; canEdit: boolean }) {
  const { t, locale, formatDateTime } = useLocale();
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
      <Link href={`/hosts/${g.host_slug}`} className="font-mono font-medium text-[var(--accent)] hover:underline">{g.host_name}</Link>
      <span className="font-mono text-xs text-[var(--text-secondary)]">{g.address || "–"}</span>
      <span className="text-xs text-[var(--text-muted)]" title={formatDateTime(g.scanned_at)}>
        {t("scan.pane.ago", { ago: getTimeAgo(g.scanned_at, locale) })}
      </span>
      {/* Brand name: same text in both languages. */}
      <span className="font-mono text-xs text-[var(--text-muted)]">APISIX {g.version || "–"}</span>
      {canEdit && <ScanButton hostId={g.host_id} />}
    </div>
  );
}

/** The gateway's alerts, then its routes. A node whose routes weren't read
 *  says so — it never reads as a gateway with no routes. */
function GatewayRoutes({ g, several }: { g: Gateway; several: boolean }) {
  const { t } = useLocale();
  const warnings = [...(g.warnings ?? []), ...(g.unlinked ? [t("gateway.unlinked", { count: String(g.unlinked) })] : [])];
  const unread = !!g.error || g.needs_rescan;
  return (
    <div className="space-y-3">
      {g.error && <StatusAlert variant="error">{t("gateway.error", { error: g.error })}</StatusAlert>}
      {g.needs_rescan && <StatusAlert variant="warning">{t("gateway.needsRescan")}</StatusAlert>}
      {warnings.length > 0 && (
        <StatusAlert variant="warning">
          <ul className="space-y-1">{warnings.map((w, i) => <li key={i}>{w}</li>)}</ul>
        </StatusAlert>
      )}
      <SectionCard
        title={several ? `${t("gateway.routes")} · ${g.host_name}` : t("gateway.routes")}
        count={g.routes.length}
        body="flush"
        empty={g.routes.length > 0 ? undefined : unread ? t("gateway.routesUnread") : t("gateway.noRoutes")}
      >
        <GatewayRoutesTable routes={g.routes} />
      </SectionCard>
    </div>
  );
}

/** Rescans the gateway host as a one-host background run (useScanRun), like
 *  the host page's scan button; a reopened page follows the run still going. */
function ScanButton({ hostId }: { hostId: number }) {
  const { t } = useLocale();
  const flag = useFlag();
  const queryClient = useQueryClient();
  const [startedId, setStartedId] = useState<number | null>(null);
  const active = useQuery({ queryKey: ["scan-runs", "active", hostId], queryFn: () => scanAPI.list({ active: true, hostId }) });
  const run = useScanRun(startedId ?? active.data?.[0]?.id ?? null).data;
  const mine = run?.results?.find((x) => x.host_id === hostId);
  const busy = mine?.status === "pending" || mine?.status === "running";
  const scan = useMutation({
    mutationFn: () => scanAPI.start({ host_ids: [hostId], concurrency: 1 }),
    onMutate: () => flag({ appearance: "info", title: t("scan.pane.running") }),
    onSuccess: (r) => {
      queryClient.setQueryData(["scan-run", r.id], r);
      setStartedId(r.id);
    },
    onError: (err: Error) => flag({ appearance: "error", title: t("scan.pane.failed"), description: err.message }),
  });
  // Once this host's result lands — for a run this page saw scanning it.
  const watching = useRef<number | null>(null);
  useEffect(() => {
    if (!mine) return;
    if (busy) {
      watching.current = mine.run_id;
      return;
    }
    if (watching.current !== mine.run_id) return;
    watching.current = null;
    queryClient.invalidateQueries({ queryKey: ["gateway"] }); // the list and its gaps
    flag(mine.status === "success"
      ? { appearance: "success", title: t("scan.pane.done") }
      : { appearance: mine.status === "failed" ? "error" : "warning", title: t("scan.pane.failed"), description: mine.reason });
  }, [mine, busy, queryClient, flag, t]);

  return (
    <Button size="sm" variant="secondary" onClick={() => scan.mutate()} loading={scan.isPending || busy}>
      {t("scan.pane.run")}
    </Button>
  );
}
