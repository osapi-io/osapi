import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";

const auditPath = "@/sdk/gen/audit-log-api-audit/audit-log-api-audit";
const realAudit = await import(auditPath);
const at = "2026-12-20T10:00:00Z";
const machine = "238f027c5e1a4c0f9d3b6a7e8c1d2f30";
const entries = [
  {
    id: "e1",
    timestamp: at,
    user: "ops@example.com",
    actor: "user",
    roles: ["admin"],
    method: "POST",
    path: "/api/node/web-01/sysctl",
    response_code: 202,
    duration_ms: 12,
    source_ip: "192.0.2.1",
    job_id: "550e8400-e29b-41d4-a716-446655440000",
    trace_id: "4bf92f3577b34da6a3ce929d0e0e4736",
  },
  {
    id: "e2",
    timestamp: at,
    user: "pipeline",
    actor: "user",
    roles: ["automation"],
    method: "GET",
    path: "/api/agent",
    response_code: 200,
    duration_ms: 3,
    source_ip: "192.0.2.1",
  },
  {
    id: "e3",
    timestamp: at,
    user: machine,
    roles: [],
    method: "",
    path: "",
    actor: "agent",
    action: "renew",
    response_code: 200,
    duration_ms: 0,
    source_ip: "192.0.2.1",
  },
];
let items: typeof entries = [];
const getAuditLogs = mock(async (_params?: Record<string, unknown>) => ({
  status: 200,
  data: { items, total_items: 60, writes: 60, reads: 340 },
}));
const getAuditLogByID = mock(async (id: string) => ({
  status: 200,
  data: { entry: { ...entries[0], id } },
}));
void mock.module(auditPath, () => ({
  ...realAudit,
  getAuditLogs,
  getAuditLogByID,
}));

const agentsPath =
  "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";
const realAgents = await import(agentsPath);
void mock.module(agentsPath, () => ({
  ...realAgents,
  getAgents: async () => ({
    status: 200,
    data: { items: [{ hostname: "web-01", machine_id: machine }] },
  }),
}));
void mock.module("@/hooks/use-vim-scroll", () => ({ useVimScroll: () => {} }));

const { Audit } = await import("@/pages/audit");
const { AuditEntryPage } = await import("@/pages/audit-entry");
const { auditOperation, auditResult } = await import("@/lib/audit");

const auth = {
  canCall: (op: string) =>
    ["GetAuditLogs", "GetAuditLogByID", "GetAgents"].includes(op),
} as unknown as AuthState;

function Search() {
  return <p data-testid="search">{useLocation().search}</p>;
}

