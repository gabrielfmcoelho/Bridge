// Run: node --test src/lib/shareBundles.test.ts
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  bundleStatus, deliveryState, fileSize, fingerprint, groupItems, lastActivity, recipientText, fileErrorKey, uploadPrecheck,
  groupBacklog, issuesFilterSummary, itemInput, localDay, parseIssuesFilter, parseTopologyOptions,
} from "./shareBundles.ts";

const NOW = Date.parse("2026-10-05T12:00:00Z");
const base = { revoked_at: null, deleted_at: null, expires_at: "2026-10-06T00:00:00Z", max_views: null, view_count: 0 };

test("bundleStatus picks the most decisive reason", () => {
  assert.equal(bundleStatus(base, NOW), "live");
  assert.equal(bundleStatus({ ...base, expires_at: null }, NOW), "live");
  assert.equal(bundleStatus({ ...base, expires_at: "2026-10-05T11:59:59Z" }, NOW), "expired");
  assert.equal(bundleStatus({ ...base, max_views: 3, view_count: 3 }, NOW), "exhausted");
  assert.equal(bundleStatus({ ...base, max_views: 3, view_count: 2 }, NOW), "live");
  assert.equal(bundleStatus({ ...base, deleted_at: "2026-10-01T00:00:00Z", expires_at: "2026-09-01T00:00:00Z" }, NOW), "archived");
  assert.equal(bundleStatus({ ...base, revoked_at: "2026-10-02T00:00:00Z", deleted_at: "2026-10-01T00:00:00Z" }, NOW), "revoked");
});

test("groupItems groups by kind in a fixed order and drops empty groups", () => {
  const groups = groupItems([
    { type: "secret", ref_id: 1, label: "key" },
    { type: "wiki_doc", ref_id: 0, ref_key: "a", label: "Guia" },
    { type: "api_doc", ref_id: 2, label: "Servidores" },
    { type: "wiki_collection", ref_id: 0, ref_key: "b", label: "Integrações" },
    { type: "file", ref_id: 3, label: "modelo.xlsx" },
  ]);
  assert.deepEqual(groups, [
    { group: "api", labels: ["Servidores"] },
    { group: "wiki", labels: ["Guia", "Integrações"] },
    { group: "secret", labels: ["key"] },
    { group: "file", labels: ["modelo.xlsx"] },
  ]);
  assert.deepEqual(groupItems([]), []);
});

test("recipientText joins contact and label", () => {
  assert.equal(recipientText({ recipient_name: "Ana", recipient_label: "PGE" }), "Ana · PGE");
  assert.equal(recipientText({ recipient_label: "PGE" }), "PGE");
  assert.equal(recipientText({}), "");
});

test("deliveryState: revoked first, then delivered, expired, opened, sent", () => {
  const b = { ...base, submission_count: 0 };
  assert.equal(deliveryState(b, NOW), "sent");
  assert.equal(deliveryState({ ...b, view_count: 2 }, NOW), "opened");
  assert.equal(deliveryState({ ...b, view_count: 2, submission_count: 1 }, NOW), "received");
  assert.equal(deliveryState({ ...b, expires_at: "2026-10-01T00:00:00Z" }, NOW), "expired");
  // A link that delivered and then expired still reads as delivered.
  assert.equal(deliveryState({ ...b, expires_at: "2026-10-01T00:00:00Z", submission_count: 3 }, NOW), "received");
  assert.equal(deliveryState({ ...b, revoked_at: "2026-10-02T00:00:00Z", submission_count: 3 }, NOW), "revoked");
  assert.equal(deliveryState({ ...b, deleted_at: "2026-10-02T00:00:00Z" }, NOW), "revoked");
});

test("lastActivity is the later of opening and file", () => {
  assert.equal(lastActivity({}), undefined);
  assert.equal(lastActivity({ last_access_at: null }), undefined);
  assert.equal(lastActivity({ last_access_at: "2026-10-01T10:00:00Z" }), "2026-10-01T10:00:00Z");
  assert.equal(lastActivity({ last_access_at: "2026-10-01T10:00:00Z", last_submission_at: "2026-10-03T08:00:00Z" }), "2026-10-03T08:00:00Z");
  assert.equal(lastActivity({ last_access_at: "2026-10-04T10:00:00Z", last_submission_at: "2026-10-03T08:00:00Z" }), "2026-10-04T10:00:00Z");
});

test("fileSize and fingerprint", () => {
  assert.equal(fileSize(0), "0 B");
  assert.equal(fileSize(1023), "1023 B");
  assert.equal(fileSize(40960), "40 KB");
  assert.equal(fileSize(5 << 20), "5 MB");
  assert.equal(fileSize(1_572_864), "1.5 MB");
  assert.equal(fingerprint("9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"), "9f86d081884c");
});

test("fileErrorKey prefers the code, then the status", () => {
  assert.equal(fileErrorKey({ status: 400, code: "has_macros" }), "share.files.error.has_macros");
  assert.equal(fileErrorKey({ status: 409, code: "limit_reached" }), "share.files.error.limit_reached");
  assert.equal(fileErrorKey({ status: 413 }), "share.files.error.too_large");
  assert.equal(fileErrorKey({ status: 429 }), "share.files.error.busy");
  assert.equal(fileErrorKey({ status: 503 }), "share.files.error.storage");
  assert.equal(fileErrorKey({ status: 400, code: "something_new" }), "share.files.error.failed");
  assert.equal(fileErrorKey({}), "share.files.error.failed");
});

