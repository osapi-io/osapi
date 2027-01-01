import { beforeEach, describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { WithCatalog } from "@/test/with-catalog";
import type {
  ClusterMigrationHost,
  ClusterMigrationPlan,
} from "@/sdk/gen/schemas";

const move = {
  number: 5,
  name: "move-audit-log",
  module: "github.com/osapi-io/osapi",
  doc: "Move the audit log",
};
const pendingID = "d530664edc1c431eb5ef1e9dfd6617a5";
const hosts: ClusterMigrationHost[] = [
  {
    host: "ops-01",
    address: "192.0.2.10",
    machine_id: "eccbc87e4b5ce2fe28308fd9f2a7baf3",
    agent: true,
    migrations: [{ ...move, state: "ran", build: "v0.7.0" }],
  },
  {
    host: "web-01",
    address: "192.0.2.11",
    machine_id: pendingID,
    agent: true,
    migrations: [
      { ...move, state: "pending", why: "the install did not run it yet" },
    ],
  },
  {
    host: "192.0.2.12",
    address: "192.0.2.12",
    machine_id: "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46",
    agent: false,
    migrations: [],
  },
  {
    host: "lab-01",
    machine_id: "8277e0910d750195b448797616e091ad",
    agent: true,
    note: "the agent sends no row of the ledger",
    migrations: [{ ...move, state: "pending" }],
  },
];

let answer: { status: number; data: ClusterMigrationPlan | { error: string } };
const getClusterMigration = mock(async (_name: string) => answer);
const path = "@/sdk/gen/cluster-api-cluster/cluster-api-cluster";
const real = await import(path);
void mock.module(path, () => ({ ...real, getClusterMigration }));

const { ClusterMigrations } =
  await import("@/components/domain/cluster-migrations");

function renderTable(canPlan = true) {
  render(
    <MemoryRouter>
      <WithCatalog>
        <ClusterMigrations hosts={hosts} canPlan={canPlan} />
      </WithCatalog>
    </MemoryRouter>,
  );
}

const row = (name: string) => screen.getByText(name).closest("tr")!;

describe("ClusterMigrations", () => {
  beforeEach(() => {
    getClusterMigration.mockClear();
    answer = {
      status: 200,
      data: {
        name: "move-audit-log",
        hosts: [
          {
            host: "web-01",
            machine_id: pendingID,
            agent: true,
            migrations: [
              {
                ...move,
                state: "pending",
                changes: [
                  "/var/lib/osapi/audit.log: move to /var/lib/osapi/audit/audit.log",
                ],
              },
            ],
          },
          {
            host: "lab-01",
            machine_id: "8277e0910d750195b448797616e091ad",
            agent: true,
            note: "the build of the agent does not have the migration",
            migrations: [],
          },
        ],
      },
    };
  });

  test("each host has the state of each migration, its agent and its note", () => {
    renderTable();
    expect(screen.getByText("ops-01")).toBeDefined();
    expect(screen.getAllByText(/0005 move-audit-log/)).toHaveLength(3);
    expect(screen.getByText(/the install did not run it yet/)).toBeDefined();
    expect(row("192.0.2.12").textContent).toContain("no");
    expect(
      screen.getByText("the agent sends no row of the ledger"),
    ).toBeDefined();
  });

  test("a host where a migration did not run expands to what it changes there", async () => {
    renderTable();
    fireEvent.click(row("web-01"));
    expect(
      await screen.findByText(
        "/var/lib/osapi/audit.log: move to /var/lib/osapi/audit/audit.log",
      ),
    ).toBeDefined();
    expect(getClusterMigration).toHaveBeenCalledWith("move-audit-log");
    fireEvent.click(row("lab-01"));
    expect(
      await screen.findByText(
        "the build of the agent does not have the migration",
      ),
    ).toBeDefined();
    // The page read the plan of the migration one time.
    expect(getClusterMigration).toHaveBeenCalledTimes(1);
  });

  test("a read of the plan that fails shows its error", async () => {
    answer = { status: 403, data: { error: "Insufficient permissions" } };
    renderTable();
    fireEvent.click(row("web-01"));
    expect(await screen.findByText("Insufficient permissions")).toBeDefined();
  });

  test("a host where each migration ran, and a role with no plan, do not expand", () => {
    renderTable(false);
    expect(row("web-01").hasAttribute("aria-expanded")).toBe(false);
    fireEvent.click(row("web-01"));
    expect(getClusterMigration).not.toHaveBeenCalled();
  });
});
