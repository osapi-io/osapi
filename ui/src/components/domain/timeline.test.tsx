import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import type { AuditEntry } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

const entry: AuditEntry = {
  id: "e1",
  user: "osapi-cluster-apply",
  method: "POST",
  path: "/api/reconciler/cluster/run",
  what: "Ran reconciler cluster",
  response_code: 204,
  duration_ms: 3,
  roles: ["admin"],
  source_ip: "192.0.2.1",
  timestamp: "2026-12-20T10:03:00Z",
};

const auditPath = "@/sdk/gen/audit-log-api-audit/audit-log-api-audit";
const audit = await import(auditPath);
const getAuditLogs = mock(async (_params?: Record<string, unknown>) => ({
  status: 200,
  data: { total_items: 1, items: [entry] },
}));
void mock.module(auditPath, () => ({ ...audit, getAuditLogs }));

const { Timeline } = await import("@/components/domain/timeline");
const { auditItem, requestWords, eventItem } = await import("@/lib/timeline");
type TimelineItem = import("@/components/domain/timeline").TimelineItem;

const items: TimelineItem[] = [
  {
    id: "a",
    at: "2026-12-20T10:00:00Z",
    what: "Reconciled",
    who: "cluster on controller-01",
    status: "done",
    label: "Done",
    link: { label: "web-01", to: "/agents/web-01" },
    note: "revision 3",
  },
  {
    id: "b",
    at: "2026-12-20T10:05:00Z",
    what: "Reconciled",
    who: "cluster on controller-01",
    status: "error",
    label: "Error",
    link: { label: "6e0bd0b1c7a04d0e", mono: true },
    error: "the job timed out",
    details: { job: "j-1" },
  },
];

let allowed: string[] = [];
const auth = {
  canCall: (op: string) => allowed.includes(op),
} as unknown as AuthState;

function renderTimeline(props: Partial<Parameters<typeof Timeline>[0]> = {}) {
  render(
    <MemoryRouter>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Timeline items={items} {...props} />
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

/** The text of each event, in order. */
const events = () =>
  screen.getAllByRole("listitem").map((li) => li.textContent ?? "");

describe("Timeline", () => {
  test("shows each event newest first: what, by whom, the result", () => {
    allowed = [];
    renderTimeline();
    const got = events();
    expect(got).toHaveLength(2);
    expect(got[0]).toContain("Reconciled");
    expect(got[0]).toContain("by cluster on controller-01");
    expect(got[0]).toContain("Error");
    expect(got[0]).toContain("the job timed out");
    expect(got[1]).toContain("Done");
    expect(got[1]).toContain("revision 3");
  });

  test("a name links in the font of the text, and an ID is monospace", () => {
    allowed = [];
    renderTimeline();
    const link = screen.getByRole("link");
    expect(link.getAttribute("href")).toBe("/agents/web-01");
    expect(link.innerHTML).not.toContain("font-mono");
    expect(screen.getByText("6e0bd0b1c7a04d0e").className).toContain(
      "font-mono",
    );
  });

  test("the time has a column of its own that does not wrap", () => {
    allowed = [];
    renderTimeline();
    const time = screen.getAllByRole("listitem")[0].children[1];
    expect(time.className).toContain("whitespace-nowrap");
  });

  test("Details shows the fields of the record", () => {
    allowed = [];
    renderTimeline();
    const toggle = screen.getByRole("button", { name: "Details" });
    expect(screen.queryByText(/"j-1"/)).toBeNull();
    fireEvent.click(toggle);
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByText(/"j-1"/)).toBeTruthy();
  });

  test("Problems only shows the events with an error or a red result", () => {
    allowed = [];
    renderTimeline({ caption: "The last reconcile of each key" });
    expect(screen.getByText("The last reconcile of each key")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Problems only/ }));
    expect(events()).toHaveLength(1);
    expect(events()[0]).toContain("the job timed out");
  });

  test("merges what people did from the audit log, for a role that may read it", async () => {
    allowed = ["GetAuditLogs"];
    getAuditLogs.mockClear();
    renderTimeline({ auditPath: "/api/reconciler/cluster/" });
    await waitFor(() => expect(events()).toHaveLength(3));
    expect(events()[1]).toContain("Ran it now");
    expect(events()[1]).toContain("by osapi-cluster-apply");
    expect(events()[1]).not.toContain("/api/reconciler");
    expect(getAuditLogs.mock.calls[0][0]).toEqual({
      writes: true,
      operation: "/api/reconciler/cluster/",
      limit: 20,
    });
  });

  test("reads no audit log for a role that may not", () => {
    allowed = [];
    getAuditLogs.mockClear();
    renderTimeline({ auditPath: "/api/reconciler/cluster/" });
    expect(getAuditLogs).not.toHaveBeenCalled();
  });

  test("says when it has no events", () => {
    allowed = [];
    renderTimeline({ items: [] });
    expect(screen.getByText("No events yet")).toBeTruthy();
  });
});

