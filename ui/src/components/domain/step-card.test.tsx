import { describe, expect, mock, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { MethodKind } from "@/lib/catalog";
import type { StepDef } from "@/lib/catalog-index";

void mock.module("@/hooks/use-targets", () => ({
  useTargets: () => ({ options: [] }),
}));

const { StepCard } = await import("@/components/domain/step-card");

describe("StepCard", () => {
  test.each<[MethodKind, string]>([
    [MethodKind.read, "Pick the hosts that it reads."],
    [MethodKind.write, "Pick the hosts that it changes."],
  ])("a %s step with no target asks for its hosts", (kind, text) => {
    render(
      <StepCard
        index={1}
        def={{
          run: "dns.get",
          title: "DNS",
          label: "Get",
          kind,
          doc: "Reads the DNS servers.",
          area: "network",
          controller: false,
        }}
        status="pending"
        target=""
        onTargetChange={() => {}}
        onRemove={() => {}}
      />,
    );
    expect(
      screen.getByText(`${text} It does not run until it has a target.`),
    ).toBeTruthy();
  });

  test.each<[string, boolean]>([
    ["the signature is hidden at first", false],
    ["Developer details shows the signature", true],
  ])("%s", (_, developer) => {
    render(
      <StepCard
        index={1}
        def={{
          run: "dns.get",
          title: "DNS",
          label: "Get",
          kind: MethodKind.read,
          doc: "Reads the DNS servers.",
          area: "network",
          controller: false,
          method: {
            input: "GetInput {}",
            output: "[]Server {}",
            calls: [],
          } as unknown as StepDef["method"],
        }}
        status="ready"
        target="_all"
        onTargetChange={() => {}}
        onRemove={() => {}}
        developer={developer}
      />,
    );
    expect(screen.queryByText("GetInput {} → []Server {}") !== null).toBe(
      developer,
    );
  });
});
