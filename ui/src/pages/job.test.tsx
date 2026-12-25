import { beforeEach, describe, expect, mock, test } from "bun:test";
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

let job: Record<string, unknown>;
let deadIDs: string[] = [];
const id = "550e8400-e29b-41d4-a716-446655440000";

const jobsPath =
  "@/sdk/gen/job-management-api-job-operations/job-management-api-job-operations";
const realJobs = await import(jobsPath);
const retryJobByID = mock(async () => ({
  status: 201,
  data: { job_id: "new-job", status: "submitted" },
}));
const deleteJobByID = mock(async () => ({ status: 204, data: undefined }));
void mock.module(jobsPath, () => ({
  ...realJobs,
  getJobByID: async () => ({ status: 200, data: job }),
  listDeadLetters: async () => ({
    status: 200,
    data: {
      items: deadIDs.map((j, seq) => ({ seq, job_id: j })),
      total_items: deadIDs.length,
    },
  }),
  retryJobByID,
  deleteJobByID,
}));

const auditPath = "@/sdk/gen/audit-log-api-audit/audit-log-api-audit";
const realAudit = await import(auditPath);
const auditCalls: unknown[] = [];
void mock.module(auditPath, () => ({
  ...realAudit,
  getAuditLogs: async (params: unknown) => {
    auditCalls.push(params);
    return {
      status: 200,
      data: {
        items: [
          {
            id: "a1",
            timestamp: "2026-12-20T12:00:00Z",
            user: "alice",
            method: "POST",
            path: `/api/job/${id}/retry`,
            operation_id: "RetryJobByID",
            response_code: 201,
            source_ip: "192.0.2.5",
            duration_ms: 3,
            roles: ["admin"],
          },
        ],
        total_items: 1,
      },
    };
  },
}));

const { JobPage } = await import("@/pages/job");

let allowed: string[] = [];
const auth = {
  canCall: (op: string) => allowed.includes(op),
} as unknown as AuthState;

function show() {
  render(
    <MemoryRouter initialEntries={[`/jobs/${id}`]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route path="/jobs/:id" element={<JobPage />} />
            <Route path="/jobs" element={<p>the jobs</p>} />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const all = ["GetJobByID", "ListDeadLetters", "RetryJobByID", "DeleteJobByID"];

const actions = (): string[] =>
  screen
    .queryAllByRole("button")
    .map((b) => b.textContent ?? "")
    .filter((t) => t === "Retry" || t === "Delete");

describe("JobPage", () => {
  beforeEach(() => {
    job = {
      id,
      status: "failed",
      created: "2026-12-20T10:00:00Z",
      target: "_all",
      operation: { type: "behavior.sysctl.create" },
      timeline: [
        {
          timestamp: "2026-12-20T10:00:00Z",
          event: "submitted",
          message: "Job submitted",
        },
        {
          timestamp: "2026-12-20T10:00:05Z",
          event: "failed",
          hostname: "web-01",
          message: "sysctl failed",
          error: "permission denied",
        },
      ],
    };
    deadIDs = [];
    allowed = all;
    retryJobByID.mockClear();
    deleteJobByID.mockClear();
  });

  test("the breadcrumb, the operation as the title, and its status", async () => {
    show();
    expect(
      await screen.findByRole("heading", { name: "sysctl · create" }),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "Jobs" }).getAttribute("href"),
    ).toBe("/jobs");
    expect(screen.getAllByText("Failed").length).toBeGreaterThan(0);
  });

  test.each<[string, Record<string, unknown>, string[], string[]]>([
    ["a failed job", {}, [], ["Retry", "Delete"]],
    ["a completed job", { status: "completed" }, [], []],
    ["a dead letter", { status: "submitted" }, [id], ["Retry"]],
  ])("the actions of %s", async (_, change, dead, want) => {
    job = { ...job, ...change };
    deadIDs = dead;
    show();
    await screen.findByRole("tab", { name: "Overview" });
    await waitFor(() => expect(actions()).toEqual(want));
  });

  test("Overview has the hosts done of the hosts that the job expects", async () => {
    job = {
      ...job,
      hosts_done: 2,
      hosts_expected: 3,
      agent_states: [
        { hostname: "web-01", status: "completed" },
        { hostname: "web-02", status: "failed" },
      ],
    };
    allowed = ["GetJobByID"];
    show();
    await screen.findByRole("tab", { name: "Overview" });
    expect(screen.getByText("2/3")).toBeTruthy();
    // The page counts no host itself.
    expect(screen.queryByText(/total \(/)).toBeNull();
  });

  test("a role that may only read has no action", async () => {
    allowed = ["GetJobByID"];
    show();
    await screen.findByRole("tab", { name: "Overview" });
    expect(actions()).toEqual([]);
  });

  test("Retry asks first, then opens the new job", async () => {
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Retry" }));
    expect(retryJobByID).not.toHaveBeenCalled();
    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", { name: "Retry" }),
    );
    await waitFor(() => expect(retryJobByID).toHaveBeenCalled());
  });

  test("Delete asks first, then goes back to the jobs", async () => {
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Delete" }));
    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: /Delete/,
      }),
    );
    expect(await screen.findByText("the jobs")).toBeTruthy();
  });

  test("Raw is the JSON of the API", async () => {
    show();
    fireEvent.click(await screen.findByRole("tab", { name: "Raw" }));
    expect(screen.getByText(/"behavior\.sysctl\.create"/)).toBeTruthy();
  });
  test("TimelineItem, after Overview, is the timeline of the job and the audit log", async () => {
    allowed = [...all, "GetAuditLogs"];
    auditCalls.length = 0;
    show();
    await screen.findByRole("tab", { name: "Overview" });
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual([
      "Overview",
      "Timeline",
      "Raw",
    ]);
    // The events show once: the Overview has no Timeline table.
    expect(screen.queryByRole("heading", { name: "Timeline" })).toBeNull();
    fireEvent.click(await screen.findByRole("tab", { name: "Timeline" }));
    expect(await screen.findByText("Retried")).toBeTruthy();
    expect(screen.getByText("Job submitted")).toBeTruthy();
    expect(screen.getByText("sysctl failed")).toBeTruthy();
    expect(screen.getByText("permission denied")).toBeTruthy();
    expect(auditCalls[0]).toMatchObject({ operation: `job/${id}` });
  });
});
