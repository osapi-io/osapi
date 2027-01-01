import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { FIPSLine, RegistryHeader } from "@/components/domain/registry-header";
import type { CryptoReport } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

describe("FIPSLine", () => {
  test("a process that fips_approved says is muted, with no title", () => {
    render(
      <FIPSLine
        process={{
          fips: "on · approved",
          fips_mode: "on",
          fips_approved: true,
        }}
      />,
    );
    const line = screen.getByText("FIPS on · approved");
    expect(line.className).toContain("text-text-muted");
    expect(line.getAttribute("title")).toBeNull();
  });

  test("a process that is not fips_approved is pending, with each gap in its title", () => {
    render(
      <FIPSLine
        process={{
          fips: "off · 1 algorithm not approved",
          fips_mode: "off",
          fips_approved: false,
          crypto: { gaps: ["mode off", "md5"] } as CryptoReport,
        }}
      />,
    );
    const line = screen.getByText("FIPS off · 1 algorithm not approved");
    expect(line.className).toContain("text-status-pending");
    expect(line.getAttribute("title")).toBe("mode off\nmd5");
  });
});

describe("RegistryHeader", () => {
  // jsdom has no layout: a measure in Chrome at 1024 wide cut the hostname
  // of the controller to 52 of its 76 pixels before the values wrapped.
  test("the hostname is never cut: the values after it wrap", () => {
    render(
      <WithCatalog>
        <RegistryHeader
          entry={{
            hostname: "controller-1",
            status: "Ready",
            age: "1h20m16s",
            cpu_percent: 3.2,
            mem_bytes: 123456789,
            fips_approved: null,
          }}
        />
      </WithCatalog>,
    );
    const host = screen.getByText("controller-1");
    expect(host.className).toContain("whitespace-nowrap");
    expect(host.className).not.toContain("truncate");
    expect(host.parentElement!.className).toContain("flex-wrap");
  });
});
