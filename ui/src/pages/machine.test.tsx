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
import type { Admission } from "@/sdk/gen/schemas";

let record: Admission;
const admitted: Admission = {
  hostname: "web-01",
  machine_id: "a1",
  fingerprint: "SHA256:abcdefghijklmnopqrstuvwxyz",
  online: true,
  state: "admitted",
  last_seen: "2026-12-20T10:00:00Z",
};

const admissionPath =
  "@/sdk/gen/admission-api-admission/admission-api-admission";
const admission = await import(admissionPath);
const deleteMachine = mock(async () => ({ status: 204, data: undefined }));
const revokeMachine = mock(async () => ({ status: 204, data: undefined }));
void mock.module(admissionPath, () => ({
  ...admission,
  getAdmission: async () => ({ status: 200, data: record }),
  deleteMachine,
  revokeMachine,
}));

const agentPath =
  "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";
const agentApi = await import(agentPath);
void mock.module(agentPath, () => ({
  ...agentApi,
  getAgentDetails: async () => ({
    status: 200,
    data: {
      hostname: "web-01",
      timeline: [
        {
          event: "enrollment_requested",
          hostname: "web-01",
          message: "enrollment_requested",
          timestamp: "2026-12-20T09:00:00Z",
        },
        {
          event: "admitted",
          hostname: "web-01",
          message: "admitted",
          timestamp: "2026-12-20T09:01:00Z",
          actor: { kind: "join-token", name: "t1" },
        },
        {
          event: "started",
          hostname: "web-01",
          message: "started, version v1",
          timestamp: "2026-12-20T09:02:00Z",
        },
      ],
    },
  }),
}));

const auditPath = "@/sdk/gen/audit-log-api-audit/audit-log-api-audit";
const audit = await import(auditPath);
const getAuditLogs = mock(async (_params?: Record<string, unknown>) => ({
  status: 200,
  data: {
    total_items: 1,
    items: [
      {
        id: "e1",
        user: "alice@example.com",
        method: "POST",
        path: "/api/admission/a1/admit",
        operation_id: "AdmitMachine",
        what: "Admitted machine a1",
        response_code: 204,
        duration_ms: 3,
        roles: ["admin"],
        source_ip: "192.0.2.1",
        timestamp: "2026-12-20T09:00:30Z",
      },
    ],
  },
}));
void mock.module(auditPath, () => ({ ...audit, getAuditLogs }));

const { MachinePage } = await import("@/pages/machine");

let allowed: string[] = [];
const auth = {
  canCall: (op: string) => allowed.includes(op),
} as unknown as AuthState;

function renderPage(r: Partial<Admission> = {}) {
  record = { ...admitted, ...r };
  render(
    <MemoryRouter initialEntries={["/admission/a1"]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route path="/admission" element={<p>the list</p>} />
            <Route path="/admission/:machineId" element={<MachinePage />} />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const all = ["GetAdmission", "GetAgentDetails", "GetAuditLogs", "AdmitMachine"];

describe("MachinePage", () => {
  test("the header has the hostname, the state and the machine ID", async () => {
    allowed = ["GetAdmission"];
    renderPage();
    expect(
      await screen.findByRole("heading", { level: 1, name: "web-01" }),
    ).toBeTruthy();
    expect(screen.getAllByText("a1").length).toBeGreaterThan(0);
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual([
      "Overview",
      "Timeline",
      "Raw",
    ]);
  });

  test("Timeline has the admission events of the agent and the actions of people", async () => {
    allowed = all;
    getAuditLogs.mockClear();
    renderPage();
    fireEvent.click(await screen.findByRole("tab", { name: "Timeline" }));
    const lines = await waitFor(() => {
      const got = screen.getAllByRole("listitem").map((l) => l.textContent);
      expect(got).toHaveLength(3);
      return got;
    });
    expect(lines[0]).toContain("Admittedby join-token t1");
    expect(lines[1]).toContain("Admitted machine a1by user alice@example.com");
    expect(lines[1]).toContain("alice@example.com");
    expect(lines[2]).toContain("Enrollment requested");
    expect(screen.queryByText("version v1")).toBeNull();
    expect(getAuditLogs.mock.calls[0][0]).toEqual({
      writes: true,
      operation: "/api/admission/a1",
      limit: 20,
    });
  });

  test("a role without the audit log reads no audit entry", async () => {
    allowed = ["GetAdmission"];
    getAuditLogs.mockClear();
    renderPage();
    fireEvent.click(await screen.findByRole("tab", { name: "Timeline" }));
    expect(screen.getByText("No events yet")).toBeTruthy();
    expect(getAuditLogs).not.toHaveBeenCalled();
  });

  test("Delete asks first, and goes back to the list", async () => {
    allowed = all;
    deleteMachine.mockClear();
    renderPage();
    fireEvent.click(
      await screen.findByRole("button", { name: "Actions for web-01" }),
    );
    fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Delete",
      }),
    );
    await waitFor(() => expect(deleteMachine).toHaveBeenCalledWith("a1"));
    expect(await screen.findByText("the list")).toBeTruthy();
  });

  test.each<[string, Partial<Admission>, string[]]>([
    ["an admitted host can be revoked or deleted", {}, ["Revoke", "Delete"]],
    ["a revoked host can be deleted", { state: "revoked" }, ["Delete"]],
  ])("%s", async (_, change, want) => {
    allowed = all;
    renderPage(change);
    fireEvent.click(
      await screen.findByRole("button", { name: "Actions for web-01" }),
    );
    expect(screen.getAllByRole("menuitem").map((e) => e.textContent)).toEqual(
      want,
    );
  });

  test("a pending host has no menu: Overview has Admit and Reject", async () => {
    allowed = all;
    renderPage({ state: "pending" });
    expect(await screen.findByRole("button", { name: "Admit" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Reject" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Actions for/ })).toBeNull();
  });

  test("Revoke asks first, in red", async () => {
    allowed = all;
    revokeMachine.mockClear();
    renderPage();
    fireEvent.click(
      await screen.findByRole("button", { name: "Actions for web-01" }),
    );
    fireEvent.click(screen.getByRole("menuitem", { name: "Revoke" }));
    expect(revokeMachine).not.toHaveBeenCalled();
    const confirm = within(screen.getByRole("dialog")).getByRole("button", {
      name: "Revoke",
    });
    expect(confirm.className).toContain("status-error");
    fireEvent.click(confirm);
    await waitFor(() => expect(revokeMachine).toHaveBeenCalledWith("a1"));
  });
});
