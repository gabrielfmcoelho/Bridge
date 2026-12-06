import { test } from "node:test";
import assert from "node:assert/strict";
import { modeTone, exposure, routeLinkStatus, gapsReliable, sortDoors, directShare } from "./gatewayModel.ts";

test("modeTone: one tone per mode, unknown reads as a warning", () => {
  assert.equal(modeTone("token"), "success");
  assert.equal(modeTone("public"), "info");
  assert.equal(modeTone("passthrough"), "warning");
  assert.equal(modeTone("keycloak"), "accent");
  assert.equal(modeTone("whatever"), "warning");
});

test("exposure: no hosts answers everywhere, internal names stay internal", () => {
  assert.equal(exposure({ hosts: [], internal: false }), "all_hosts");
  assert.equal(exposure({ hosts: ["x"], internal: true }), "internal");
  assert.equal(exposure({ hosts: ["api.sead.pi.gov.br"], internal: false }), "public");
});

test("routeLinkStatus: worst of the links, none when there are none", () => {
  const l = (status: string) => ({ status });
  assert.equal(routeLinkStatus({ links: [] }), "none");
  assert.equal(routeLinkStatus({ links: [l("linked")] }), "linked");
  assert.equal(routeLinkStatus({ links: [l("linked"), l("unknown_host")] }), "unknown_host");
  assert.equal(routeLinkStatus({ links: [l("not_scanned"), l("no_service"), l("linked")] }), "not_scanned");
});

test("gapsReliable: only when every gateway's routes were read", () => {
  assert.equal(gapsReliable([]), false);
  assert.equal(gapsReliable([{ needs_rescan: false }]), true);
  assert.equal(gapsReliable([{ needs_rescan: false }, { needs_rescan: true }]), false);
  assert.equal(gapsReliable([{ needs_rescan: false, error: "control API did not answer" }]), false);
});

test("sortDoors: flagged first, then public, not probed, internal; a copy, stable", () => {
  const d = (name: string, exposure: string, flagged = false) => ({ name, exposure, flagged });
  const doors = [d("a", "internal"), d("b", "not_probed"), d("c", "public"), d("d", "public", true), d("e", "internal"), d("f", "not_probed")];
  assert.deepEqual(sortDoors(doors).map((x) => x.name), ["d", "c", "b", "f", "a", "e"]);
  assert.equal(doors[0].name, "a");
});

test("directShare: direct over all calls, null with no calls", () => {
  assert.equal(directShare({ via_gateway: 0, direct: 0 }), null);
  assert.equal(directShare({ via_gateway: 30, direct: 10 }), 0.25);
  assert.equal(directShare({ via_gateway: 0, direct: 5 }), 1);
});
