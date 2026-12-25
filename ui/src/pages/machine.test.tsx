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

const timelinePath = "@/sdk/gen/timeline-api-timeline/timeline-api-timeline";
const timelineApi = await import(timelinePath);
const getTimeline = mock(async (_params?: Record<string, unknown>) => ({
  status: 200,
  data: {
    items: [
      {
        time: "2026-12-20T09:01:00Z",
        kind: "agent",
        host: "web-01",
        reason: "admitted",
        message: "admitted",
        object: "a1",
        actor: { kind: "join-token", name: "t1" },
      },
      {
        time: "2026-12-20T09:00:30Z",
        kind: "audit",
        reason: "ok",
        message: "Admitted machine a1",
        object: "e1",
        actor: { kind: "user", name: "alice@example.com" },
      },
      {
        time: "2026-12-20T09:00:00Z",
        kind: "agent",
        host: "web-01",
        reason: "enrollment_requested",
        message: "asked to be admitted, fingerprint SHA256:abc",
        object: "a1",
        actor: { kind: "agent", name: "a1" },
      },
    ],
  },
}));
void mock.module(timelinePath, () => ({ ...timelineApi, getTimeline }));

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

const all = ["GetAdmission", "GetTimeline", "AdmitMachine"];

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

  test("Timeline is the timeline of the machine from the API", async () => {
    allowed = all;
    getTimeline.mockClear();
    renderPage();
    fireEvent.click(await screen.findByRole("tab", { name: "Timeline" }));
    const lines = await waitFor(() => {
      const got = screen.getAllByRole("listitem").map((l) => l.textContent);
      expect(got).toHaveLength(3);
      return got;
    });
    expect(lines[0]).toContain("Admittedby join-token t1");
    expect(lines[1]).toContain("Admitted machine a1by user alice@example.com");
    expect(lines[2]).toContain("asked to be admitted");
    expect(getTimeline.mock.calls[0][0]).toEqual({ machine: "a1" });
  });

  test("a role that may not read the timeline reads none", async () => {
    allowed = ["GetAdmission"];
    getTimeline.mockClear();
    renderPage();
    fireEvent.click(await screen.findByRole("tab", { name: "Timeline" }));
    expect(screen.getByText("No events yet")).toBeTruthy();
    expect(getTimeline).not.toHaveBeenCalled();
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
