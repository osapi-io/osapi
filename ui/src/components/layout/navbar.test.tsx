import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { CommandRegistryProvider } from "@/lib/command-registry";
import { useCommandRegistry } from "@/hooks/use-commands";
import { WithCatalog } from "@/test/with-catalog";

const agentsPath =
  "@/sdk/gen/agent-management-api-agent-operations/agent-management-api-agent-operations";
const realAgents = await import(agentsPath);
const getAgents = mock(async () => ({
  status: 200,
  data: {
    items: [
      { hostname: "web-02", machine_id: "b2" },
      { hostname: "web-01", machine_id: "a1" },
    ],
    total_items: 2,
  },
}));
void mock.module(agentsPath, () => ({ ...realAgents, getAgents }));

const reconcilersPath =
  "@/sdk/gen/reconciler-api-reconciler/reconciler-api-reconciler";
const realReconcilers = await import(reconcilersPath);
void mock.module(reconcilersPath, () => ({
  ...realReconcilers,
  getReconcilers: async () => ({
    status: 200,
    data: { items: [{ name: "hostname" }] },
  }),
}));

const { Navbar } = await import("@/components/layout/navbar");

let allowed: string[] = [];
const auth = {
  role: {
    name: "operator",
    label: "operator",
    description: "Looks after hosts.",
    permissions: new Set(["job:read", "job:write"]),
  },
  roleOverride: null,
  setRoleOverride: () => {},
  clearToken: () => {},
  tokenRoles: ["operator"],
  canCall: (operation: string) => allowed.includes(operation),
} as unknown as AuthState;

/** The entries of the palette, as buttons that run them, and the path. */
function Palette() {
  const { commands } = useCommandRegistry();
  const { pathname } = useLocation();
  return (
    <>
      <p data-testid="path">{pathname}</p>
      {commands.map((c) => (
        <button key={c.id} data-testid={c.id} onClick={c.action}>
          {c.category}: {c.name}
        </button>
      ))}
    </>
  );
}

function wrapper(path: string) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return (
      <MemoryRouter initialEntries={[path]}>
        <AuthContext.Provider value={auth}>
          <WithCatalog>
            <CommandRegistryProvider>
              {children}
              <Palette />
            </CommandRegistryProvider>
          </WithCatalog>
        </AuthContext.Provider>
      </MemoryRouter>
    );
  };
}

describe("Navbar", () => {
  test.each<[string, string, string[], string[], string[]]>([
    [
      "a page shows when the role may call its operation",
      "/",
      ["GetJobs"],
      ["pages: jobs", "pages: behaviors", "pages: roles"],
      ["pages: reconcilers", "pages: audit log"],
    ],
    [
      "the page that shows is not in the palette",
      "/jobs",
      ["GetJobs", "GetReconcilers"],
      ["pages: dashboard", "pages: reconcilers"],
      ["pages: jobs"],
    ],
  ])("the pages of the palette: %s", (_, path, can, has, hasNot) => {
    allowed = can;
    render(<Navbar />, { wrapper: wrapper(path) });
    for (const name of has) expect(screen.getByText(name)).toBeTruthy();
    for (const name of hasNot) expect(screen.queryByText(name)).toBeNull();
  });

  test.each<[string, string[], string[]]>([
    [
      "each host opens the page of its agent",
      ["GetAgents"],
      ["hosts: web-01", "hosts: web-02"],
    ],
    ["a role that may not list the agents gets no host", [], []],
  ])("the hosts of the palette: %s", async (_, can, hosts) => {
    allowed = can;
    getAgents.mockClear();
    render(<Navbar />, { wrapper: wrapper("/") });
    // The palette reads the hosts only when it opens.
    expect(getAgents).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: /Search/ }));
    if (hosts.length === 0) {
      await new Promise((r) => setTimeout(r, 20));
      expect(getAgents).not.toHaveBeenCalled();
      expect(screen.queryByText(/^hosts:/)).toBeNull();
      return;
    }
    await waitFor(() => expect(screen.getByText(hosts[0])).toBeTruthy());
    expect(screen.getAllByText(/^hosts:/).map((e) => e.textContent)).toEqual(
      hosts,
    );
    fireEvent.click(screen.getByTestId("host:web-01"));
    expect(screen.getByTestId("path").textContent).toBe("/agents/web-01");
  });

  test("each reconciler opens its page, read when the palette opens", async () => {
    allowed = ["GetReconcilers"];
    render(<Navbar />, { wrapper: wrapper("/") });
    expect(screen.queryByText("reconcilers: hostname")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /Search/ }));
    fireEvent.click(await screen.findByText("reconcilers: hostname"));
    expect(screen.getByTestId("path").textContent).toBe(
      "/reconcilers/hostname",
    );
  });

  test("each behavior of the catalog opens its page", () => {
    allowed = [];
    render(<Navbar />, { wrapper: wrapper("/") });
    fireEvent.click(screen.getByText("behaviors: sysctl"));
    expect(screen.getByTestId("path").textContent).toBe("/behaviors/sysctl");
  });

  test("the user menu has the role, the role selector and Sign out", () => {
    allowed = [];
    render(<Navbar />, { wrapper: wrapper("/") });
    // The role may change something, so it has no "read only" badge.
    expect(screen.queryByText("read only")).toBeNull();
    expect(screen.queryByText("Sign out")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /operator/ }));
    expect(screen.getByText("Looks after hosts.")).toBeTruthy();
    expect(screen.getByText("Sign out")).toBeTruthy();
    // Only a token of the admin role picks the role to view as.
    expect(screen.queryByText("View as role")).toBeNull();
    fireEvent.keyDown(screen.getByText("Sign out"), { key: "Escape" });
    expect(screen.queryByText("Sign out")).toBeNull();
  });

  test("a role that may change nothing has a read only badge", () => {
    const perms = auth.role.permissions;
    auth.role.permissions = new Set(["job:read"]);
    render(<Navbar />, { wrapper: wrapper("/") });
    expect(screen.getByText("read only")).toBeTruthy();
    auth.role.permissions = perms;
  });
});
