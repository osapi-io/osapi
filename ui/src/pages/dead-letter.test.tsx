import { beforeEach, describe, expect, mock, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";

let dead: Record<string, unknown>;
const jobID = "550e8400-e29b-41d4-a716-446655440000";

const jobsPath =
  "@/sdk/gen/job-management-api-job-operations/job-management-api-job-operations";
const realJobs = await import(jobsPath);
const getDeadLetter = mock(async (_seq: number) => ({
  status: 200,
  data: dead,
}));
void mock.module(jobsPath, () => ({ ...realJobs, getDeadLetter }));

const { DeadLetterPage } = await import("@/pages/dead-letter");

let allowed: string[] = [];
const auth = {
  canCall: (op: string) => allowed.includes(op),
} as unknown as AuthState;

function show() {
  render(
    <MemoryRouter initialEntries={["/deadletters/654"]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route path="/deadletters/:seq" element={<DeadLetterPage />} />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

describe("DeadLetterPage", () => {
  beforeEach(() => {
    dead = {
      seq: 654,
      time: "2026-12-20T10:00:00Z",
      job_id: jobID,
      // The UI shows the words as the API gives them.
      operation: { type: "behavior.hostname.update", words: "Rename the host" },
      target: "_any",
      error: "agent did not answer",
      deliveries: 5,
      consumer: "jobs-agent_modify_any",
    };
    allowed = ["GetDeadLetter"];
    getDeadLetter.mockClear();
  });

  test("a dead letter whose job is gone shows the job of its record", async () => {
    show();
    expect(
      await screen.findByRole("heading", { name: "Rename the host" }),
    ).toBeTruthy();
    expect(getDeadLetter.mock.calls[0][0]).toBe(654);
    expect(screen.getByText("_any")).toBeTruthy();
    expect(screen.getByText("agent did not answer")).toBeTruthy();
    expect(screen.getByText("gone")).toBeTruthy();
    // The job store does not have the job, so it is no link.
    expect(screen.queryByRole("link", { name: new RegExp(jobID) })).toBeNull();
    expect(
      screen.getByRole("link", { name: "Dead letters" }).getAttribute("href"),
    ).toBe("/jobs?view=deadletters");
  });

  test("a dead letter whose job is in the store links to the job", async () => {
    dead = { ...dead, job_status: "submitted" };
    show();
    const link = await screen.findByRole("link", { name: new RegExp(jobID) });
    expect(link.getAttribute("href")).toBe(`/jobs/${jobID}`);
  });

  test("a role that may not read the dead letters sees why", async () => {
    allowed = [];
    show();
    expect(await screen.findByText(/dead letters/)).toBeTruthy();
    expect(getDeadLetter).not.toHaveBeenCalled();
  });
});
