import { beforeEach, describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";
import type { ClusterRolloutStatus } from "@/sdk/gen/schemas";

// A rollout whose canary is done, and whose second batch waits for its gate.
const waiting: ClusterRolloutStatus = {
  revision: 7,
  state: "waiting",
  failures: 0,
  max_failures: 1,
  gate: "7-2",
  state_counts: { done: 1, waiting: 1 },
  batches: [
    {
      number: 1,
      state: "done",
      started: "2026-12-29T09:00:00Z",
      gates: [
        {
          id: "7-1",
          kind: "approval",
          state: "approved",
          by: "alice",
          at: "2026-12-29T09:00:00Z",
        },
      ],
      hosts: [
        {
          machine_id: "d530664edc1c431eb5ef1e9dfd6617a5",
          address: "192.0.2.11",
          hostname: "web-01",
          state: "done",
          jobs: null,
          at: "2026-12-29T09:01:00Z",
        },
      ],
    },
    {
      number: 2,
      state: "pending",
      gates: [
        {
          id: "7-2",
          kind: "approval",
          state: "pending",
          at: "2026-12-29T09:01:00Z",
        },
      ],
      hosts: [
        {
          machine_id: "0cc175b9c0f1b6a831c399e269772661",
          address: "192.0.2.12",
          state: "waiting",
          jobs: null,
        },
      ],
    },
  ],
};

let rollout: ClusterRolloutStatus;
const path = "@/sdk/gen/cluster-api-cluster/cluster-api-cluster";
const real = await import(path);
const approveClusterGate = mock(async () => ({ status: 204, data: undefined }));
const resumeClusterRollout = mock(async (_revision: number) => ({
  status: 204,
  data: undefined,
}));
const denyClusterGate = mock(
  async (_id: string, _body: { reason: string }) => ({
    status: 204,
    data: undefined,
  }),
);
const migrations = {
  items: [
    {
      host: "web-01",
      address: "192.0.2.11",
      machine_id: "d530664edc1c431eb5ef1e9dfd6617a5",
      agent: true,
      migrations: [
        {
          number: 5,
          name: "move-audit-log",
          module: "github.com/osapi-io/osapi",
          doc: "Move the audit log",
          state: "failed",
          why: "the files differ",
        },
      ],
    },
  ],
  total_items: 1,
};
let listAnswer: { status: number; data: unknown } = {
  status: 200,
  data: migrations,
};
void mock.module(path, () => ({
  ...real,
  getClusterRollout: async () => ({ status: 200, data: rollout }),
  listClusterMigrations: async () => listAnswer,
  approveClusterGate,
  denyClusterGate,
  resumeClusterRollout,
}));

const { RolloutPage } = await import("@/pages/rollout");

let allowed: string[] = [];
const auth = {
  canCall: (op: string) => allowed.includes(op),
} as unknown as AuthState;

function renderPage() {
  render(
    <MemoryRouter initialEntries={["/rollout"]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <RolloutPage />
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const admin = ["GetClusterRollout", "ApproveClusterGate", "DenyClusterGate"];

describe("RolloutPage", () => {
  beforeEach(() => {
    approveClusterGate.mockClear();
    denyClusterGate.mockClear();
    resumeClusterRollout.mockClear();
    rollout = waiting;
  });

  test("it shows each batch, its gate, each host, and the failures of the budget", async () => {
    allowed = ["GetClusterRollout"];
    renderPage();
    expect(await screen.findByText("Failures 0 of 1")).toBeDefined();
    expect(screen.getByText("Revision 7")).toBeDefined();
    expect(screen.getByText("web-01")).toBeDefined();
    expect(screen.getByText("192.0.2.12")).toBeDefined();
    expect(screen.getByText("Batch 2 waits for an approval")).toBeDefined();
    expect(screen.getByText(/by alice/)).toBeDefined();
  });

  test("a host that upgrades shows its versions, its step, its jobs and its migrations", async () => {
    allowed = ["GetClusterRollout"];
    rollout = {
      ...waiting,
      batches: [
        {
          ...waiting.batches[0],
          ended: "2026-12-29T09:02:00Z",
          hosts: [
            {
              machine_id: "d530664edc1c431eb5ef1e9dfd6617a5",
              address: "192.0.2.11",
              state: "running",
              step: "quiet",
              jobs: 2,
              from: "0.2.0",
              to: "0.3.0",
              started: "2026-12-29T09:00:30Z",
              migrations: [
                {
                  number: 5,
                  name: "move-audit-log",
                  module: "github.com/osapi-io/osapi",
                  state: "pending",
                  why: "the install did not run it yet",
                },
              ],
            },
          ],
        },
        waiting.batches[1],
      ],
    };
    renderPage();
    expect(await screen.findByText("0.2.0 to 0.3.0")).toBeDefined();
    expect(screen.getByText("quiet · 2 jobs")).toBeDefined();
    expect(screen.getByText(/0005 move-audit-log/)).toBeDefined();
    expect(screen.getByText(/the install did not run it yet/)).toBeDefined();
    expect(screen.getByText(/ended/)).toBeDefined();
  });

  test("a role that may only read has no Approve and no Deny", async () => {
    allowed = ["GetClusterRollout"];
    renderPage();
    await screen.findByText("Batch 2 waits for an approval");
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Deny" })).toBeNull();
  });

  test("an admin approves the pending gate", async () => {
    allowed = admin;
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Approve" }));
    await waitFor(() => expect(approveClusterGate).toHaveBeenCalledTimes(1));
    expect(approveClusterGate.mock.calls[0]).toEqual(["7-2"] as never);
  });

  test("an admin denies the pending gate with a reason, and Deny is off with none", async () => {
    allowed = admin;
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Deny" }));
    const deny = screen.getByRole("button", {
      name: "Deny",
    }) as HTMLButtonElement;
    expect(deny.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText("Reason"), {
      target: { value: "the canary logs errors" },
    });
    fireEvent.click(deny);
    await waitFor(() => expect(denyClusterGate).toHaveBeenCalledTimes(1));
    expect(denyClusterGate.mock.calls[0]).toEqual([
      "7-2",
      { reason: "the canary logs errors" },
    ]);
  });

  test("a refusal shows in the card", async () => {
    allowed = admin;
    approveClusterGate.mockImplementationOnce(async () => ({
      status: 404,
      data: {
        error: "the rollout has no pending gate with the ID 7-2",
      } as never,
    }));
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Approve" }));
    expect(
      await screen.findByText(
        "the rollout has no pending gate with the ID 7-2",
      ),
    ).toBeDefined();
  });

  test("an admin resumes a rollout with a failed host, after a question", async () => {
    allowed = [...admin, "ResumeClusterRollout"];
    rollout = {
      ...waiting,
      state: "stopped",
      gate: undefined,
      resumable: true,
    };
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Resume" }));
    expect(await screen.findByText("Resume revision 7")).toBeDefined();
    const confirm = screen.getAllByRole("button", { name: "Resume" });
    fireEvent.click(confirm[confirm.length - 1]);
    await waitFor(() => expect(resumeClusterRollout).toHaveBeenCalledTimes(1));
    expect(resumeClusterRollout.mock.calls[0]).toEqual([7]);
  });

  test("a rollout with nothing to retry has no Resume", async () => {
    allowed = [...admin, "ResumeClusterRollout"];
    renderPage();
    await screen.findByText("Batch 2 waits for an approval");
    expect(screen.queryByRole("button", { name: "Resume" })).toBeNull();
  });

  test("the Migrations tab shows the state of each migration on each host", async () => {
    allowed = ["GetClusterRollout", "ListClusterMigrations"];
    renderPage();
    fireEvent.click(await screen.findByRole("tab", { name: /^Migrations/ }));
    expect(await screen.findByText(/the files differ/)).toBeDefined();
  });

  test("a list of the migrations that fails shows its error in the tab, with Retry", async () => {
    allowed = ["GetClusterRollout", "ListClusterMigrations"];
    listAnswer = {
      status: 503,
      data: { error: "The config names no bucket for the spec." },
    };
    renderPage();
    fireEvent.click(await screen.findByRole("tab", { name: /^Migrations/ }));
    expect(
      await screen.findByText("The config names no bucket for the spec."),
    ).toBeDefined();
    // Retry reads the list again, and the table replaces the error.
    listAnswer = { status: 200, data: migrations };
    fireEvent.click(screen.getByRole("button", { name: /Retry/ }));
    expect(await screen.findByText(/the files differ/)).toBeDefined();
    expect(
      screen.queryByText("The config names no bucket for the spec."),
    ).toBeNull();
  });

  test("a role that cannot list the migrations has no Migrations tab", async () => {
    allowed = ["GetClusterRollout"];
    renderPage();
    await screen.findByText("Revision 7");
    expect(screen.queryByRole("tab", { name: /^Migrations/ })).toBeNull();
  });

  test("a spec with no plan says so", async () => {
    allowed = ["GetClusterRollout"];
    rollout = {
      revision: 0,
      state: "none",
      failures: 0,
      max_failures: 0,
      batches: [],
    };
    renderPage();
    expect(
      await screen.findByText("The Cluster spec has no rollout."),
    ).toBeDefined();
  });

  test("a role that cannot read the rollout sees no page", () => {
    allowed = [];
    renderPage();
    expect(screen.queryByText("Revision 7")).toBeNull();
  });
});
