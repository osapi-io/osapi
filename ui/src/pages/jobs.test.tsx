import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";

const job = {
  id: "550e8400-e29b-41d4-a716-446655440000",
  status: "failed",
  created: "2026-12-20T10:00:00Z",
  target: "238f027c5e1a4c0f9d3b6a7e8c1d2f30",
  target_host: "web-01",
  // The UI shows words as the API gives it, so the words are not the type's.
  operation: { type: "behavior.sysctl.create", words: "Create sysctl" },
  hosts_done: 2,
  hosts_expected: 3,
};

const jobsPath =
  "@/sdk/gen/job-management-api-job-operations/job-management-api-job-operations";
const realJobs = await import(jobsPath);
const getJobs = mock(async (_params?: Record<string, unknown>) => ({
  status: 200,
  data: {
    items: [job],
    total_items: 60,
    status_counts: { failed: 59, not_found: 1 },
  },
}));
const listDeadLetters = mock(async (_params?: Record<string, unknown>) => ({
  status: 200,
  data: { items: [] as Record<string, unknown>[], total_items: 3 },
}));
const getJobByID = mock(async () => ({ status: 200, data: job }));
void mock.module(jobsPath, () => ({
  ...realJobs,
  getJobs,
  listDeadLetters,
  getJobByID,
}));
void mock.module("@/hooks/use-vim-scroll", () => ({ useVimScroll: () => {} }));

const { Jobs } = await import("@/pages/jobs");

const auth = {
  canCall: (op: string) =>
    ["GetJobs", "GetJobByID", "ListDeadLetters"].includes(op),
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
              path="/jobs"
              element={
                <>
                  <Jobs />
                  <Search />
                </>
              }
            />
            <Route path="/jobs/:id" element={<p>job page</p>} />
            <Route path="/deadletters/:seq" element={<p>dead letter page</p>} />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const search = () => screen.getByTestId("search").textContent;

describe("Jobs", () => {
  test.each<[string, string, Record<string, unknown>]>([
    ["no filter reads the first page", "", { limit: 20, offset: 0 }],
    [
      "the status and the page come from the URL",
      "?status=failed&offset=20",
      { limit: 20, offset: 20, status: "failed" },
    ],
    [
      "the Writes tab lists only the writes",
      "?view=writes&status=failed",
      { limit: 20, offset: 0, status: "failed", writes: true },
    ],
  ])("the URL to the request: %s", async (_, query, want) => {
    getJobs.mockClear();
    renderAt(`/jobs${query}`);
    await waitFor(() => expect(getJobs).toHaveBeenCalled());
    expect(getJobs.mock.calls[0][0]).toEqual(want);
  });

  test("a dead letter whose job is gone opens the page of the dead letter", async () => {
    listDeadLetters.mockImplementationOnce(async () => ({
      status: 200,
      data: {
        items: [
          {
            seq: 654,
            time: "2026-12-20T10:00:00Z",
            job_id: "550e8400-e29b-41d4-a716-446655440000",
            operation: {
              type: "behavior.hostname.update",
              words: "hostname · update",
            },
            target: "_any",
            deliveries: 5,
            consumer: "jobs-agent_modify_any",
          },
        ],
        total_items: 1,
      },
    }));
    renderAt("/jobs?view=deadletters");
    fireEvent.click(await screen.findByText("hostname · update"));
    expect(await screen.findByText("dead letter page")).toBeTruthy();
  });

  test("the dead letters read their page from the URL", async () => {
    listDeadLetters.mockClear();
    renderAt("/jobs?view=deadletters&offset=20");
    await waitFor(() => expect(listDeadLetters).toHaveBeenCalled());
    expect(listDeadLetters.mock.calls[0][0]).toEqual({ limit: 20, offset: 20 });
  });

  test.each<[string, string, "button" | "tab", RegExp, string]>([
    [
      "Next writes the page",
      "?status=failed",
      "button",
      /^Next/,
      "?status=failed&offset=20",
    ],
    [
      "a status chip sets the status, on the first page",
      "?offset=20",
      "button",
      /^Failed/,
      "?status=failed",
    ],
    [
      "the chip of the status that is on clears it",
      "?status=failed&offset=20",
      "button",
      /^Failed/,
      "",
    ],
    [
      "the Dead letters tab writes the view",
      "?offset=20",
      "tab",
      /^Dead letters/,
      "?view=deadletters",
    ],
    [
      "the Writes tab writes the view",
      "?offset=20",
      "tab",
      /^Writes/,
      "?view=writes",
    ],
    ["the Jobs tab clears the view", "?view=deadletters", "tab", /^Jobs/, ""],
  ])("the control to the URL: %s", async (_, query, role, name, want) => {
    renderAt(`/jobs${query}`);
    fireEvent.click(await screen.findByRole(role, { name }));
    expect(search()).toBe(want);
  });

  test("All is the first chip, with the count of each job, and is on with no filter", async () => {
    renderAt("/jobs");
    await screen.findByRole("button", { name: /^Failed/ });
    const all = screen.getByRole("button", { name: /^All/ });
    expect(all.textContent).toBe("All60");
    expect(all.getAttribute("aria-pressed")).toBe("true");
    // The tabs come before the chips, as on each list.
    const tab = screen.getByRole("tab", { name: /^Jobs/ });
    expect(
      tab.compareDocumentPosition(all) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  test("the chips and the tabs have their counts, in plain words", async () => {
    renderAt("/jobs");
    expect(
      (await screen.findByRole("button", { name: /^Not found/ })).textContent,
    ).toBe("Not found1");
    expect(screen.queryByText(/not_found/)).toBeNull();
    await waitFor(() =>
      expect(
        screen.getByRole("tab", { name: /^Dead letters/ }).textContent,
      ).toContain("3"),
    );
    expect(screen.getByRole("tab", { name: /^Jobs/ }).textContent).toContain(
      "60",
    );
  });

  test("the operation is the words of the API, with its type on hover", async () => {
    renderAt("/jobs");
    const op = await screen.findByText("Create sysctl");
    expect(op.getAttribute("title")).toBe("behavior.sysctl.create");
  });

  test("the target is the hostname of the API, with the machine ID on hover", async () => {
    renderAt("/jobs");
    const host = await screen.findByText("web-01");
    expect(host.getAttribute("title")).toBe(job.target);
  });

  test("a row has the hosts done of the hosts that the job expects", async () => {
    renderAt("/jobs");
    const row = (await screen.findByText("Create sysctl")).closest("tr")!;
    expect(row.textContent).toContain("2/3");
    expect(screen.getByRole("columnheader", { name: "Done" })).toBeTruthy();
  });

  test("a row opens the page of its job, and the status is first", async () => {
    renderAt("/jobs");
    const row = (await screen.findByText("Create sysctl")).closest("tr")!;
    expect(row.querySelector("td")!.textContent).toBe("Failed");
    fireEvent.click(row);
    expect(screen.getByText("job page")).toBeTruthy();
  });
});
