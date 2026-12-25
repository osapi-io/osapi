import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useParams } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";
import type { Admission as Record } from "@/sdk/gen/schemas";

const rec = (r: Partial<Record>): Record => ({
  hostname: "web-01",
  machine_id: "a1",
  fingerprint: "SHA256:abcdefghijklmnopqrstuvwxyz",
  online: true,
  state: "admitted",
  last_seen: new Date(Date.now() - 7_000).toISOString(),
  ...r,
});

const items = [
  rec({ hostname: "web-03", machine_id: "c3", state: "revoked" }),
  rec({ hostname: "web-01", machine_id: "a1", state: "admitted" }),
  rec({ hostname: "web-02", machine_id: "b2", state: "pending" }),
];

const path = "@/sdk/gen/admission-api-admission/admission-api-admission";
const real = await import(path);
// The API counts more of each state than the list has, so a count of the
// list shows.
void mock.module(path, () => ({
  ...real,
  getAdmissions: async () => ({
    status: 200,
    data: {
      items,
      total_items: 11,
      state_counts: { pending: 4, admitted: 6, revoked: 1 },
    },
  }),
}));

const { Admission } = await import("@/pages/admission");

const auth = {
  canCall: (op: string) => ["GetAdmissions", "AdmitMachine"].includes(op),
} as unknown as AuthState;

/** The page of a machine, as the route gives it its machine ID. */
function Machine() {
  return <p>the page of {useParams().machineId}</p>;
}

function renderPage() {
  render(
    <MemoryRouter initialEntries={["/admission"]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route path="/admission" element={<Admission />} />
            <Route path="/admission/:machineId" element={<Machine />} />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

/** The hosts of the table, in order. */
const hosts = () =>
  screen
    .getAllByRole("row")
    .map((r) => r.textContent?.match(/web-0\d/)?.[0])
    .filter(Boolean);

describe("Admission", () => {
  test("status first, the pending host first, with the age of the last report", async () => {
    renderPage();
    await screen.findByText("web-02");
    expect(hosts()).toEqual(["web-02", "web-01", "web-03"]);
    const headers = screen
      .getAllByRole("columnheader")
      .map((h) => h.textContent);
    expect(headers.slice(0, 2)).toEqual(["Status", "Host"]);
    const row = screen.getByText("web-01").closest("tr")!;
    expect(row.textContent).toContain("7s ago");
  });

  test("a chip for each state has its count, and shows only its hosts", async () => {
    renderPage();
    await screen.findByText("web-02");
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: /^Admitted/ }).textContent,
      ).toBe("Admitted6"),
    );
    const chips = screen
      .getAllByRole("button", { pressed: false })
      .concat(screen.getAllByRole("button", { pressed: true }))
      .map((c) => c.textContent)
      .sort();
    expect(chips).toEqual(
      ["All11", "Pending4", "Admitted6", "Rejected0", "Revoked1"].sort(),
    );
    fireEvent.click(screen.getByRole("button", { name: /Revoked/ }));
    expect(hosts()).toEqual(["web-03"]);
  });

  test("a row has no menu: the page of the machine has the actions", async () => {
    renderPage();
    await screen.findByText("web-01");
    expect(screen.queryByRole("button", { name: /Actions for/ })).toBeNull();
  });

  test("a row opens the page of its machine", async () => {
    renderPage();
    fireEvent.click((await screen.findByText("web-02")).closest("tr")!);
    expect(await screen.findByText("the page of b2")).toBeTruthy();
  });
});
