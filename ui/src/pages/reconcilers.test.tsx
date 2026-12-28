import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";
import type { ReconcilerStatus } from "@/sdk/gen/schemas";

const row = (r: Partial<ReconcilerStatus>): ReconcilerStatus => ({
  name: "hostname",
  description: "Renames each machine.",
  kind: "AgentHostname",
  process: "controller",
  mode: "leader",
  leader: "controller-01",
  runs_on: "the controller that holds the lease: controller-01",
  status: "healthy",
  paused: false,
  no_pause: false,
  queue: 0,
  keys: 2,
  ...r,
});

const items = [
  row({
    name: "nats-cert",
    process: "nats",
    mode: "each",
    runs_on: "each NATS server: nats-01",
    status: "paused",
    paused: true,
  }),
  row({
    name: "hostname",
    source: "acme github.com/acme/osapi-backup@v0.4.0",
    ready: 1,
    status: "error",
    last_error: "web-02: the hostname is held",
  }),
  row({
    name: "agent-config",
    process: "agent",
    mode: "each",
    runs_on: "each agent: web-01",
    keys: 0,
  }),
];

const path = "@/sdk/gen/reconciler-api-reconciler/reconciler-api-reconciler";
const real = await import(path);
void mock.module(path, () => ({
  ...real,
  getReconcilers: async () => ({
    status: 200,
    data: {
      items,
      total_items: 3,
      status_counts: { healthy: 1, paused: 1, error: 1 },
    },
  }),
}));

const { Reconcilers } = await import("@/pages/reconcilers");

const auth = {
  canCall: (op: string) =>
    op.endsWith("Reconcilers") || op.endsWith("Reconciler"),
} as unknown as AuthState;

function Path() {
  const l = useLocation();
  return <p data-testid="path">{l.pathname + l.search}</p>;
}

function renderList() {
  render(
    <MemoryRouter initialEntries={["/reconcilers"]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route
              path="*"
              element={
                <>
                  <Reconcilers />
                  <Path />
                </>
              }
            />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

describe("Reconcilers", () => {
  test("the rows are in groups by process, each group under its heading", async () => {
    renderList();
    await screen.findByText("nats-cert");
    // A group row is one cell; a row of a loop has its name second.
    const order = screen
      .getAllByRole("row")
      .slice(1)
      .map((r) => {
        const cells = within(r).getAllByRole("cell");
        return cells.length === 1
          ? cells[0].textContent
          : cells[1].textContent?.split(" ")[0];
      });
    expect(order).toEqual([
      "Agent · 1",
      "agent-config",
      "Controller · 1",
      "hostname",
      "NATS · 1",
      "nats-cert",
    ]);
  });

  test.each<[string, string, string]>([
    ["a paused loop is amber", "nats-cert", "Paused"],
    ["a loop with an error is red", "hostname", "Error"],
    ["a loop with neither is healthy", "agent-config", "Healthy"],
  ])("the status column: %s", async (_, name, status) => {
    renderList();
    const r = (await screen.findByText(name)).closest("tr")!;
    expect(within(r).getAllByRole("cell")[0].textContent).toBe(status);
  });

  test("a reconciler of an extension has the tag of its source, and a built-in none", async () => {
    renderList();
    const r = (await screen.findByText("hostname")).closest("tr")!;
    expect(
      within(r).getByTitle(
        "From the extension acme github.com/acme/osapi-backup@v0.4.0",
      ),
    ).toBeTruthy();
    const plain = screen.getByText("agent-config").closest("tr")!;
    expect(within(plain).queryByTitle(/^From the extension/)).toBeNull();
  });

  test("a row has the kind with the name, the runs_on of the API and its keys ready", async () => {
    renderList();
    const r = (await screen.findByText("hostname")).closest("tr")!;
    expect(r.textContent).toContain("AgentHostname");
    expect(r.textContent).toContain(
      "the controller that holds the lease: controller-01",
    );
    expect(r.textContent).toContain("1/2");
    const each = screen.getByText("nats-cert").closest("tr")!;
    expect(each.textContent).toContain("each NATS server: nats-01");
    // The API leaves out a ready of 0.
    expect(each.textContent).toContain("0/2");
    expect(screen.getByRole("columnheader", { name: "Ready" })).toBeTruthy();
  });

  test("a status chip, with its count, filters in the URL", async () => {
    renderList();
    await screen.findByText("nats-cert");
    const paused = screen.getByRole("button", { name: /^Paused/ });
    expect(paused.textContent).toBe("Paused1");
    fireEvent.click(paused);
    expect(screen.getByTestId("path").textContent).toBe(
      "/reconcilers?status=paused",
    );
    expect(screen.queryByText("hostname")).toBeNull();
    expect(screen.getByText("nats-cert")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /^All/ }));
    expect(screen.getByText("hostname")).toBeTruthy();
  });

  test("a row has no button, and opens the page of its reconciler", async () => {
    renderList();
    const r = (await screen.findByText("hostname")).closest("tr")!;
    expect(r.querySelector("button")).toBeNull();
    fireEvent.click(r);
    expect(screen.getByTestId("path").textContent).toBe(
      "/reconcilers/hostname",
    );
  });
});
