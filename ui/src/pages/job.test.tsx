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
  retryJobByID,
  deleteJobByID,
}));

const timelinePath = "@/sdk/gen/timeline-api-timeline/timeline-api-timeline";
const realTimeline = await import(timelinePath);
const timelineCalls: unknown[] = [];
void mock.module(timelinePath, () => ({
  ...realTimeline,
  getTimeline: async (params: unknown) => {
    timelineCalls.push(params);
    return {
      status: 200,
      data: {
        items: [
          {
            time: "2026-12-20T12:00:00Z",
            kind: "audit",
            reason: "ok",
            message: `Retried job ${id}`,
            object: "a1",
            actor: { kind: "user", name: "alice" },
          },
          {
            time: "2026-12-20T10:00:05Z",
            kind: "job",
            host: "web-01",
            reason: "failed",
            message: "sysctl failed: permission denied",
            object: id,
            actor: { kind: "agent", name: "web-01" },
          },
          {
            time: "2026-12-20T10:00:00Z",
            kind: "job",
            host: "_all",
            reason: "submitted",
            message: "Job submitted",
            object: id,
            actor: { kind: "system", name: "controller" },
          },
        ],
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

// No ListDeadLetters: job get says if the job is a dead letter.
const all = ["GetJobByID", "RetryJobByID", "DeleteJobByID"];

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
      // The title is the words of the API, which are not the type's.
      operation: { type: "behavior.sysctl.create", words: "Create sysctl" },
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
    allowed = all;
    retryJobByID.mockClear();
    deleteJobByID.mockClear();
  });

  test("a target that is a machine ID is the hostname of the API", async () => {
    const machine = "238f027c5e1a4c0f9d3b6a7e8c1d2f30";
    job = { ...job, target: machine, target_host: "web-01" };
    show();
    const hosts = await screen.findAllByText("web-01", { selector: "[title]" });
    expect(hosts.map((h) => h.getAttribute("title"))).toContain(machine);
    // Each place that names the agent links to its page.
    expect(
      screen
        .getAllByRole("link", { name: "web-01" })
        .every((a) => a.getAttribute("href") === "/agents/web-01"),
    ).toBe(true);
    expect(
      screen.getAllByRole("link", { name: "web-01" }).length,
    ).toBeGreaterThanOrEqual(2);
  });

  test("the breadcrumb, the operation as the title, and its status", async () => {
    show();
    expect(
      await screen.findByRole("heading", { name: "Create sysctl" }),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "Jobs" }).getAttribute("href"),
    ).toBe("/jobs");
    expect(screen.getAllByText("Failed").length).toBeGreaterThan(0);
  });

  test.each<[string, Record<string, unknown>, string[]]>([
    ["a failed job", {}, ["Retry", "Delete"]],
    ["a completed job", { status: "completed" }, []],
    ["a dead letter", { status: "submitted", dead_letter: true }, ["Retry"]],
  ])("the actions of %s", async (_, change, want) => {
    job = { ...job, ...change };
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
  test("Timeline, after Overview, is the timeline of the job from the API", async () => {
    allowed = [...all, "GetTimeline"];
    timelineCalls.length = 0;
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
    expect(await screen.findByText(`Retried job ${id}`)).toBeTruthy();
    expect(screen.getByText("Job submitted")).toBeTruthy();
    expect(screen.getByText("by system controller")).toBeTruthy();
    expect(screen.getByText("sysctl failed: permission denied")).toBeTruthy();
    expect(timelineCalls[0]).toEqual({ job: id });
  });
});
