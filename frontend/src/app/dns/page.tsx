"use client";

import { useState, useMemo, useCallback, useEffect, useRef } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { dnsAPI, coolifyAPI } from "@/lib/api";
import { useLocale } from "@/contexts/LocaleContext";
import { useFlag } from "@/contexts/FlagContext";
import { useAuth } from "@/contexts/AuthContext";
import { useOpenOnParam } from "@/hooks/useOpenOnParam";
import { useExportCSV } from "@/hooks/useExportCSV";
import { useInventoryFilters } from "@/hooks/useInventoryFilters";
import { usePageTab } from "@/hooks/usePageTab";
import { ICON_PATHS } from "@/lib/icon-paths";
import PageShell from "@/components/layout/PageShell";
import Button from "@/components/ui/Button";
import Drawer from "@/components/ui/Drawer";
import ListToolbar from "@/components/ui/ListToolbar";
import TrashButton from "@/components/inventory/TrashDrawer";
import ToolbarActionButton from "@/components/ui/ToolbarActionButton";
import SearchBadge from "@/components/ui/SearchBadge";
import SectionHeading from "@/components/ui/SectionHeading";
import Icon from "@/components/ui/Icon";
import DropdownMenu, { DropdownMenuGroup, DropdownMenuItem } from "@/components/ui/DropdownMenu";
import InventoryOverview from "@/components/inventory/InventoryOverview";
import InsightKpis from "@/components/inventory/InsightKpis";
import PageHeader from "@/components/ui/PageHeader";
import InventoryContent from "@/components/inventory/InventoryContent";
import DnsCard from "./_components/DnsCard";
import DnsTableView from "./_components/DnsTableView";
import ProxyAliasesDrawer from "./_components/ProxyAliasesDrawer";
import GroupByMenu from "@/components/inventory/GroupByMenu";
import { useRelationGroups } from "@/hooks/useRelationGroups";
import { groupByValue } from "@/lib/grouping";
import DnsDashboard from "./_components/DnsDashboard";
import { dnsInsights, DEFAULT_DNS_INSIGHTS } from "./_components/dnsInsights";
import InventoryFAB from "@/components/inventory/InventoryFAB";
import DnsForm from "./DnsForm";
import DnsFilterDrawer, { emptyFilters, type DNSFilters } from "./FilterDrawer";
import { matchesCertFilter, compareCertExpiry, certState } from "@/lib/dnsCert";
import type { DNSRecord } from "@/lib/types";

