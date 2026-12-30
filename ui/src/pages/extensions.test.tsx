import { beforeEach, describe, expect, mock, test } from "bun:test";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { CatalogContext } from "@/lib/catalog-context";
import { buildIndex } from "@/lib/catalog-index";
import { testCatalog } from "@/test/catalog";
import type { ExtensionApproval, FleetExtension } from "@/sdk/gen/schemas";

const backup = (e: Partial<FleetExtension>): FleetExtension => ({
  name: "acme.backup",
  kind: "behavior",
  vendor: "acme",
  module: "github.com/acme/osapi-backup",
  module_version: "v0.5.0",
  sum: "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
  sum_status: "verified",
  hosts: ["web-02", "web-03"],
  controllers: ["controller-1"],
  ...e,
});

const items: FleetExtension[] = [
  backup({
    module_version: "v0.4.0",
    hosts: ["web-01"],
    controllers: undefined,
    disabled: {
      name: "acme.backup",
      version: "v0.4.0",
      by: "alice",
      at: "2026-01-15T09:00:00Z",
      reason: "it deletes the wrong backups",
    },
  }),
  backup({}),
  backup({
    name: "acme.raid",
    kind: "collector",
    module: "github.com/acme/gohai-raid",
    module_version: "v1.2.0",
    sum_status: "private",
  }),
];

// What GET /api/extension answers in the test, and each action it sent.
let answer: () => Promise<{ status: number; data: unknown }>;
let enabled: [string, unknown][] = [];
let enableAnswer = { status: 204, data: undefined as unknown };
// What GET /api/extension/approval answers, and each approval it sent.
let approvals: () => Promise<{ status: number; data: unknown }>;
let approved: string[] = [];

