"use client";

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocale } from "@/contexts/LocaleContext";
import { useFlag } from "@/contexts/FlagContext";
import { useConfirm } from "@/contexts/ConfirmContext";
import { routinesAPI, type RoutineSettings } from "@/lib/api";
import Card from "@/components/ui/Card";
import Input from "@/components/ui/Input";
import Checkbox from "@/components/ui/Checkbox";
import Button from "@/components/ui/Button";
import FormError from "@/components/ui/FormError";
import Field from "@/components/ui/Field";
import SectionHeading from "@/components/ui/SectionHeading";
import { Skeleton } from "@/components/ui/Skeleton";

/** Settings › Rotinas: the daily scans Bridge runs on its own — when, and
 *  which. The server runs them (internal/api/routines.go); off by default. */
export default function RoutinesTab() {
  const { data } = useQuery({ queryKey: ["settings", "routines"], queryFn: routinesAPI.get });
  // Mounted once loaded, so the form starts from the saved values.
  return <div className="space-y-6 max-w-2xl">{data ? <RoutinesForm saved={data} /> : <Skeleton className="h-48" />}</div>;
}

function RoutinesForm({ saved }: { saved: RoutineSettings }) {
  const { t } = useLocale();
  const flag = useFlag();
  const confirm = useConfirm();
  const qc = useQueryClient();
  const [enabled, setEnabled] = useState(saved.enabled);
  const [time, setTime] = useState(saved.time);
  const [timezone, setTimezone] = useState(saved.timezone);
  const [syncCoolify, setSyncCoolify] = useState(saved.sync_coolify);
  const [scanDNS, setScanDNS] = useState(saved.scan_dns);
  const [scanHosts, setScanHosts] = useState(saved.scan_hosts);

  const save = useMutation({
    mutationFn: () => routinesAPI.update({ enabled, time, timezone: timezone.trim(), sync_coolify: syncCoolify, scan_dns: scanDNS, scan_hosts: scanHosts }),
    onSuccess: (s) => {
      qc.setQueryData(["settings", "routines"], s);
      flag({ appearance: "success", title: t("settings.routines.saved") });
    },
  });
  const runNow = useMutation({
    mutationFn: routinesAPI.runNow,
    onSuccess: () => flag({ appearance: "info", title: t("settings.routines.started"), description: t("settings.routines.startedHint") }),
    onError: (e) => flag({ appearance: "error", title: t("settings.routines.runNow"), description: e.message }),
  });

  return (
    <Card>
      <form className="space-y-5" onSubmit={(e) => { e.preventDefault(); save.mutate(); }}>
        <div>
          <SectionHeading as="h2">{t("settings.routines.title")}</SectionHeading>
          <p className="text-xs text-[var(--text-muted)]">{t("settings.routines.hint")}</p>
        </div>
        <Checkbox label={t("settings.routines.enabled")} checked={enabled} onChange={setEnabled} />
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <Input type="time" required label={t("settings.routines.time")} value={time} onChange={(e) => setTime(e.target.value)} />
          <Input required label={t("settings.routines.timezone")} hint={t("settings.routines.timezoneHint")} value={timezone}
            onChange={(e) => setTimezone(e.target.value)} placeholder="America/Fortaleza" className="font-mono" />
        </div>
        <div className="space-y-2">
          <div>
            <Checkbox label={t("settings.routines.syncCoolify")} checked={syncCoolify} onChange={setSyncCoolify} />
            <p className="mt-1 text-xs text-[var(--text-muted)]">{t("settings.routines.syncCoolifyHint")}</p>
          </div>
          <div>
            <Checkbox label={t("settings.routines.scanDns")} checked={scanDNS} onChange={setScanDNS} />
            <p className="mt-1 text-xs text-[var(--text-muted)]">{t("settings.routines.scanDnsHint")}</p>
          </div>
          <div>
            <Checkbox label={t("settings.routines.scanHosts")} checked={scanHosts} onChange={setScanHosts} />
            <p className="mt-1 text-xs text-[var(--text-muted)]">{t("settings.routines.scanHostsHint")}</p>
          </div>
        </div>
        {save.isError && <FormError message={save.error.message} />}
        <div className="flex items-center gap-2">
          <Button
            type="button"
            variant="secondary"
            loading={runNow.isPending}
            onClick={async () => {
              if (await confirm({ title: t("settings.routines.runNowConfirm") })) runNow.mutate();
            }}
          >
            {t("settings.routines.runNow")}
          </Button>
          <Button type="submit" className="ml-auto" loading={save.isPending}>{t("common.save")}</Button>
        </div>
        <div className="pt-4 border-t border-[var(--border-subtle)] grid grid-cols-1 gap-3">
          <Field label={t("settings.routines.lastDay")} value={saved.last_day} />
          <Field label={t("settings.routines.lastResult")} value={saved.last_result} wrap />
        </div>
      </form>
    </Card>
  );
}
