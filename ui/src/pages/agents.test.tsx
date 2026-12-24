import { describe, expect, mock, test } from "bun:test";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";

const sdk =
  "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";
const real = await import(sdk);
void mock.module(sdk, () => ({
  ...real,
  getAgents: async () => ({
    status: 200,
    data: {
      items: [
        {
          hostname: "web-02",
          state: "Draining",
          labels: { distro: "debian" },
        },
        {
          hostname: "web-01",
          state: "Ready",
          labels: { distro: "ubuntu" },
          os_info: { distribution: "Ubuntu", version: "24.04" },
          load_average: { "1min": 0.5, "5min": 0, "15min": 0 },
          memory: { total: 100, used: 27, free: 73 },
        },
        { hostname: "new-01", state: "Pending" },
      ],
    },
  }),
}));

const { Agents } = await import("@/pages/agents");

let allowed = ["GetAgents"];
const auth = {
  canCall: (op: string) => allowed.includes(op),
} as unknown as AuthState;

function Where() {
  const l = useLocation();
  return <p data-testid="where">{l.pathname + l.search}</p>;
}

function show(path = "/agents") {
  render(
    <MemoryRouter initialEntries={[path]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route path="/agents" element={<Agents />} />
            <Route path="/agents/:h" element={<p>agent page</p>} />
          </Routes>
          <Where />
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const hosts = () =>
  screen
    .getAllByRole("row")
    .slice(1)
    .map((r) => within(r).getAllByRole("cell")[1].textContent);

describe("Agents", () => {
  test("one row for each agent, not the pending hosts", async () => {
    allowed = ["GetAgents"];
    show();
    await screen.findByText("web-01");
    expect(hosts()).toEqual(["web-01", "web-02"]);
    expect(screen.getByTitle("73 B free, 27% in use")).toBeTruthy();
    expect(screen.getAllByText("Ready").length).toBeGreaterThan(0);
    expect(screen.getByText("Ubuntu 24.04")).toBeTruthy();
  });

  test("a state chip filters, in the URL", async () => {
    allowed = ["GetAgents"];
    show();
    fireEvent.click(await screen.findByRole("button", { name: /Draining/ }));
    expect(screen.getByTestId("where").textContent).toBe(
      "/agents?status=Draining",
    );
    expect(hosts()).toEqual(["web-02"]);
  });

  test("a label chip filters and does not open the agent", async () => {
    allowed = ["GetAgents"];
    show();
    fireEvent.click(
      await screen.findByRole("button", { name: "distro:ubuntu" }),
    );
    expect(screen.getByTestId("where").textContent).toBe(
      "/agents?label=distro%3Aubuntu",
    );
    expect(hosts()).toEqual(["web-01"]);
  });

  test("a row opens the page of the agent", async () => {
    allowed = ["GetAgents"];
    show();
    fireEvent.click((await screen.findByText("Ubuntu 24.04")).closest("tr")!);
    expect(screen.getByText("agent page")).toBeTruthy();
  });

  test("Cards and Table switch the view, kept in local storage", async () => {
    allowed = ["GetAgents"];
    localStorage.clear();
    show();
    await screen.findByText("Ubuntu 24.04");
    fireEvent.click(screen.getByRole("button", { name: "Cards" }));
    expect(screen.queryByRole("table")).toBeNull();
    expect(screen.getByRole("link", { name: "web-01" })).toBeTruthy();
    expect(localStorage.getItem("osapi.agents.view")).toBe("cards");
    cleanup();
    show();
    await screen.findByRole("link", { name: "web-01" });
    expect(screen.queryByRole("table")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Table" }));
    expect(screen.getByRole("table")).toBeTruthy();
  });

  test("a role that may not list the agents is refused", () => {
    allowed = [];
    show();
    expect(screen.getByText("Insufficient permissions")).toBeTruthy();
  });
});