const pendingEntry: ExtensionApproval = {
  id: "3f2a9c1d0b7e4a56",
  state: "pending",
  module: "github.com/acme/osapi-backup",
  module_version: "v0.6.0",
  requested_by: "alice",
  parts: [
    {
      name: "acme.backup",
      kind: "behavior",
      powers: { runs_as_root: ["mount"] },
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
  ],
};

const path = "@/sdk/gen/extension-api-extension/extension-api-extension";
const real = await import(path);
void mock.module(path, () => ({
  ...real,
  getExtensions: () => answer(),
  enableExtension: async (name: string, body: unknown) => {
    enabled.push([name, body]);
    return enableAnswer;
  },
  // The page reads the whole list, as osapi client extension approval
  // list does.
  listExtensionApprovals: (params: unknown) => {
    expect(params).toBeUndefined();
    return approvals();
  },
  approveExtension: async (id: string) => {
    approved.push(id);
    return { status: 204, data: undefined };
  },
}));

const { Extensions } = await import("@/pages/extensions");

// The catalog of the controller has the behavior of acme.backup.
const catalog = buildIndex({
  ...testCatalog,
  behaviors: [
    ...testCatalog.behaviors,
    { ...testCatalog.behaviors[0], name: "acme.backup", title: "Backup" },
  ],
});

const auth = (ops: string[]) =>
  ({ canCall: (op: string) => ops.includes(op) }) as unknown as AuthState;
const admin = [
  "GetExtensions",
  "DisableExtension",
  "EnableExtension",
  "ListExtensionApprovals",
  "ApproveExtension",
];

const decidedEntry: ExtensionApproval = {
  id: "a81c0f3e9d2b4c67",
  state: "denied",
  module: "github.com/acme/gohai-raid",
  module_version: "v1.2.0",
  requested_by: "alice",
  requested_at: "2026-01-10T09:00:00Z",
  decided_by: "bob",
  decided_at: "2026-01-11T09:00:00Z",
  reason: "it reads the keys of the agent",
  parts: [{ name: "acme.raid", kind: "collector", powers: {} }],
};

function Path() {
  const l = useLocation();
  return (
    <p data-testid="path">
      {l.pathname}
      {l.search}
    </p>
  );
}

function renderPage(ops = admin, at = "/extensions") {
  render(
    <MemoryRouter initialEntries={[at]}>
      <AuthContext.Provider value={auth(ops)}>
        <CatalogContext.Provider value={catalog}>
          <Routes>
            <Route
              path="*"
              element={
                <>
                  <Extensions />
                  <Path />
                </>
              }
            />
          </Routes>
        </CatalogContext.Provider>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const rowOf = async (text: string, nth = 0) =>
  (await screen.findAllByText(text))[nth].closest("tr")!;

beforeEach(() => {
  answer = async () => ({
    status: 200,
    data: { items, total_items: items.length },
  });
  enabled = [];
  enableAnswer = { status: 204, data: undefined };
  approvals = async () => ({
    status: 200,
    data: { items: [], total_items: 0 },
  });
  approved = [];
});

describe("Extensions", () => {
  test("a row has the kind, the source, the version, the sum status, the hosts and the controllers", async () => {
    renderPage();
    const r = await rowOf("v0.5.0");
    const cells = within(r).getAllByRole("cell");
    expect(cells[0].textContent).toBe("Enabled");
    expect(cells[1].textContent).toBe("acme.backup behavior");
    expect(r.textContent).toContain("acme github.com/acme/osapi-backup");
    expect(within(r).getByText("verified").getAttribute("title")).toBe(
      "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
    );
    expect(
      within(r).getByRole("link", { name: "web-02" }).getAttribute("href"),
    ).toBe("/agents/web-02");
    expect(
      within(r)
        .getByRole("link", { name: "controller-1" })
        .getAttribute("href"),
    ).toBe("/controller/controller-1");
  });

  test("a disabled version has its entry: the version, who, when and why", async () => {
    renderPage();
    const r = await rowOf("v0.4.0");
    expect(within(r).getAllByRole("cell")[0].textContent).toBe("Disabled");
    expect(r.textContent).toContain("v0.4.0 by alice");
    expect(r.textContent).toContain("it deletes the wrong backups");
  });

  test("a host link opens the page of the host, not the row", async () => {
    renderPage();
    fireEvent.click(
      within(await rowOf("v0.5.0")).getByRole("link", { name: "web-02" }),
    );
    expect(screen.getByTestId("path").textContent).toBe("/agents/web-02");
  });

  test("a row of a behavior opens its page in the catalog", async () => {
    renderPage();
    fireEvent.click(within(await rowOf("v0.5.0")).getAllByRole("cell")[2]);
    expect(screen.getByTestId("path").textContent).toBe(
      "/behaviors/acme.backup",
    );
  });

  test("a row of a collector has no page, so it does not look clickable", async () => {
    renderPage();
    const r = await rowOf("acme.raid");
    expect(r.getAttribute("tabindex")).toBeNull();
    fireEvent.click(within(r).getAllByRole("cell")[2]);
    expect(screen.getByTestId("path").textContent).toBe("/extensions");
  });

  test("Enable takes the entry of the version off the deny list", async () => {
    renderPage();
    fireEvent.click(
      await screen.findByRole("button", {
        name: "Actions for acme.backup v0.4.0",
      }),
    );
    expect(screen.getAllByRole("menuitem").map((m) => m.textContent)).toEqual([
      "Enable",
    ]);
    fireEvent.click(screen.getByRole("menuitem", { name: "Enable" }));
    await waitFor(() =>
      expect(enabled).toEqual([["acme.backup", { version: "v0.4.0" }]]),
    );
  });

  test("a refused enable shows the reason of the controller", async () => {
    enableAnswer = { status: 404, data: { error: "no entry for v0.4.0" } };
    renderPage();
    fireEvent.click(
      await screen.findByRole("button", {
        name: "Actions for acme.backup v0.4.0",
      }),
    );
    fireEvent.click(screen.getByRole("menuitem", { name: "Enable" }));
    expect(await screen.findByText("no entry for v0.4.0")).toBeTruthy();
  });

  test("Disable of a version asks for the reason in a dialog", async () => {
    renderPage();
    fireEvent.click(
      await screen.findByRole("button", {
        name: "Actions for acme.backup v0.5.0",
      }),
    );
    expect(screen.getAllByRole("menuitem").map((m) => m.textContent)).toEqual([
      "Disable v0.5.0",
      "Disable each version",
    ]);
    fireEvent.click(screen.getByRole("menuitem", { name: "Disable v0.5.0" }));
    expect(
      screen.getByRole("dialog", { name: "Disable acme.backup v0.5.0" }),
    ).toBeTruthy();
    expect(screen.getByTestId("path").textContent).toBe("/extensions");
  });

  test("a role that cannot change an extension has no actions", async () => {
    renderPage(["GetExtensions"]);
    await rowOf("v0.5.0");
    expect(screen.queryByRole("button", { name: /^Actions for/ })).toBeNull();
  });

  test("a role that cannot list the extensions sees why", () => {
    renderPage([]);
    expect(screen.getByText(/the extensions/)).toBeTruthy();
    expect(screen.queryByRole("table")).toBeNull();
  });

  test("while the list loads it shows a spinner and no table", () => {
    answer = () => new Promise(() => {});
    renderPage();
    expect(screen.queryByRole("table")).toBeNull();
  });

  test("a list that does not read shows the error", async () => {
    answer = async () => ({
      status: 500,
      data: { error: "the store is down" },
    });
    renderPage();
    expect(await screen.findByText(/the store is down/)).toBeTruthy();
  });

  test("a module that waits for an approval is above the list, with its powers", async () => {
    approvals = async () => ({
      status: 200,
      data: {
        items: [pendingEntry],
        total_items: 1,
        state_counts: { pending: 1 },
      },
    });
    renderPage();
    const section = await screen.findByRole("region", {
      name: "Waiting for approval",
    });
    expect(
      within(section).getByText("github.com/acme/osapi-backup@v0.6.0"),
    ).toBeTruthy();
    expect(within(section).getByText("mount")).toBeTruthy();
    expect(
      within(section).getByText("Sends audit log").nextSibling?.textContent,
    ).toBe("acme.relay");
    expect(
      within(section).getByText("Stores secrets").nextSibling?.textContent,
    ).toBe("acme.store: Each secret in the store of Acme.");
    expect(
      section.compareDocumentPosition(screen.getByRole("table")) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  test("an approval sends the ID of the request, and reads the list again", async () => {
    let reads = 0;
    approvals = async () => {
      reads++;
      return {
        status: 200,
        data: { items: reads === 1 ? [pendingEntry] : [], total_items: 0 },
      };
    };
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Approve" }));
    await waitFor(() => expect(approved).toEqual(["3f2a9c1d0b7e4a56"]));
    await waitFor(() =>
      expect(
        screen.queryByRole("region", { name: "Waiting for approval" }),
      ).toBeNull(),
    );
  });

  test("with no pending module, the page has no section of approvals", async () => {
    renderPage();
    await rowOf("v0.5.0");
    expect(
      screen.queryByRole("region", { name: "Waiting for approval" }),
    ).toBeNull();
  });

  test("a role that cannot list the approvals does not ask for them", async () => {
    approvals = async () => {
      throw new Error("not asked");
    };
    renderPage(["GetExtensions"]);
    await rowOf("v0.5.0");
    expect(screen.queryByText("not asked")).toBeNull();
  });

  test("an approval list that does not read shows the error above the list", async () => {
    approvals = async () => ({
      status: 500,
      data: { error: "the approval list does not read" },
    });
    renderPage();
    expect(
      await screen.findByText(/the approval list does not read/),
    ).toBeTruthy();
    await rowOf("v0.5.0");
  });

  test("the tab Approvals lists each entry, pending and decided, with who decided and why", async () => {
    approvals = async () => ({
      status: 200,
      data: {
        items: [pendingEntry, decidedEntry],
        total_items: 2,
        state_counts: { pending: 1, denied: 1 },
      },
    });
    renderPage(admin, "/extensions?view=approvals");
    const r = await rowOf("github.com/acme/gohai-raid");
    const cells = within(r).getAllByRole("cell");
    expect(cells[0].textContent).toBe("Denied");
    expect(r.textContent).toContain("v1.2.0");
    expect(r.textContent).toContain("acme.raid");
    expect(r.textContent).toContain("bob");
    expect(r.textContent).toContain("it reads the keys of the agent");
    expect(
      within(await rowOf("github.com/acme/osapi-backup")).getAllByRole(
        "cell",
      )[0].textContent,
    ).toBe("Pending");
    expect(
      screen.getByRole("region", { name: "Waiting for approval" }),
    ).toBeTruthy();
    expect(screen.queryByText("acme.backup behavior")).toBeNull();
  });

  test("a chip of a state shows only the entries in it", async () => {
    approvals = async () => ({
      status: 200,
      data: {
        items: [pendingEntry, decidedEntry],
        total_items: 2,
        state_counts: { pending: 1, denied: 1 },
      },
    });
    renderPage(admin, "/extensions?view=approvals&status=denied");
    await rowOf("github.com/acme/gohai-raid");
    expect(
      screen
        .getAllByRole("row")
        .filter((row) => row.textContent?.includes("osapi-backup")),
    ).toEqual([]);
  });

  test("the tab Approvals opens from the tab of the extensions", async () => {
    renderPage();
    await rowOf("v0.5.0");
    fireEvent.click(screen.getByRole("tab", { name: /Approvals/ }));
    expect(screen.getByTestId("path").textContent).toBe(
      "/extensions?view=approvals",
    );
  });

  test("a role that cannot list the approvals has no tab of them", async () => {
    renderPage(["GetExtensions"], "/extensions?view=approvals");
    await rowOf("v0.5.0");
    expect(screen.queryByRole("tab", { name: /Approvals/ })).toBeNull();
  });

  test("a fleet with no extension says so", async () => {
    answer = async () => ({ status: 200, data: { items: [], total_items: 0 } });
    renderPage();
    expect(
      await screen.findByText("No agent and no controller has an extension."),
    ).toBeTruthy();
  });
});
