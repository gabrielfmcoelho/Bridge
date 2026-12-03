"use client";

import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { dnsAPI } from "@/lib/api";

/** Looks up the proxy alias a host stands for: one of the alias's targets
 *  (DNS list › Apelidos de proxy) is the host's address. */
export function useHostProxy(): (hostname?: string) => string | undefined {
  const { data } = useQuery({ queryKey: ["dns-proxy-aliases"], queryFn: dnsAPI.proxyAliases, staleTime: 60_000 });
  return useMemo(() => {
    const byTarget = new Map((data ?? []).map((a) => [a.target, a.alias]));
    return (hostname) => byTarget.get((hostname ?? "").trim().toLowerCase());
  }, [data]);
}
