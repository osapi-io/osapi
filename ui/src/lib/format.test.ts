import { describe, expect, test } from "bun:test";
import { formatUptime, shortVersion } from "@/lib/format";

describe("format", () => {
  test.each([
    ["1h20m16s", "1h 20m"],
    ["76h5m0s", "3d 4h"],
    ["45m3s", "45m"],
    ["not a duration", "not a duration"],
  ])("the uptime %s is %s, in two units", (go, want) => {
    expect(formatUptime(go)).toBe(want);
  });

  test.each([
    ["v0.3.1-0.20261221025352-abcdef123456", "v0.3.1"],
    ["v0.3.1", "v0.3.1"],
    ["2.15.3", "2.15.3"],
  ])("the release of %s is %s", (v, want) => {
    expect(shortVersion(v)).toBe(want);
  });
});
