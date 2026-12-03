"use client";

import { useState } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import TopologyGraph from "@/components/graph/TopologyGraph";
import SectionHeading from "@/components/ui/SectionHeading";
import StatusAlert from "@/components/ui/StatusAlert";
import { useLocale } from "@/contexts/LocaleContext";
import type { BundleTopology } from "@/lib/types";

/**
 * A project's topology as a share link shows it: the graph the server chose,
 * read-only. Used by the guest page and by the owner's preview, so the two
 * render the same thing.
 */
export default function ShareTopology({ topology }: { topology: BundleTopology }) {
  const { t } = useLocale();
  // The graph's nodes look up app settings (situação options) through React
  // Query. A guest has no session, so this subtree gets a client that fetches
  // nothing: the nodes fall back to their defaults.
  const [offline] = useState(() => new QueryClient({ defaultOptions: { queries: { enabled: false } } }));
  return (
    <section>
      <SectionHeading as="h3" variant="rule" count={topology.nodes.length}>{topology.project}</SectionHeading>
      {topology.nodes.length <= 1 ? (
        <StatusAlert variant="info">{t("share.topology.empty")}</StatusAlert>
      ) : (
        <QueryClientProvider client={offline}>
          <TopologyGraph
            readOnly
            data={{ nodes: topology.nodes, edges: topology.edges }}
            className="w-full h-[60vh] min-h-[360px] rounded-[var(--radius-lg)] border border-[var(--border-subtle)] overflow-hidden"
          />
        </QueryClientProvider>
      )}
    </section>
  );
}
