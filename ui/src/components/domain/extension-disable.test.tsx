import { beforeEach, describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { DisableTarget } from "@/components/domain/extension-disable";

// Each disable that the dialog sent, and what the controller answers.
let sent: [string, unknown][] = [];
let reply: () => Promise<{ status: number; data: unknown }>;

const path = "@/sdk/gen/extension-api-extension/extension-api-extension";
const real = await import(path);
void mock.module(path, () => ({
  ...real,
  disableExtension: async (name: string, body: unknown) => {
    sent.push([name, body]);
    return reply();
  },
}));

const { ExtensionDisable } =
  await import("@/components/domain/extension-disable");

function show(target: DisableTarget | null) {
  const onClose = mock(() => {});
  const onDisabled = mock(() => {});
  render(
    <ExtensionDisable
      target={target}
      onClose={onClose}
      onDisabled={onDisabled}
    />,
  );
  return { onClose, onDisabled };
}

const button = () => screen.getByRole("button", { name: "Disable" });
const type = (text: string) =>
  fireEvent.change(screen.getByLabelText("Reason"), {
    target: { value: text },
  });

beforeEach(() => {
  sent = [];
  reply = async () => ({ status: 204, data: undefined });
});

describe("ExtensionDisable", () => {
  test("with no target it shows nothing", () => {
    show(null);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  test("Disable is off until the dialog has a reason", () => {
    show({ name: "acme.backup", version: "v0.4.0" });
    expect(button().hasAttribute("disabled")).toBe(true);
    type("   ");
    expect(button().hasAttribute("disabled")).toBe(true);
    type("it deletes the wrong backups");
    expect(button().hasAttribute("disabled")).toBe(false);
  });

  test("a version sends the version with the reason", async () => {
    const { onDisabled } = show({ name: "acme.backup", version: "v0.4.0" });
    expect(
      screen.getByRole("dialog", { name: "Disable acme.backup v0.4.0" }),
    ).toBeTruthy();
    type(" a bug ");
    fireEvent.click(button());
    await waitFor(() => expect(onDisabled).toHaveBeenCalledTimes(1));
    expect(sent).toEqual([
      ["acme.backup", { version: "v0.4.0", reason: "a bug" }],
    ]);
  });

  test("each version sends no version", async () => {
    show({ name: "acme.backup" });
    expect(
      screen.getByRole("dialog", {
        name: "Disable each version of acme.backup",
      }),
    ).toBeTruthy();
    type("a bug");
    fireEvent.click(button());
    await waitFor(() =>
      expect(sent).toEqual([["acme.backup", { reason: "a bug" }]]),
    );
  });

  test("a refusal of the controller stays in the dialog", async () => {
    reply = async () => ({
      status: 403,
      data: { error: "extension:write is needed" },
    });
    const { onDisabled } = show({ name: "acme.backup" });
    type("a bug");
    fireEvent.click(button());
    expect(await screen.findByText("extension:write is needed")).toBeTruthy();
    expect(onDisabled).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog")).toBeTruthy();
  });

  test("Cancel closes the dialog and sends nothing", () => {
    const { onClose } = show({ name: "acme.backup" });
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(sent).toEqual([]);
  });
});
