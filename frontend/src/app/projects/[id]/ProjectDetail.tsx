"use client";

import { useState, type ReactNode } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { useRouter, useSearchParams } from "next/navigation";
import { ApiError, projectsAPI, issuesAPI, integrationsAPI, hostsAPI, dnsAPI, projectEmbedsAPI } from "@/lib/api";
import { useLocale } from "@/contexts/LocaleContext";
import { useAuth } from "@/contexts/AuthContext";
import { useEntityGraph } from "@/hooks/useEntityGraph";
import PageShell from "@/components/layout/PageShell";
import SituacaoText from "@/components/ui/SituacaoText";
import CardIndicator from "@/components/inventory/CardIndicator";
import Drawer from "@/components/ui/Drawer";
import PageHeader from "@/components/ui/PageHeader";
import { Skeleton } from "@/components/ui/Skeleton";
import Button from "@/components/ui/Button";
import EmptyState from "@/components/ui/EmptyState";
import DetailSplit from "@/components/detail/DetailSplit";
import TopologyPane from "@/components/detail/TopologyPane";
import RelationsCard, { hostsGroup, dnsGroup, servicesGroup } from "@/components/detail/RelationsCard";
import IssuesBoard from "@/components/issues/IssuesBoard";
import ShareBacklogDrawer from "@/components/share/ShareBacklogDrawer";
import ShareTopologyDrawer from "@/components/share/ShareTopologyDrawer";
import Icon from "@/components/ui/Icon";
import { useFlag } from "@/contexts/FlagContext";
import ProjectForm from "../ProjectForm";
import ProjectProfile from "./_components/ProjectProfile";
import ProjectGestorLinks from "./_components/ProjectGestorLinks";
import ProjectServices from "./_components/ProjectServices";
import ProjectAiAnalysis from "./_components/ProjectAiAnalysis";
import CommitsTab from "./_components/CommitsTab";
import WikiTab from "./_components/WikiTab";
import ChamadosTab from "./_components/ChamadosTab";
import ProjectReleases from "./_components/ProjectReleases";
import ProjectEmbeds, { projectEmbedsKey } from "./_components/ProjectEmbeds";
import ProjectSecretsTab from "./_components/ProjectSecretsTab";
import ProjectApisTab from "./_components/ProjectApisTab";
import ProjectDatabasesTab from "./_components/ProjectDatabasesTab";
import ProjectSheetsTab, { projectSharesQuery } from "./_components/ProjectSheetsTab";
import { linkedDatabasesQuery } from "@/app/atlas/databases/_components/LinkedDatabasesCard";
import { linkedApisQuery } from "@/app/atlas/apis/_components/LinkedApisCard";
import { ICON_PATHS, NAV_ICONS } from "@/lib/icon-paths";
import EntityVulnsTab, { useEntityVulnCount } from "@/components/vulns/EntityVulnsTab";

type TabKey = "overview" | "topology" | "issues" | "vulns" | "releases" | "commits" | "wiki" | "chamados" | "observability" | "secrets" | "apis" | "databases" | "planilhas";

