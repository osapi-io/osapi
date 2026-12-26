import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import type { FactKeyEntry } from "@/hooks/use-facts";

const facts: FactKeyEntry[] = [
  {
    key: "interface.primary",
    description: "Primary network interface name",
    type: "string",
    builtin: true,
  },
  {
    key: "acme.raid.disks",
    description:
      "The field disks of the fact of the gohai extension acme.raid.",
    type: "[]string",
  },
  {
    key: "interfaces",
    description: "Network interfaces",
    type: "[]facts.NetworkInterface",
    builtin: true,
    fields: { ipv4: ".IPv4", name: ".Name" },
  },
];

void mock.module("@/hooks/use-facts", () => ({ useFacts: () => ({ facts }) }));

const { FactInput } = await import("@/components/ui/fact-input");

describe("FactInput", () => {
  test("the picker shows each key with its type and its description", () => {
    render(<FactInput value="" onChange={() => {}} />);
    fireEvent.click(screen.getByTitle("Insert @fact reference"));

    for (const f of facts) {
      expect(screen.getByText(`@fact.${f.key}`, { exact: false })).toBeTruthy();
      expect(screen.getByText(f.type)).toBeTruthy();
      expect(screen.getByText(f.description ?? "")).toBeTruthy();
    }
  });

  test("the picker shows the name that a template reads beside each JSON name", () => {
    render(<FactInput value="" onChange={() => {}} />);
    fireEvent.click(screen.getByTitle("Insert @fact reference"));

    expect(
      screen.getByText("In a template: ipv4 .IPv4, name .Name"),
    ).toBeTruthy();
  });
});
