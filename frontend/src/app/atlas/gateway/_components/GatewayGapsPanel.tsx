"use client";

import { useQuery } from "@tanstack/react-query";
import { gatewayAPI } from "@/lib/api";
import type { Gateway } from "@/lib/types";
import { useLocale } from "@/contexts/LocaleContext";
import SectionCard from "@/components/ui/SectionCard";
import StatusAlert from "@/components/ui/StatusAlert";
import { SkeletonTable } from "@/components/ui/Skeleton";
import { ListRow, RowList, RowText } from "@/components/ui/RowList";
import GatewayRoutesTable from "./GatewayRoutesTable";
import { gapsReliable } from "./gatewayModel";

/** Lacunas: catalog APIs no route fronts, routes no catalog API matches, and
 *  routes made by hand. The first list is only as good as the route reading:
 *  with no gateway, or one whose routes weren't read, every API lands in it. */
export default function GatewayGapsPanel({ gateways }: { gateways: Gateway[] }) {
  const { t } = useLocale();
  const { data, isLoading, isError, error } = useQuery({ queryKey: ["gateway", "gaps"], queryFn: gatewayAPI.gaps });

  if (isLoading) return <SkeletonTable rows={6} />;
  if (isError || !data) return <StatusAlert variant="error">{error?.message}</StatusAlert>;

  const apis = data.apis_not_behind;
  return (
    <div className="space-y-6">
      {!gapsReliable(gateways) && (
        <StatusAlert variant="warning">{gateways.length === 0 ? t("gateway.gaps.noGateway") : t("gateway.gaps.unreliable")}</StatusAlert>
      )}
      <SectionCard title={t("gateway.gaps.apisNotBehind")} description={t("gateway.gaps.apisNotBehindHint")} count={apis.length}
        body="flush" empty={apis.length ? undefined : t("gateway.gaps.apisNotBehindEmpty")}>
        <RowList>
          {apis.map((a) => (
            <ListRow key={a.id} href={`/atlas/apis/${a.id}`}>
              <RowText title={a.name} meta={a.base_url ? <span className="font-mono truncate">{a.base_url}</span> : undefined} />
            </ListRow>
          ))}
        </RowList>
      </SectionCard>
      <SectionCard title={t("gateway.gaps.withoutApi")} description={t("gateway.gaps.withoutApiHint")} count={data.routes_without_api.length}
        body="flush" empty={data.routes_without_api.length ? undefined : t("gateway.gaps.withoutApiEmpty")}>
        <GatewayRoutesTable routes={data.routes_without_api} />
      </SectionCard>
      <SectionCard title={t("gateway.gaps.handMade")} description={t("gateway.gaps.handMadeHint")} count={data.hand_made.length}
        body="flush" empty={data.hand_made.length ? undefined : t("gateway.gaps.handMadeEmpty")}>
        <GatewayRoutesTable routes={data.hand_made} />
      </SectionCard>
    </div>
  );
}
