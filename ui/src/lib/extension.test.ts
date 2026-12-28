import { describe, expect, test } from "bun:test";
import { buildIndex } from "@/lib/catalog-index";
import { partOf } from "@/lib/extension";
import { testCatalog } from "@/test/catalog";
import type { FleetExtension } from "@/sdk/gen/schemas";

// The catalog of the controller has the behavior of acme.backup.
const catalog = buildIndex({
  ...testCatalog,
  behaviors: [
    ...testCatalog.behaviors,
    { ...testCatalog.behaviors[0], name: "acme.backup", title: "Backup" },
  ],
});

const item = (e: Partial<FleetExtension>): FleetExtension => ({
  name: "acme.backup",
  kind: "behavior",
  vendor: "acme",
  module: "github.com/acme/osapi-backup",
  module_version: "v0.4.0",
  sum_status: "verified",
  hosts: ["web-01"],
  ...e,
});

describe("partOf", () => {
  test.each<[string, Partial<FleetExtension>, string | undefined]>([
    ["a behavior in the catalog", {}, "/behaviors/acme.backup"],
    [
      "a behavior that the catalog does not have",
      { name: "acme.tape" },
      undefined,
    ],
    [
      "a reconciler",
      { name: "acme.tick", kind: "reconciler" },
      "/reconcilers/acme.tick",
    ],
    ["a gohai collector", { name: "acme.raid", kind: "collector" }, undefined],
  ])("%s", (_, e, want) => {
    expect(partOf(item(e), catalog)).toBe(want);
  });
});
