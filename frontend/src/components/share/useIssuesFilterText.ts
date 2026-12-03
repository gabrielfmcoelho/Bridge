import { useLocale } from "@/contexts/LocaleContext";
import { getStatusLabels } from "@/components/issues/issueStatus";
import { issuesFilterSummary, parseIssuesFilter } from "@/lib/shareBundles";

/** A backlog item's filter in words, from its selector: "A Fazer, Em Progresso · com responsáveis". */
export function useIssuesFilterText(): (selector?: string) => string {
  const { t } = useLocale();
  return (selector) => issuesFilterSummary(parseIssuesFilter(selector), getStatusLabels(t), t("shares.backlog.withAssignees"));
}