test("uploadPrecheck refuses what the link would refuse", () => {
  assert.equal(uploadPrecheck({ name: "Planilha.XLSX", size: 10 }, 100), "");
  assert.equal(uploadPrecheck({ name: "planilha.xlsm", size: 10 }, 100), "share.files.error.not_xlsx");
  assert.equal(uploadPrecheck({ name: "planilha.xlsx", size: 101 }, 100), "share.files.error.too_large");
  assert.equal(uploadPrecheck({ name: "planilha.xlsx", size: 101 }), "");
});

test("groupItems: a backlog is its own group, last, and reads through the label given", () => {
  const items = [
    { type: "issues" as const, ref_id: 7, label: "Imóveis PI", selector: '{"statuses":["todo"]}' },
    { type: "api_doc" as const, ref_id: 2, label: "Servidores" },
  ];
  assert.deepEqual(groupItems(items), [
    { group: "api", labels: ["Servidores"] },
    { group: "backlog", labels: ["Imóveis PI"] },
  ]);
  assert.deepEqual(groupItems(items, (it) => `${it.label}!`).map((g) => g.labels), [["Servidores!"], ["Imóveis PI!"]]);
});

test("itemInput resends an item as it is: an API's selector, a backlog's filter", () => {
  assert.deepEqual(itemInput({ type: "secret", ref_id: 9, label: "key" }), { type: "secret", ref_id: 9, ref_key: undefined });
  assert.deepEqual(itemInput({ type: "wiki_doc", ref_id: 0, ref_key: "w-1", label: "Guia" }), { type: "wiki_doc", ref_id: undefined, ref_key: "w-1" });
  assert.deepEqual(
    itemInput({ type: "api_doc", ref_id: 2, label: "Servidores", selector: '{"mode":"tags","tags":["cadastro"]}' }),
    { type: "api_doc", ref_id: 2, ref_key: undefined, selector: { mode: "tags", tags: ["cadastro"] } },
  );
  assert.deepEqual(
    itemInput({ type: "issues", ref_id: 7, label: "Imóveis PI", selector: '{"statuses":["todo","done"],"assignees":true}' }),
    { type: "issues", ref_id: 7, ref_key: undefined, issues: { statuses: ["todo", "done"], assignees: true } },
  );
  // The default filter is stored as "{}", and goes back as it is.
  assert.deepEqual(itemInput({ type: "issues", ref_id: 7, label: "Imóveis PI", selector: "{}" }).issues, {});
  assert.deepEqual(itemInput({ type: "issues", ref_id: 7, label: "Imóveis PI" }).issues, {});
});

test("groupBacklog: reading order, board order inside a group, empty groups left out", () => {
  const issue = (id: number, status: string) => ({ id, status });
  const groups = groupBacklog([issue(1, "backlog"), issue(2, "todo"), issue(3, "in_progress"), issue(4, "in_progress"), issue(5, "done")]);
  assert.deepEqual(groups.map((g) => [g.status, g.issues.map((i) => i.id)]), [
    ["in_progress", [3, 4]],
    ["todo", [2]],
    ["backlog", [1]],
    ["done", [5]],
  ]);
  assert.deepEqual(groupBacklog([]), []);
});

test("parseIssuesFilter: no column named means every one but done", () => {
  const all = { statuses: ["backlog", "todo", "in_progress", "review"], assignees: false };
  assert.deepEqual(parseIssuesFilter(), all);
  assert.deepEqual(parseIssuesFilter("{}"), all);
  assert.deepEqual(parseIssuesFilter('{"statuses":[]}'), all);
  assert.deepEqual(parseIssuesFilter("null"), all);
  assert.deepEqual(parseIssuesFilter("not json"), all);
  // Board order, whatever order was stored.
  assert.deepEqual(parseIssuesFilter('{"statuses":["done","todo"],"assignees":true}'), { statuses: ["todo", "done"], assignees: true });
});

test("issuesFilterSummary names the columns and says when assignees go along", () => {
  const labels = { todo: "A Fazer", in_progress: "Em Progresso" };
  assert.equal(issuesFilterSummary({ statuses: ["todo", "in_progress"], assignees: false }, labels, "com responsáveis"), "A Fazer, Em Progresso");
  assert.equal(issuesFilterSummary({ statuses: ["todo"], assignees: true }, labels, "com responsáveis"), "A Fazer · com responsáveis");
});

test("localDay keeps the day whatever the time zone", () => {
  const d = localDay("2026-12-15");
  assert.deepEqual([d.getFullYear(), d.getMonth(), d.getDate()], [2026, 11, 15]);
});

test("a topology item: its own group, resent with its options, addresses off unless set", () => {
  const item = { type: "topology", ref_id: 10, label: "Imóveis PI", selector: '{"addresses":true}' } as const;
  assert.deepEqual(groupItems([item]), [{ group: "topology", labels: ["Imóveis PI"] }]);
  assert.deepEqual(itemInput(item), { type: "topology", ref_id: 10, ref_key: undefined, topology: { addresses: true } });
  assert.deepEqual(itemInput({ ...item, selector: undefined }), { type: "topology", ref_id: 10, ref_key: undefined, topology: {} });
  assert.deepEqual(parseTopologyOptions(item.selector), { addresses: true });
  for (const raw of [undefined, "", "{}", "null", "not json", '{"addresses":"yes"}']) {
    assert.deepEqual(parseTopologyOptions(raw), { addresses: false }, String(raw));
  }
});
