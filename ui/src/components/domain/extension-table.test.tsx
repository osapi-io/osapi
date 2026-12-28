import { describe, expect, test } from "bun:test";
import { render, screen, within } from "@testing-library/react";
import { ExtensionTable } from "@/components/domain/extension-table";
import type { Extension } from "@/sdk/gen/schemas";

const raid: Extension = {
  name: "acme.raid",
  kind: "collector",
  module: "github.com/acme/gohai-raid",
  module_version: "v1.2.0",
  sum: "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
  sum_status: "verified",
};

const row = (name: string) => screen.getByText(name).closest("tr")!;

describe("ExtensionTable", () => {
  test("a row has the name, the kind, the module, the version and the sum status", () => {
    render(<ExtensionTable rows={[raid]} />);
    const cells = within(row("acme.raid")).getAllByRole("cell");
    expect(cells.map((c) => c.textContent)).toEqual([
      "acme.raid",
      "collector",
      "github.com/acme/gohai-raid",
      "v1.2.0",
      "verified",
      "-",
      "-",
    ]);
    expect(screen.getByText("verified").getAttribute("title")).toBe(raid.sum!);
  });

  test("an extension that differs from the controller has the words of the API in amber", () => {
    render(
      <ExtensionTable
        rows={[
          {
            name: "acme.disk",
            kind: "behavior",
            module: "github.com/acme/osapi-disk",
            module_version: "",
            differs: "only on the controller",
          },
        ]}
      />,
    );
    const differs = screen.getByText("only on the controller");
    expect(differs.className).toContain("text-status-pending");
    // An extension that only the controller has has no version and no sum.
    expect(within(row("acme.disk")).getAllByRole("cell")[3].textContent).toBe(
      "-",
    );
  });

  test("a disabled extension has its entry: the version, who, when and why", () => {
    render(
      <ExtensionTable
        rows={[
          {
            ...raid,
            disabled: {
              name: "acme.raid",
              by: "alice",
              at: "2026-01-15T09:00:00Z",
              reason: "it reads the wrong disks",
            },
          },
        ]}
      />,
    );
    const text = row("acme.raid").textContent;
    expect(text).toContain("each version by alice");
    expect(text).toContain("it reads the wrong disks");
  });

  test("a binary with no extension says so", () => {
    render(<ExtensionTable rows={[]} />);
    expect(screen.getByText("The binary has no extension.")).toBeTruthy();
  });
});
