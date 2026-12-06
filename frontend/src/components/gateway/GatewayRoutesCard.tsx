"use client";

import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { gatewayAPI } from "@/lib/api";
import { useLocale } from "@/contexts/LocaleContext";
import SectionCard from "@/components/ui/SectionCard";
import Lozenge, { type LozengeAppearance } from "@/components/ui/Lozenge";
import { ListRow, RowList } from "@/components/ui/RowList";
import { exposure, modeTone, type Tone } from "@/app/atlas/gateway/_components/gatewayModel";

const TONE_LOZENGE: Record<Tone, LozengeAppearance> = { success: "success", info: "inprogress", warning: "moved", accent: "new" };

/** The gateway routes that front this API: path, mode, exposure and the service
 *  each forwards to. Renders nothing when no route (or no gateway) is visible. */
export default function GatewayRoutesCard({ apiId }: { apiId: number }) {
  const { t } = useLocale();
  const { data: routes = [] } = useQuery({ queryKey: ["gateway", "routes", apiId], queryFn: () => gatewayAPI.routesForApi(apiId), retry: false });
  if (routes.length === 0) return null;
  return (
    <SectionCard title={t("gateway.card.title")} count={routes.length} body="flush">
      <RowList>
        {routes.map((r, i) => {
          const svc = r.links.find((l) => l.target_service_id);
          return (
            <ListRow key={`${r.id}-${i}`}>
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1 min-w-0 text-sm">
                <span className="font-mono text-[var(--text-primary)] break-all">{r.path || "/"}</span>
                <Lozenge appearance={TONE_LOZENGE[modeTone(r.mode)]}>{t(`gateway.mode.${r.mode}`)}</Lozenge>
                <span className="text-xs text-[var(--text-secondary)]">{t(`gateway.exposure.${exposure(r)}`)}</span>
                {svc && (
                  <Link href={`/services/${svc.target_service_id}`} className="text-xs text-[var(--accent)] hover:underline">{svc.target_service_name}</Link>
                )}
              </div>
            </ListRow>
          );
        })}
      </RowList>
    </SectionCard>
  );
}