function renderAt(url: string) {
  render(
    <MemoryRouter initialEntries={[url]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route
              path="/audit"
              element={
                <>
                  <Audit />
                  <Search />
                </>
              }
            />
            <Route path="/audit/:id" element={<AuditEntryPage />} />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const search = () => screen.getByTestId("search").textContent;

describe("Audit", () => {
  test.each<[string, string, Record<string, unknown>]>([
    [
      "no filter reads the changes of the first page",
      "",
      { limit: 20, offset: 0, writes: true },
    ],
    [
      "each filter and the page come from the URL",
      "?reads=true&user=ops%40example.com&operation=hostname&status=403&offset=20",
      {
        limit: 20,
        offset: 20,
        user: "ops@example.com",
        operation: "hostname",
        status: 403,
      },
    ],
  ])("the URL to the request: %s", async (_, query, want) => {
    getAuditLogs.mockClear();
    renderAt(`/audit${query}`);
    await waitFor(() => expect(getAuditLogs).toHaveBeenCalled());
    // One call: each call writes a read entry to the log.
    expect(getAuditLogs.mock.calls.map((c) => c[0]?.limit)).toEqual([20]);
    const list = getAuditLogs.mock.calls[0];
    const got = Object.fromEntries(
      Object.entries(list?.[0] ?? {}).filter(([, v]) => v !== undefined),
    );
    expect(got).toEqual(want);
  });

  test.each<[string, string, string, string, string]>([
    [
      "a user",
      "?offset=20",
      "User",
      "ops@example.com",
      "?user=ops%40example.com",
    ],
    [
      "an operation",
      "",
      "Operation or path",
      "hostname",
      "?operation=hostname",
    ],
    ["a status", "?user=ops", "HTTP status", "403", "?user=ops&status=403"],
  ])(
    "a field writes %s to the URL when the typing stops, on the first page",
    async (_, query, placeholder, value, want) => {
      renderAt(`/audit${query}`);
      const field = await screen.findByPlaceholderText(placeholder);
      fireEvent.change(field, { target: { value } });
      expect(search()).toBe(query);
      await waitFor(() => expect(search()).toBe(want));
    },
  );

  test.each<[string, string, () => HTMLElement, string]>([
    [
      "With reads",
      "?offset=20",
      () => screen.getByRole("button", { name: /^With reads/ }),
      "?reads=true",
    ],
    [
      "Next",
      "?user=ops",
      () => screen.getByRole("button", { name: /Next/ }),
      "?user=ops&offset=20",
    ],
  ])("%s writes the URL", async (_, query, control, want) => {
    renderAt(`/audit${query}`);
    // The list has come: the pages show.
    await screen.findByText(/^Page \d of 3$/);
    fireEvent.click(control());
    expect(search()).toBe(want);
  });

  test.each<[string, string, string, string[]]>([
    [
      "a user, by the subject of the token",
      "ops@example.com",
      "user",
      ["job", "trace"],
    ],
    ["a user with another subject", "pipeline", "user", []],
    [
      "an agent, by the hostname of its machine ID",
      "web-01",
      "agent",
      ["agent"],
    ],
  ])(
    "the kind of who and the links of the entry: %s",
    async (_, who, kind, links) => {
      items = entries;
      renderAt("/audit");
      const row = (await screen.findByText(who)).closest("tr")!;
      expect(row.textContent).toContain(kind);
      // The first link is the name, which opens the entry.
      expect(
        Array.from(row.querySelectorAll("a"))
          .slice(1)
          .map((a) => a.textContent),
      ).toEqual(links);
    },
  );

  test("the time is the time, with the age and the zone on hover", async () => {
    items = entries.slice(0, 1);
    renderAt("/audit");
    const time = (await screen.findByText("ops@example.com"))
      .closest("tr")!
      .querySelector("time")!;
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    expect(time.getAttribute("title")).toEndWith(`, ${zone}`);
  });

  test.each<[string, string, string, string]>([
    ["the changes", "", "Changes60", "With reads400"],
    ["the reads too", "?reads=true", "Changes60", "With reads400"],
  ])(
    "each chip has the count of the API: %s",
    async (_, query, changes, reads) => {
      renderAt(`/audit${query}`);
      await screen.findByText(/^Page \d of 3$/);
      expect(
        screen
          .getAllByRole("button", { pressed: true })
          .concat(screen.getAllByRole("button", { pressed: false }))
          .map((b) => b.textContent)
          .filter((t) => t?.startsWith("Changes") || t?.startsWith("With")),
      ).toEqual(query ? [reads, changes] : [changes, reads]);
    },
  );

  test("a row opens its entry, with its result and Raw", async () => {
    items = entries.slice(0, 1);
    renderAt("/audit");
    const row = (await screen.findByText("ops@example.com")).closest("tr")!;
    expect(row.textContent).toStartWith("OkPOST /api/node/web-01/sysctl");
    fireEvent.click(row);
    await waitFor(() => expect(getAuditLogByID).toHaveBeenCalledWith("e1"));
    expect(
      await screen.findByRole("heading", {
        name: "POST /api/node/web-01/sysctl",
      }),
    ).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Raw/ })).toBeTruthy();
  });
});

describe("auditResult", () => {
  test.each([
    [202, "ok"],
    [403, "refused"],
    [401, "refused"],
    [409, "rejected"],
    [500, "failed"],
  ])("%d is %s", (code, want) => {
    expect(auditResult(code)).toBe(want);
  });
});

describe("auditOperation", () => {
  test.each<
    [
      string,
      Partial<(typeof entries)[number]> & { operation_id?: string },
      string,
    ]
  >([
    ["an operation ID", { operation_id: "DeleteJobByID" }, "Delete job by ID"],
    ["an action", { action: "agent.admit" }, "agent · admit"],
    ["the path when it has neither", {}, "POST /api/node/web-01/sysctl"],
  ])("%s", (_, more, want) => {
    expect(auditOperation({ what: "", ...entries[0], ...more })).toBe(want);
  });
});
