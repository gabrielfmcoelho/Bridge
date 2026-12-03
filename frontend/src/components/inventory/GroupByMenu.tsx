"use client";

import ToolbarSelect from "@/components/ui/ToolbarSelect";
import { ICON_PATHS } from "@/lib/icon-paths";
import { useLocale } from "@/contexts/LocaleContext";
import type { GroupBy } from "@/lib/grouping";

/** Toolbar choice of what a list is grouped by: a related entity or a field
 *  of the item ("" = none). */
export default function GroupByMenu({
  options,
  value,
  onChange,
}: {
  options: GroupBy[];
  value: GroupBy | "";
  onChange: (v: GroupBy | "") => void;
}) {
  const { t } = useLocale();
  const title = t("inventory.groupBy.title");
  return (
    <ToolbarSelect<GroupBy | "">
      name={title}
      icon={ICON_PATHS.lanes}
      value={value}
      onChange={onChange}
      options={(["", ...options] as (GroupBy | "")[]).map((o) => ({ value: o, label: t(o ? `inventory.groupBy.${o}` : "inventory.groupBy.none") }))}
      labelFor={(o) => (o.value ? `${title}: ${o.label}` : title)}
    />
  );
}