export default function DNSPage() {
  const { t } = useLocale();
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const flag = useFlag();

  const { search, setSearch, filters, setFilters, viewMode, setViewMode, sort, setSort, activeFilterCount, groupBy, setGroupBy } =
    useInventoryFilters<DNSFilters>({ storageKey: "dns", emptyFilters, defaultSort: { field: "domain", direction: "asc" } });

  const [showForm, setShowForm] = useState(false);
  const [formSubHeader, setFormSubHeader] = useState<React.ReactNode>(null);
  const [formFooter, setFormFooter] = useState<React.ReactNode>(null);
  const [showFilters, setShowFilters] = useState(false);
  const [showProxies, setShowProxies] = useState(false);
  const [tablePage, setTablePage] = useState(1);
  const [pageTab, selectTab] = usePageTab();
  const [visibleCount, setVisibleCount] = useState(24);
  const loadMoreRef = useRef<HTMLDivElement>(null);

  const canEdit = user?.role === "admin" || user?.role === "editor";
  const isAdmin = user?.role === "admin";

  const { data: allRecords = [], isLoading } = useQuery({
    queryKey: ["dns"],
    queryFn: dnsAPI.list,
  });

  // Table view drives REAL server-side filtering+sort+pagination (one page at a
  // time). Enabled only in table mode; KPIs use allRecords; cards/export use filteredAndSorted.
  const tableQuery = useQuery({
    queryKey: ["dns-table", search, filters, sort, tablePage],
    // Grouped, the table shows every (filtered) row per group from the full list.
    enabled: viewMode === "table" && !groupBy,
    queryFn: () => {
      const params: Record<string, string> = {};
      if (search) params.search = search;
      if (filters.situacao) params.situacao = filters.situacao;
      if (filters.tag) params.tag = filters.tag;
      if (filters.responsavel) params.responsavel = filters.responsavel;
      if (filters.has_https) params.has_https = filters.has_https;
      if (filters.has_hosts) params.has_hosts = filters.has_hosts;
      if (filters.has_services) params.has_services = filters.has_services;
      if (filters.cert) params.cert = filters.cert;
      if (filters.proxy) params.proxy = filters.proxy;
      params.sort_by = sort.field;
      params.sort_dir = sort.direction;
      params.page = String(tablePage);
      params.per_page = "20";
      return dnsAPI.listPaginated(params);
    },
  });
  const tableRecords = tableQuery.data?.data ?? [];
  const tableTotal = tableQuery.data?.meta.total ?? 0;

  useEffect(() => { setTablePage(1); setVisibleCount(24); }, [search, filters, sort]);

  const filteredAndSorted = useMemo(() => {
    let result = [...allRecords];
    if (search) {
      const s = search.toLowerCase();
      result = result.filter(d => d.domain.toLowerCase().includes(s) || d.main_responsavel_name?.toLowerCase().includes(s));
    }
    if (filters.situacao) result = result.filter(d => d.situacao === filters.situacao);
    if (filters.tag) result = result.filter(d => d.tags?.includes(filters.tag));
    if (filters.responsavel) result = result.filter(d => d.main_responsavel_name === filters.responsavel);
    if (filters.has_https === "yes") result = result.filter(d => d.has_https);
    else if (filters.has_https === "no") result = result.filter(d => !d.has_https);
    if (filters.has_hosts) result = result.filter(d => !!d.host_ids?.length === (filters.has_hosts === "yes"));
    if (filters.has_services) result = result.filter(d => !!d.services_count === (filters.has_services === "yes"));
    if (filters.cert) result = result.filter(d => matchesCertFilter(d, filters.cert));
    if (filters.proxy) result = result.filter(d => (d.proxy || "none") === filters.proxy);

    result.sort((a, b) => {
      let cmp = 0;
      switch (sort.field) {
        case "situacao": cmp = a.situacao.localeCompare(b.situacao); break;
        case "responsavel": cmp = (a.main_responsavel_name || "").localeCompare(b.main_responsavel_name || ""); break;
        case "proxy": cmp = (a.proxy || "").localeCompare(b.proxy || ""); break;
        case "cert_expires_at": return compareCertExpiry(a, b, sort.direction); // nulls last both ways
        default: cmp = a.domain.localeCompare(b.domain);
      }
      return sort.direction === "desc" ? -cmp : cmp;
    });
    return result;
  }, [allRecords, search, filters, sort]);
  const grouping = useRelationGroups("dns", groupBy, filteredAndSorted);
  // Proxy is a field of the record, not a relation: grouped here, aliases by
  // name, then sslip.io, "Outros" and the records with no target.
  const groups = useMemo(() => (groupBy === "proxy"
    ? groupByValue(filteredAndSorted, (d) => d.proxy || "", (k) => (k === "outros" ? t("dns.proxyOther") : k || t("dns.proxyNone")), ["sslip.io", "outros", ""])
    : grouping.groups), [groupBy, filteredAndSorted, grouping.groups, t]);

  // Background jobs report through flags, so the list doesn't jump.
  const refresh = () => {
    queryClient.invalidateQueries({ queryKey: ["dns"] });
    queryClient.invalidateQueries({ queryKey: ["dns-table"] });
  };
  const scanMutation = useMutation({
    mutationFn: dnsAPI.scanCerts,
    onMutate: () => flag({ appearance: "info", title: t("dns.scanCertsRunning") }),
    onSuccess: (d) => {
      refresh();
      flag({ appearance: "success", title: t("dns.scanCerts"), description: t("dns.certScanDone", { observed: String(d.observed), online: String(d.online), scanned: String(d.scanned), ok: String(d.ok), failed: String(d.failed) }) });
    },
    onError: (err) => flag({ appearance: "error", title: t("dns.scanCerts"), description: err.message }),
  });

  const syncMutation = useMutation({
    mutationFn: coolifyAPI.syncDNS,
    onMutate: () => flag({ appearance: "info", title: t("dns.syncCoolifyRunning") }),
    onSuccess: (d) => {
      refresh();
      flag({
        appearance: "success",
        title: t("dns.syncCoolify"),
        description: t("dns.coolifySyncDone", { found: String(d.found), created: String(d.created), links_added: String(d.links_added), no_host: String(d.no_host) }),
      });
    },
    onError: (err) => flag({ appearance: "error", title: t("dns.syncCoolify"), description: err.message }),
  });

  const exportCSV = useExportCSV(
    filteredAndSorted,
    [
      { key: "domain", header: "domain" },
      { key: "has_https", header: "has_https", transform: (d) => d.has_https ? "yes" : "no" },
      { key: "cert_expires_at", header: "cert_expires_at" },
      { key: "situacao", header: "situacao" },
      { key: "proxy", header: "proxy" },
      { key: "ext_target", header: "ext_target" },
      { key: "obs_target", header: "obs_target" },
      { key: "responsavel", header: "responsavel" },
      { key: "observacoes", header: "observacoes" },
      { key: "tags", header: "tags", transform: (d) => ((d as unknown as DNSRecord).tags || []).join("; ") },
    ],
    "dns_export",
  );

  // Whole-inventory jobs sit behind one menu (and the phone FAB), as on hosts.
  const bulkActions = [
    ...(canEdit && allRecords.length > 0 ? [
      { label: t("dns.scanCerts"), icon: ICON_PATHS.scan, color: "var(--accent)", onClick: () => scanMutation.mutate(), disabled: scanMutation.isPending, group: "ops" },
    ] : []),
    ...(isAdmin ? [
      { label: t("dns.syncCoolify"), icon: ICON_PATHS.refresh, color: "var(--info)", onClick: () => syncMutation.mutate(), disabled: syncMutation.isPending, group: "sync" },
      { label: t("dns.proxyAliases"), icon: ICON_PATHS.gear, color: "var(--accent)", onClick: () => setShowProxies(true), disabled: false, group: "config" },
    ] : []),
  ];

  const openCreate = useCallback(() => setShowForm(true), []);
  useOpenOnParam("new", openCreate, canEdit);

  return (
    <PageShell>
      <PageHeader
        title={t("dns.title")}
        description={t("dns.pageDescription")}
        addLabel={canEdit ? t("dns.addDns") : undefined}
        onAdd={canEdit ? openCreate : undefined}
        hideAddOnPhone
        controlsKey="dns"
        controlsBadge={activeFilterCount}
        tabs={{
          idBase: "dns",
          label: t("dns.title"),
          active: pageTab,
          onChange: selectTab,
          items: [
            { key: "overview", label: t("inventory.view.overview"), icon: ICON_PATHS.viewCards },
            { key: "dashboard", label: t("inventory.view.dashboard"), icon: ICON_PATHS.layoutGrid },
          ],
        }}
        controls={
          <ListToolbar
            viewMode={viewMode}
            onViewModeChange={setViewMode}
            search={search}
            onSearchChange={setSearch}
            onFilterClick={() => setShowFilters(true)}
            activeFilterCount={activeFilterCount}
            searchPlaceholder={t("common.search")}
            actions={
              <>
                {allRecords.length > 0 && (
                  <GroupByMenu options={["proxy", "host", "service", "project", "contact", "entidade"]} value={groupBy} onChange={setGroupBy} />
                )}
                {bulkActions.length > 0 && (
                  <DropdownMenu trigger={<ToolbarActionButton icon={ICON_PATHS.bolt} label={t("host.bulkActions")} hideLabel="md" />}>
                    {(["ops", "sync", "config"] as const).map((g) => {
                      const items = bulkActions.filter((a) => a.group === g);
                      return items.length > 0 && (
                        <DropdownMenuGroup key={g} title={g === "ops" ? t("host.bulkGroupOps") : g === "sync" ? t("host.bulkGroupSync") : t("dns.proxy")}>
                          {items.map((a) => (
                            <DropdownMenuItem key={a.label} onClick={a.onClick} disabled={a.disabled} className="whitespace-nowrap"
                              elemBefore={<Icon path={a.icon} className="w-4 h-4" style={{ color: a.color }} />}>
                              {a.label}
                            </DropdownMenuItem>
                          ))}
                        </DropdownMenuGroup>
                      );
                    })}
                  </DropdownMenu>
                )}
                {allRecords.length > 0 && <ToolbarActionButton icon={ICON_PATHS.exportDoc} label={t("common.export")} onClick={exportCSV} hideLabel="md" />}
                <TrashButton title={t("trash.title", { module: t("nav.dns") })} source={{
                  key: ["dns-trash"], fetch: dnsAPI.trash, restore: dnsAPI.restore, invalidate: [["dns"], ["dns-table"]],
                  label: (d) => d.domain, meta: (d) => d.situacao,
                }} />
              </>
            }
          />
        }
      >
        {pageTab === "overview" ? (
          <InventoryOverview kpis={!isLoading && <InsightKpis layout="list" insights={dnsInsights(allRecords, t, certState)} defaults={DEFAULT_DNS_INSIGHTS} storageKey="dns_kpis" filters={filters} onFiltersChange={setFilters} />}>
            <SearchBadge search={search} onClear={() => setSearch("")} />
            {!isLoading && allRecords.length > 0 && <SectionHeading>{t("dns.listing")}</SectionHeading>}
            <InventoryContent
              columns={3}
              isLoading={grouping.isLoading || (viewMode === "table" && !groupBy ? tableQuery.isLoading : isLoading)}
              items={viewMode === "table" && !groupBy ? tableRecords : filteredAndSorted}
              groups={groups}
              viewMode={viewMode}
              emptyIcon="globe"
              emptyTitle={t("common.noResults")}
              emptyDescription={search || activeFilterCount ? t("host.emptyStateFilter") : t("dns.emptyStateAdd")}
              emptyAction={canEdit && !search && !activeFilterCount ? <Button size="sm" onClick={openCreate}>+ {t("dns.addDns")}</Button> : undefined}
              renderCard={(dns) => <DnsCard dns={dns} />}
              renderTable={(items) => <DnsTableView records={items} total={groupBy ? undefined : tableTotal} tablePage={tablePage} onPageChange={setTablePage} sort={sort} onSortChange={setSort} t={t} />}
              visibleCount={visibleCount}
              loadMoreRef={loadMoreRef}
              onLoadMore={() => setVisibleCount((c) => c + 24)}
              loadingMoreLabel={t("common.loadingMore")}
              loadMoreLabel={t("common.loadMore")}
            />
          </InventoryOverview>
        ) : (
          <DnsDashboard
            records={allRecords}
            filters={filters}
            onApplyFilter={(f) => { setFilters({ ...filters, ...f }); selectTab("overview"); }}
          />
        )}
      </PageHeader>

      <Drawer open={showForm} onClose={() => setShowForm(false)} title={t("dns.addDns")} subHeader={formSubHeader} footer={formFooter}>
        <DnsForm
          initial={null}
          onClose={() => setShowForm(false)}
          onSubHeaderChange={setFormSubHeader}
          onFooterChange={setFormFooter}
          onSuccess={() => { setShowForm(false); queryClient.invalidateQueries({ queryKey: ["dns"] }); }}
        />
      </Drawer>

      <DnsFilterDrawer
        open={showFilters}
        onClose={() => setShowFilters(false)}
        filters={filters}
        onFiltersChange={setFilters}
        sort={sort}
        onSortChange={setSort}
        search={search}
        onSearchChange={setSearch}
      />

      <ProxyAliasesDrawer open={showProxies} onClose={() => setShowProxies(false)} />

      <InventoryFAB
        canEdit={canEdit}
        hasItems={allRecords.length > 0}
        activeFilterCount={activeFilterCount}
        onAdd={openCreate}
        onFilter={() => setShowFilters(true)}
        onExport={exportCSV}
        addLabel={t("dns.addDns")}
        extraActions={bulkActions.length > 0 ? bulkActions.map(({ label, icon, color, onClick }) => ({ label, icon, color, onClick })) : undefined}
      />
    </PageShell>
  );
}
