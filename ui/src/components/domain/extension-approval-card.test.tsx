import { beforeEach, describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ExtensionApproval } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

// Each decision that the card sent, and what the API answers.
let sent: [string, string, unknown?][] = [];
let answer = { status: 204, data: undefined as unknown };

const path = "@/sdk/gen/extension-api-extension/extension-api-extension";
const real = await import(path);
void mock.module(path, () => ({
  ...real,
  approveExtension: async (id: string) => {
    sent.push(["approve", id]);
    return answer;
  },
  denyExtension: async (id: string, body: unknown) => {
    sent.push(["deny", id, body]);
    return answer;
  },
}));

const { ExtensionApprovalCard } =
  await import("@/components/domain/extension-approval-card");

const entry: ExtensionApproval = {
  id: "3f2a9c1d0b7e4a56",
  state: "pending",
  module: "github.com/acme/osapi-backup",
  module_version: "v0.5.0",
  sum: "h1:Lr5Eq0M7Yf4rT3m6bQ2s8uV1wX9yZ0aB4cD6eF8gH1i=",
  requested_by: "alice",
  requested_at: "2026-01-15T08:00:00Z",
  parts: [
    {
      name: "acme.backup",
      kind: "behavior",
      powers: {
        reads_files: ["/etc/backup.conf"],
        runs_as_root: ["mount", "umount"],
        capabilities: ["CAP_SYS_ADMIN"],
        relaxes: ["ProtectSystem"],
        root_equivalent: ["mount"],
        confined: [
          "umount: osapi_call_acme_backup_umount_t, osapi-call-acme.backup-umount",
        ],
      },
    },
    {
      name: "acme.relay",
      kind: "sink",
      powers: { sends_audit_log: ["acme.relay"] },
    },
    {
      name: "acme.store",
      kind: "vault",
      powers: {
        stores_secrets: ["acme.store: Each secret in the store of Acme."],
      },
    },
    { name: "acme.raid", kind: "collector", powers: {} },
  ],
};

function show(canDecide = true, onRefresh = () => {}) {
  render(
    <ExtensionApprovalCard
      entry={entry}
      canDecide={canDecide}
      onRefresh={onRefresh}
    />,
    { wrapper: WithCatalog },
  );
}

beforeEach(() => {
  sent = [];
  answer = { status: 204, data: undefined };
});

describe("ExtensionApprovalCard", () => {
  test("it has the module at its version, who asked, and the request", () => {
    show();
    expect(
      screen.getByText("github.com/acme/osapi-backup@v0.5.0"),
    ).toBeTruthy();
    expect(screen.getByText(/Requested by alice/).textContent).toContain(
      "request 3f2a9c1d0b7e4a56",
    );
  });

  test("each extension has the powers that it declares, each kind with its words", () => {
    show();
    expect(screen.getByText("Reads files").nextSibling?.textContent).toBe(
      "/etc/backup.conf",
    );
    expect(screen.getByText("Runs as root").nextSibling?.textContent).toBe(
      "mount, umount",
    );
    expect(screen.getByText("Capabilities")).toBeTruthy();
    expect(screen.getByText("Relaxes").nextSibling?.textContent).toBe(
      "ProtectSystem",
    );
    expect(screen.getByText("Root equivalent").nextSibling?.textContent).toBe(
      "mount",
    );
    expect(screen.getByText("Confined").nextSibling?.textContent).toBe(
      "umount: osapi_call_acme_backup_umount_t, osapi-call-acme.backup-umount",
    );
    expect(screen.getByText("Sends audit log").nextSibling?.textContent).toBe(
      "acme.relay",
    );
    expect(screen.getByText("Stores secrets").nextSibling?.textContent).toBe(
      "acme.store: Each secret in the store of Acme.",
    );
    expect(screen.queryByText("Writes")).toBeNull();
  });

  test("an extension that declares no power says so", () => {
    show();
    expect(screen.getByText("It declares no power.")).toBeTruthy();
  });

  test("Approve approves the request, then the page reads the list again", async () => {
    const onRefresh = mock(() => {});
    show(true, onRefresh);
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(onRefresh).toHaveBeenCalledTimes(1));
    expect(sent).toEqual([["approve", "3f2a9c1d0b7e4a56"]]);
  });

  test("Deny asks for the reason, and sends nothing until it has one", async () => {
    show();
    fireEvent.click(screen.getByRole("button", { name: "Deny" }));
    const deny = screen.getByRole("button", { name: "Deny" });
    expect(deny.hasAttribute("disabled")).toBe(true);
    fireEvent.change(screen.getByLabelText("Reason"), {
      target: { value: "it reads the keys of the agent" },
    });
    fireEvent.click(deny);
    await waitFor(() =>
      expect(sent).toEqual([
        [
          "deny",
          "3f2a9c1d0b7e4a56",
          { reason: "it reads the keys of the agent" },
        ],
      ]),
    );
  });

  test("Cancel closes the reason, and sends nothing", () => {
    show();
    fireEvent.click(screen.getByRole("button", { name: "Deny" }));
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByLabelText("Reason")).toBeNull();
    expect(sent).toEqual([]);
  });

  test("a refused decision shows the reason of the controller", async () => {
    answer = { status: 404, data: { error: "no pending entry" } };
    show();
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));
    expect(await screen.findByText("no pending entry")).toBeTruthy();
  });

  test("a role with no extension:approve sees the request with no button", () => {
    show(false);
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.getByText("Reads files")).toBeTruthy();
  });
});
