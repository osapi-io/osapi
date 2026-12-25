import { describe, expect, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import type { AuditEntry, Event } from "@/sdk/gen/schemas";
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

const { Timeline } = await import("@/components/domain/timeline");
const { auditItem, timelineItem } = await import("@/lib/timeline");
type TimelineItem = import("@/components/domain/timeline").TimelineItem;

// Newest first, as the API gives them.
const items: TimelineItem[] = [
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
  test("shows each event in the order of the API: what, by whom, the result", () => {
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

  test("says why it could not read the events", () => {
    allowed = [];
    renderTimeline({ items: [], error: "Failed to read the timeline" });
    expect(screen.getByText("Failed to read the timeline")).toBeTruthy();
  });

  test("says when it has no events", () => {
    allowed = [];
    renderTimeline({ items: [] });
    expect(screen.getByText("No events yet")).toBeTruthy();
  });
});

describe("auditItem", () => {
  test("a request is what the API says it did, by whom, Done, and its path in the details", () => {
    expect(auditItem(entry)).toMatchObject({
      what: "Ran reconciler cluster",
      who: "user osapi-cluster-apply",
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

describe("timelineItem", () => {
  const admitted: Event = {
    time: "2026-12-20T10:00:00Z",
    kind: "agent",
    host: "web-01",
    reason: "admitted",
    message: "admitted",
    object: "4c1f9e2a7b3d4e5f",
    actor: { kind: "join-token", name: "t1" },
  };

  test("who made an event is its actor, and a message that is its reason says it once", () => {
    expect(timelineItem(admitted)).toMatchObject({
      what: "Admitted",
      who: "join-token t1",
      status: undefined,
      note: "on web-01",
    });
  });

  test("an event names who made it once", () => {
    allowed = [];
    renderTimeline({ items: [timelineItem(admitted)] });
    const row = events()[0];
    expect(row).toContain("Admittedby join-token t1");
    expect(row.split("by ")).toHaveLength(2);
  });

  test("an audit event is its words, its result and a link to its entry", () => {
    expect(
      timelineItem({
        time: "2026-12-20T10:00:00Z",
        kind: "audit",
        reason: "ok",
        message: "Paused reconciler cluster",
        object: "e1",
        actor: { kind: "user", name: "alice" },
      }),
    ).toMatchObject({
      what: "Paused reconciler cluster",
      who: "user alice",
      status: "ok",
      link: { to: "/audit/e1" },
      note: undefined,
    });
  });

  test("a failed job is its operation and error, in red", () => {
    allowed = [];
    renderTimeline({
      items: [
        timelineItem({
          time: "2026-12-20T10:00:00Z",
          kind: "job",
          host: "web-02",
          reason: "failed",
          message: "node.package.update: apt-get: unable to lock",
          object: "7c9e6679",
          actor: { kind: "agent", name: "web-02" },
        }),
      ],
    });
    fireEvent.click(screen.getByRole("button", { name: /Problems only/ }));
    expect(events()).toHaveLength(1);
    expect(events()[0]).toContain("by agent web-02");
  });
});
