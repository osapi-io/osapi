import { describe, expect, mock, test } from "bun:test";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";

const secretsPath =
  "@/sdk/gen/secret-management-api-secret-operations/secret-management-api-secret-operations";
const realSecrets = await import(secretsPath);
let vaults: {
  name: string;
  type: string;
  answers: boolean;
  targets: string[];
}[] = [];
const key = (vault: string, name: string, version = 1) => ({
  vault,
  key: name,
  version,
  changed: "2026-12-20T10:00:00Z",
  by: "ops@example.com",
});
let keys: ReturnType<typeof key>[] = [];
const deleteSecret = mock(async () => ({ status: 204, data: undefined }));
void mock.module(secretsPath, () => ({
  ...realSecrets,
  getSecretVaults: async () => ({ status: 200, data: { items: vaults } }),
  getSecrets: async (vault: string) => ({
    status: 200,
    data: { items: keys.filter((k) => k.vault === vault) },
  }),
  getSecret: async (vault: string, name: string) => ({
    status: 200,
    data: keys.find((k) => k.vault === vault && k.key === name),
  }),
  deleteSecret,
}));

const auditPath = "@/sdk/gen/audit-log-api-audit/audit-log-api-audit";
const realAudit = await import(auditPath);
const getAuditLogs = mock(async () => ({
  status: 200,
  data: {
    total_items: 1,
    items: [
      {
        id: "a1",
        timestamp: "2026-12-20T10:00:00Z",
        user: "ops@example.com",
        roles: ["admin"],
        method: "PUT",
        path: "/api/secret/main/db-password",
        operation_id: "PutSecret",
        response_code: 200,
        duration_ms: 3,
        source_ip: "192.0.2.1",
      },
    ],
  },
}));
void mock.module(auditPath, () => ({ ...realAudit, getAuditLogs }));

const { Secrets } = await import("@/pages/secrets");
const { SecretPage } = await import("@/pages/secret");

let allowed: string[] = [];
const auth = {
  canCall: (op: string) => allowed.includes(op),
} as unknown as AuthState;

function show(path = "/secrets") {
  render(
    <MemoryRouter initialEntries={[path]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route path="/secrets" element={<Secrets />} />
            <Route path="/secrets/:vault/:key" element={<SecretPage />} />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const main = { name: "main", type: "nats", answers: true, targets: [] };
const files = { name: "files", type: "file", answers: true, targets: [] };

describe("Secrets", () => {
  test.each<[string, typeof vaults, string[], RegExp]>([
    [
      "no vault tells what a vault is and where to add one",
      [],
      ["GetSecretVaults", "GetSecrets"],
      /A vault keeps the secrets.*add one under controller\.secrets\.vaults/,
    ],
    [
      "no key points to the form of a writer",
      [main],
      ["GetSecretVaults", "GetSecrets", "PostSecret"],
      /No vault has a key\. Write a value below/,
    ],
    [
      "no key points a reader to the CLI",
      [main],
      ["GetSecretVaults", "GetSecrets"],
      /No vault has a key\. osapi client secret create writes one/,
    ],
  ])("%s", async (_, list, can, want) => {
    vaults = list;
    keys = [];
    allowed = can;
    show();
    expect(await screen.findByText(want)).toBeTruthy();
  });

  test("the keys of each vault, in groups by vault", async () => {
    vaults = [main, files];
    keys = [key("main", "db-password", 2), key("files", "tls-key")];
    allowed = ["GetSecretVaults", "GetSecrets"];
    show();
    await screen.findByText("db-password");
    expect(
      screen
        .getAllByRole("row")
        .slice(1)
        .map((r) => r.textContent),
    ).toEqual([
      "files · 1",
      expect.stringMatching(/^Readytls-key version 1/),
      "main · 1",
      expect.stringMatching(/^Readydb-password version 2/),
    ]);
  });

  test("a row opens the key: no value, its timeline, and Delete asks first", async () => {
    vaults = [main];
    keys = [key("main", "db-password", 2)];
    allowed = [
      "GetSecretVaults",
      "GetSecrets",
      "GetSecret",
      "DeleteSecret",
      "GetAuditLogs",
    ];
    show();
    fireEvent.click((await screen.findByText("db-password")).closest("tr")!);
    expect(
      await screen.findByRole("heading", { name: "db-password" }),
    ).toBeTruthy();
    expect(await screen.findByText(/vault main · version 2/)).toBeTruthy();
    fireEvent.click(screen.getByRole("tab", { name: /Timeline/ }));
    expect(await screen.findByText("Done")).toBeTruthy();
    expect(getAuditLogs).toHaveBeenCalledWith({
      writes: true,
      operation: "secret/main/db-password",
      limit: 20,
    });
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Delete" }));
    await waitFor(() =>
      expect(deleteSecret).toHaveBeenCalledWith("main", "db-password"),
    );
  });
});
