"use client";

import { useId, useState } from "react";
import { useLocale } from "@/contexts/LocaleContext";
import SectionCard from "@/components/ui/SectionCard";
import SectionHeading from "@/components/ui/SectionHeading";
import { RowList } from "@/components/ui/RowList";
import Lozenge from "@/components/ui/Lozenge";
import StatusAlert from "@/components/ui/StatusAlert";
import Icon from "@/components/ui/Icon";
import { SafeMarkdownContent } from "@/components/ui/MarkdownEditor";
import { getStatusLabels } from "@/components/issues/issueStatus";
import { PRIORITY_DOT_COLOR } from "@/lib/alert-colors";
import { ICON_PATHS, NAV_ICONS } from "@/lib/icon-paths";
import { groupBacklog, localDay } from "@/lib/shareBundles";
import type { BundleBacklog, BundleIssue } from "@/lib/types";

// Everything here also runs on the public /share page: no authenticated call,
// and the description (markdown a person wrote) only through SafeMarkdownContent.

function IssueRow({ issue }: { issue: BundleIssue }) {
  const { t, formatDate } = useLocale();
  const [open, setOpen] = useState(false);
  const panel = useId();
  const hasText = issue.description.trim() !== "";
  const row = "flex w-full items-start gap-3 px-5 py-2.5 text-left";
  const content = (
    <>
      <Icon
        path={ICON_PATHS.chevronRight}
        className={`w-3.5 h-3.5 mt-1 text-[var(--text-muted)] transition-transform duration-150 ${open ? "rotate-90" : ""} ${hasText ? "" : "invisible"}`}
      />
      <span className="shrink-0 font-mono text-xs leading-5 text-[var(--text-muted)]">#{issue.id}</span>
      <span className="min-w-0 flex-1">
        <span className="block text-sm break-words text-[var(--text-primary)]">{issue.title}</span>
        <span className="flex flex-wrap gap-x-3 text-xs text-[var(--text-muted)]">
          {issue.expected_end_date && <span>{t("share.backlog.due", { date: formatDate(localDay(issue.expected_end_date)) })}</span>}
          {issue.start_date && <span>{t("share.backlog.started", { date: formatDate(localDay(issue.start_date)) })}</span>}
          {issue.end_date && <span>{t("share.backlog.finished", { date: formatDate(localDay(issue.end_date)) })}</span>}
          <span>{t("share.backlog.updated", { date: formatDate(issue.updated_at) })}</span>
          {!!issue.assignees?.length && <span>{t("share.backlog.assignees", { names: issue.assignees.join(", ") })}</span>}
          {!hasText && <span>{t("share.backlog.noDescription")}</span>}
        </span>
      </span>
      <Lozenge className="shrink-0">
        <span aria-hidden className={`w-2 h-2 rounded-full ${PRIORITY_DOT_COLOR[issue.priority] ?? PRIORITY_DOT_COLOR.medium}`} />
        <span className="sr-only">{t("common.priority")}: </span>
        {t(`issue.${issue.priority}`)}
      </Lozenge>
    </>
  );
  // Nothing to open: the row says so instead of expanding to an empty panel.
  if (!hasText) return <div className={row}>{content}</div>;
  return (
    <div>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={open ? panel : undefined}
        onClick={() => setOpen((v) => !v)}
        className={`${row} cursor-pointer hover:bg-[var(--bg-elevated)] transition-colors duration-100`}
      >
        {content}
      </button>
      {open && (
        <div id={panel} className="pb-4 pl-12 pr-5">
          <SafeMarkdownContent content={issue.description} />
        </div>
      )}
    </div>
  );
}

/**
 * One project's backlog as a share link shows it: the board's items by status,
 * what is moving first, each row opening its description (the item's
 * specification). Read-only. The guest page's Backlog tab and the owner's
 * preview both render this, so the preview is what the guest reads.
 */
export default function ShareBacklog({ backlog }: { backlog: BundleBacklog }) {
  const { t } = useLocale();
  const statusLabel = getStatusLabels(t);
  return (
    <SectionCard
      title={backlog.project}
      icon={NAV_ICONS.ListChecks}
      count={backlog.issues.length}
      description={t("share.backlog.asOfNow")}
      body="flush"
      empty={backlog.issues.length === 0 ? t("share.backlog.empty") : undefined}
    >
      {backlog.truncated && (
        <div className="px-5 pt-4">
          <StatusAlert variant="warning">{t("share.backlog.truncated")}</StatusAlert>
        </div>
      )}
      {groupBacklog(backlog.issues).map((g) => (
        <section key={g.status}>
          <SectionHeading as="h3" count={g.issues.length} className="px-5 pt-4">{statusLabel[g.status]}</SectionHeading>
          <RowList>
            {g.issues.map((issue) => <IssueRow key={issue.id} issue={issue} />)}
          </RowList>
        </section>
      ))}
    </SectionCard>
  );
}
