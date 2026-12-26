import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import type { FactKeyEntry } from "@/hooks/use-facts";

const facts: FactKeyEntry[] = [
  {
    key: "interface.primary",
    description: "Primary network interface name",
    type: "string",
    builtin: true,
    reference: true,
  },
  {
    key: "acme.raid.disks",
    description:
      "The field disks of the fact of the gohai extension acme.raid.",
    type: "[]string",
    reference: false,
  },
  {
    key: "interfaces",
    description: "Network interfaces",
    type: "[]facts.NetworkInterface",
    builtin: true,
    reference: false,
    fields: { ipv4: ".IPv4", name: ".Name" },
  },
];

void mock.module("@/hooks/use-facts", () => ({ useFacts: () => ({ facts }) }));

const { FactInput } = await import("@/components/ui/fact-input");

describe("FactInput", () => {
  test("the picker offers each key that a reference takes, with its type and its description", () => {
    const onChange = mock(() => {});
    render(<FactInput value="" onChange={onChange} />);
    fireEvent.click(screen.getByTitle("Insert @fact reference"));

    expect(
      screen.getByText("@fact.interface.primary", { exact: false }),
    ).toBeTruthy();
    expect(screen.getByText("Primary network interface name")).toBeTruthy();
    fireEvent.click(screen.getByText("Primary network interface name"));
    expect(onChange).toHaveBeenCalledWith("@fact.interface.primary");
  });

  test("a list or an object key shows why a reference cannot take it, and is not insertable", () => {
    const onChange = mock(() => {});
    render(<FactInput value="" onChange={onChange} />);
    fireEvent.click(screen.getByTitle("Insert @fact reference"));

    expect(screen.queryByText("@fact.interfaces", { exact: false })).toBeNull();
    const reason = screen.getByText(
      'Not one value: a template reads it with .Fact "interfaces"',
    );
    fireEvent.click(reason);
    expect(onChange).not.toHaveBeenCalled();
    expect(screen.getByText("[]facts.NetworkInterface")).toBeTruthy();
    expect(
      screen.getByText(
        'Not one value: a template reads it with .Fact "acme.raid.disks"',
      ),
    ).toBeTruthy();
  });

  test("the picker shows the name that a template reads beside each JSON name", () => {
    render(<FactInput value="" onChange={() => {}} />);
    fireEvent.click(screen.getByTitle("Insert @fact reference"));

    expect(
      screen.getByText("In a template: ipv4 .IPv4, name .Name"),
    ).toBeTruthy();
  });
});