export default function ProjectDetail({ id }: { id: number }) {
  const { t } = useLocale();
  const { user } = useAuth();
  const router = useRouter();
  const queryClient = useQueryClient();
  const flag = useFlag();
  const canEdit = user?.role === "admin" || user?.role === "editor";
  const isAdmin = user?.role === "admin";

  // ?tab=<key> (the "file received" email links ?tab=planilhas) opens that tab once it is in
  // the list, as on the host page; the param is dropped when the user picks a tab.
  const tabParam = useSearchParams().get("tab");
  const [activeTab, setActiveTab] = useState<TabKey>("overview");
  const [openedFor, setOpenedFor] = useState<string | null>(null);
  const selectTab = (k: TabKey) => {
    setActiveTab(k);
    if (tabParam) router.replace(`/projects/${id}`, { scroll: false });
  };
  const [showEditDrawer, setShowEditDrawer] = useState(false);
  const [sharingBacklog, setSharingBacklog] = useState(false);
  const [sharingTopology, setSharingTopology] = useState(false);
  const [formSubHeader, setFormSubHeader] = useState<ReactNode>(null);
  const [formFooter, setFormFooter] = useState<React.ReactNode>(null);

  // -- Data queries --
  // No retry: a 404 (missing or not visible) should say so at once.
  const { data, isLoading } = useQuery({ queryKey: ["project", id], queryFn: () => projectsAPI.get(id), retry: false });
  // The project_id list: entity issues plus older ones tied only by project_id.
  // Same key IssuesBoard uses, so the badge and the board share one fetch.
  const fetchIssues = () => issuesAPI.listByProject(id);
  const { data: issues = [] } = useQuery({ queryKey: ["issues", "project", id], queryFn: fetchIssues, enabled: !!data });
  const { graph, loading: graphLoading } = useEntityGraph(data ? `project-${id}` : undefined, activeTab === "topology");
  // Names for the relation rows (cached from the inventory pages).
  const { data: allHosts = [] } = useQuery({ queryKey: ["hosts"], queryFn: () => hostsAPI.list(), enabled: activeTab === "topology" });
  const { data: allDns = [] } = useQuery({ queryKey: ["dns"], queryFn: dnsAPI.list, enabled: activeTab === "topology" });
  // Viewers only get the Observabilidade tab when there's something in it.
  const { data: embeds = [] } = useQuery({ queryKey: projectEmbedsKey(id), queryFn: () => projectEmbedsAPI.list(id), enabled: !!data });
  const { data: linkedApis = [] } = useQuery({ ...linkedApisQuery({ project_id: id }), enabled: !!data });
  const { data: linkedDbs = [] } = useQuery({ ...linkedDatabasesQuery({ project_id: id }), enabled: !!data });
  // Planilhas: editors on the project's responsible side. The API answers 404 to
  // everyone else, and the tab is then not shown at all.
  const shares = useQuery({ ...projectSharesQuery(id), enabled: !!data && canEdit });
  const showSheets = canEdit && (shares.isSuccess || (shares.isError && !(shares.error instanceof ApiError && shares.error.status === 404)));

  // -- Mutations --
  const deleteMutation = useMutation({
    mutationFn: () => projectsAPI.delete(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["projects"] });
      router.push("/projects");
    },
    onError: (err) => flag({ appearance: "error", title: t("common.delete"), description: err instanceof Error ? err.message : t("form.saveFailed") }),
  });

  const { data: integrations } = useQuery({
    queryKey: ["integrations"],
    queryFn: integrationsAPI.get,
    retry: false,
    staleTime: 60_000,
  });
  const outlineEnabled = integrations?.outline?.outline_enabled === "true";
  const glpiEnabled = integrations?.glpi?.glpi_enabled === "true";
  const projectGlpiProfileID = data?.project?.glpi_token_id ?? null;

  const projectIssues = Array.isArray(issues) ? issues : [];
  const openIssues = projectIssues.filter((i) => !i.archived && i.status !== "done").length;
  const openVulns = useEntityVulnCount("project", data ? id : undefined);
  const tabs: { key: TabKey; label: string; icon: string; badge?: number }[] = [
    { key: "overview", label: t("host.tabOverview"), icon: ICON_PATHS.home },
    { key: "topology", label: t("host.tabTopology"), icon: ICON_PATHS.bolt },
    { key: "issues", label: t("host.tabTracking"), icon: ICON_PATHS.alert, badge: openIssues || undefined },
    { key: "vulns", label: t("vuln.tab"), icon: ICON_PATHS.shieldAlert, badge: openVulns || undefined },
    { key: "releases", label: t("release.title"), icon: NAV_ICONS.Rocket },
    { key: "commits", label: t("project.tab.commits"), icon: ICON_PATHS.code },
    ...(outlineEnabled ? [{ key: "wiki" as TabKey, label: t("project.tab.wiki"), icon: ICON_PATHS.document }] : []),
    ...(glpiEnabled ? [{ key: "chamados" as TabKey, label: t("nav.chamados"), icon: ICON_PATHS.clipboard }] : []),
    ...(canEdit || embeds.length > 0 ? [{ key: "observability" as TabKey, label: t("embed.title"), icon: ICON_PATHS.layoutGrid }] : []),
    { key: "secrets", label: t("project.tab.secrets"), icon: ICON_PATHS.lock },
    { key: "apis", label: t("nav.apis"), icon: ICON_PATHS.code, badge: linkedApis.length || undefined },
    { key: "databases", label: t("nav.databases"), icon: ICON_PATHS.database, badge: linkedDbs.length || undefined },
    ...(showSheets ? [{ key: "planilhas" as TabKey, label: t("project.tab.sheets"), icon: ICON_PATHS.viewTable }] : []),
  ];

  // A link's tab opens once it is in the list; one the caller can't see opens nothing.
  if (tabParam !== openedFor && (!tabParam || tabs.some((x) => x.key === tabParam))) {
    setOpenedFor(tabParam);
    if (tabParam) setActiveTab(tabParam as TabKey);
  }

  return (
    <PageShell>
      {isLoading ? (
        <div className="space-y-6">
          <Skeleton className="h-4 w-20" />
          <div className="flex justify-between">
            <div className="space-y-2"><Skeleton className="h-7 w-64" /><Skeleton className="h-4 w-24" /></div>
            <Skeleton className="h-6 w-20 rounded-full" />
          </div>
          <div className="h-40 skeleton rounded-[var(--radius-lg)]" />
        </div>
      ) : data ? (
        <div className="space-y-5">
          <PageHeader
            showEmptyDescription
            title={data.project.name}
            description={data.project.description || undefined}
            status={<SituacaoText situacao={data.project.situacao} />}
            indicators={<>
              <CardIndicator icon={ICON_PATHS.gear} count={data.services?.length ?? 0} color="warning" title={`${data.services?.length ?? 0} ${t("host.services").toLowerCase()}`} />
              <CardIndicator icon={ICON_PATHS.server} count={data.host_ids?.length ?? 0} color="info" title={`${data.host_ids?.length ?? 0} hosts`} />
              <CardIndicator icon={ICON_PATHS.globe} count={data.dns_ids?.length ?? 0} color="success" title={`${data.dns_ids?.length ?? 0} DNS`} />
              <CardIndicator icon={ICON_PATHS.clipboard} count={openIssues} color="accent" title={t("project.openIssues", { count: String(openIssues) })} />
            </>}
            onEdit={canEdit ? () => setShowEditDrawer(true) : undefined}
            onDelete={isAdmin ? () => deleteMutation.mutate() : undefined}
            deleteConfirmMessage={`${t("confirm.deleteTitle", { name: `"${data.project.name}"` })} ${t("confirm.cannotUndo")}`}
            tabs={{
              idBase: "project",
              label: data.project.name,
              active: activeTab,
              onChange: (key) => selectTab(key as TabKey),
              panelClassName: "animate-fade-in",
              items: tabs,
            }}
          >
            {activeTab === "overview" && (
              <DetailSplit profile={<ProjectProfile project={data.project} tags={data.tags || []} responsaveis={data.responsaveis || []} onEditResponsaveis={canEdit ? () => setShowEditDrawer(true) : undefined} />}>
                <ProjectAiAnalysis projectId={id} />
                <ProjectServices services={data.services || []} />
                <ProjectGestorLinks links={data.gestor_links || []} />
              </DetailSplit>
            )}
            {activeTab === "topology" && (() => {
              const groups = [
                servicesGroup(data.services || [], t),
                hostsGroup(allHosts.filter((h) => data.host_ids?.includes(h.id)), t),
                dnsGroup(allDns.filter((d) => data.dns_ids?.includes(d.id)), t),
              ];
              return (
                <div className="space-y-3">
                  {/* Anyone who sees the project may put its topology on a share link. */}
                  <div className="flex justify-end">
                    <Button variant="ghost" size="sm" aria-label={t("shares.topology.share")} onClick={() => setSharingTopology(true)}>
                      <Icon path={ICON_PATHS.share} className="w-3.5 h-3.5" />
                      <span className="hidden sm:inline">{t("shares.topology.share")}</span>
                    </Button>
                  </div>
                  <TopologyPane graph={graph} loading={graphLoading} t={t}
                    hasRelations={groups.some((g) => g.rows.length > 0)}
                    relations={<RelationsCard groups={groups} t={t} />} />
                </div>
              );
            })()}
            {activeTab === "issues" && (
              <IssuesBoard entityType="project" entityId={id} canEdit={canEdit} fetcher={fetchIssues} controls={
                // Anyone who sees the board may put it on a share link.
                <Button variant="ghost" size="sm" aria-label={t("shares.backlog.share")} onClick={() => setSharingBacklog(true)}>
                  <Icon path={ICON_PATHS.share} className="w-3.5 h-3.5" />
                  <span className="hidden sm:inline">{t("shares.backlog.share")}</span>
                </Button>
              } />
            )}
            {activeTab === "vulns" && <EntityVulnsTab entityType="project" entityId={id} />}
            {activeTab === "releases" && <ProjectReleases projectId={id} canEdit={canEdit} canDelete={isAdmin} />}
            {activeTab === "commits" && <CommitsTab projectId={id} />}
            {activeTab === "wiki" && outlineEnabled && <WikiTab projectId={id} canEdit={canEdit} />}
            {activeTab === "chamados" && glpiEnabled && data && (
              <ChamadosTab
                projectId={id}
                projectName={data.project.name}
                profileID={projectGlpiProfileID}
                canEdit={canEdit}
              />
            )}
            {activeTab === "observability" && <ProjectEmbeds projectId={id} canEdit={canEdit} />}
            {activeTab === "secrets" && <ProjectSecretsTab projectId={id} services={data.services || []} canEdit={canEdit} />}
            {activeTab === "apis" && <ProjectApisTab projectId={id} canEdit={canEdit} />}
            {activeTab === "databases" && <ProjectDatabasesTab projectId={id} canEdit={canEdit} />}
            {activeTab === "planilhas" && showSheets && <ProjectSheetsTab projectId={id} projectName={data.project.name} />}
          </PageHeader>

          <Drawer
            open={showEditDrawer}
            onClose={() => setShowEditDrawer(false)}
            title={t("form.editTitle", { name: data.project.name })}
            subHeader={formSubHeader}
            footer={formFooter}
          >
            <ProjectForm
              initial={data.project}
              initialGrants={data.entidades}
              initialTags={data.tags}
              initialResponsaveis={data.responsaveis}
              initialServiceIds={(data.services ?? []).map((s) => s.id)}
              initialHostIds={data.direct_host_ids}
              initialDnsIds={data.direct_dns_ids}
              initialCoolifyLinks={data.coolify_links}
              initialGestorLinks={data.gestor_links}
              onClose={() => setShowEditDrawer(false)}
              onSubHeaderChange={setFormSubHeader}
              onFooterChange={setFormFooter}
              onSuccess={() => {
                setShowEditDrawer(false);
                queryClient.invalidateQueries({ queryKey: ["project", id] });
                queryClient.invalidateQueries({ queryKey: ["projects"] });
                // Moving a service here changes it and the project it left.
                queryClient.invalidateQueries({ queryKey: ["services"] });
                queryClient.invalidateQueries({ queryKey: ["graph"] });
              }}
            />
          </Drawer>

          {sharingBacklog && <ShareBacklogDrawer projectId={id} projectName={data.project.name} onClose={() => setSharingBacklog(false)} />}
          {sharingTopology && <ShareTopologyDrawer projectId={id} projectName={data.project.name} onClose={() => setSharingTopology(false)} />}
        </div>
      ) : (
        <EmptyState icon="folder" title={t("project.notFound")} description={t("dns.notFoundDesc")}
          action={<Button size="sm" variant="secondary" onClick={() => router.push("/projects")}>{t("project.backToList")}</Button>} />
      )}
    </PageShell>
  );
}