describe("requestWords", () => {
  test.each<[string, string, string]>([
    ["POST", "/api/reconciler/cluster/run", "Ran it now"],
    ["POST", "/api/reconciler/cluster/pause", "Paused"],
    ["POST", "/api/reconciler/cluster/resume", "Resumed"],
    ["POST", "/api/admission/a1/admit", "Admitted"],
    ["POST", "/api/admission/a1/reject", "Rejected"],
    ["POST", "/api/admission/a1/revoke", "Revoked"],
    ["DELETE", "/api/admission/a1", "Deleted"],
    ["POST", "/api/agent/web-01/drain", "Drained"],
    ["POST", "/api/agent/web-01/undrain", "Undrained"],
    ["POST", "/api/job/j1/retry", "Retried"],
    ["PUT", "/api/agent/config/web-01", "Updated"],
    ["POST", "/api/pki/key", "Started the rotation of the key"],
    ["POST", "/api/pki/nats", "Started the rotation of the certificate"],
  ])("%s %s is %s", (method, path, want) => {
    expect(requestWords({ ...entry, method, path })).toBe(want);
  });

  test.each<[string, string]>([
    ["cert.create", "Made a certificate"],
    ["cert.switch", "Switched the certificate"],
    ["key.rotate", "Rotated the key"],
    ["agent.key.forget", "Agent key forget"],
  ])("a change with no request, %s, is %s", (action, want) => {
    expect(
      requestWords({ ...entry, method: "", path: "", operation_id: action }),
    ).toBe(want);
  });

  test("another write is its operation in words", () => {
    expect(
      requestWords({
        ...entry,
        path: "/api/node/web-01/sysctl",
        operation_id: "UpdateSysctl",
      }),
    ).toBe("Update sysctl");
  });
});

describe("auditItem", () => {
  test("a request is what it did, by whom, Done, and its path in the details", () => {
    expect(auditItem(entry)).toMatchObject({
      what: "Ran it now",
      who: "osapi-cluster-apply",
      status: "done",
      label: "Done",
      link: { to: "/audit/e1" },
      details: { path: "/api/reconciler/cluster/run" },
    });
  });

  test.each<[number, string]>([
    [403, "Refused 403"],
    [500, "Failed 500"],
  ])("a response of %i is %s in red", (code, label) => {
    expect(auditItem({ ...entry, response_code: code })).toMatchObject({
      status: "error",
      label,
    });
  });

  test("a change with no request names its actor", () => {
    expect(auditItem({ ...entry, actor: "system", user: "" })).toMatchObject({
      who: "system",
    });
  });
});

describe("eventItem", () => {
  test("an event of the controller is the system's", () => {
    expect(
      eventItem({
        event: "admitted",
        hostname: "web-01",
        message: "admitted",
        timestamp: "2026-12-20T10:00:00Z",
      }),
    ).toMatchObject({ what: "Admitted", who: "system", note: undefined });
  });

  test("an event of the agent is the agent's, with its message as the note", () => {
    expect(
      eventItem({
        event: "started",
        hostname: "web-01",
        message: "started, version v1",
        timestamp: "2026-12-20T10:00:00Z",
      }),
    ).toMatchObject({
      what: "Started",
      who: "agent web-01",
      note: "version v1",
    });
  });

  test("an event with an error is red", () => {
    expect(
      eventItem({
        event: "hostname_changed",
        error: "the hostname is held",
        timestamp: "2026-12-20T10:00:00Z",
      }),
    ).toMatchObject({
      what: "Renamed",
      status: "error",
      error: "the hostname is held",
    });
  });
});
