// Run: node --test src/lib/shareBundles.test.ts
import { test } from "node:test";
import assert from "node:assert/strict";
import { bundleStatus, deliveryState, fileSize, fingerprint, groupItems, lastActivity, recipientText, fileErrorKey, uploadPrecheck } from "./shareBundles.ts";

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
