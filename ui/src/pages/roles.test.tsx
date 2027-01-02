import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { WithCatalog } from "@/test/with-catalog";

void mock.module("@/hooks/use-vim-scroll", () => ({ useVimScroll: () => {} }));

const { Roles } = await import("@/pages/roles");
const { RolePage } = await import("@/pages/role");

const auth = {
  role: { name: "admin", label: "Admin", permissions: new Set(["file:read"]) },
  tokenRoles: ["admin"],
  tokenTargets: [],
} as unknown as AuthState;

function show(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <AuthContext.Provider value={auth}>
        <WithCatalog>
          <Routes>
            <Route path="/roles" element={<Roles />} />
            <Route path="/roles/:name" element={<RolePage />} />
          </Routes>
        </WithCatalog>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

const cells = () =>
  screen
    .getAllByRole("row")
    .slice(1)
    .map((r) =>
      within(r)
        .getAllByRole("cell")
        .slice(0, 2)
        .map((c) => c.textContent),
    );

describe("Roles", () => {
  test("a row for each role, the role of the session Active, and the session", () => {
    show("/roles");
    expect(cells()).toEqual([
      ["Active", "admin"],
      ["Available", "read"],
      ["Available", "observer"],
    ]);
    expect(
      screen.getByText(
        /The role Admin, with 1 permission, from the token roles admin, on each host/,
      ),
    ).toBeTruthy();
  });

  test("a status chip filters the roles", () => {
    show("/roles");
    fireEvent.click(screen.getByRole("button", { name: /^Available/ }));
    expect(cells().map((c) => c[1])).toEqual(["read", "observer"]);
  });

  test("a row opens the page of the role, with each permission", () => {
    show("/roles");
    fireEvent.click(screen.getByText("read").closest("tr")!);
    expect(screen.getByRole("heading", { name: "read" })).toBeTruthy();
    expect(screen.getByText("objectstore:read")).toBeTruthy();
    expect(screen.queryByText("objectstore:write")).toBeNull();
    expect(screen.getByRole("tab", { name: /Raw/ })).toBeTruthy();
  });

  test("a name that the catalog does not have says so", () => {
    show("/roles/nobody");
    expect(screen.getByText("The catalog has no role nobody.")).toBeTruthy();
  });
});
