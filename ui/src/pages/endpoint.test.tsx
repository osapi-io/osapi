import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { CatalogContext } from "@/lib/catalog-context";
import { buildIndex } from "@/lib/catalog-index";
import { EndpointPage } from "@/pages/endpoint";
import { testCatalog } from "@/test/catalog";
import { greetGroup } from "@/test/endpoint";

const auth = {
  role: { name: "r", label: "operator", permissions: new Set() },
  can: () => false,
  canCall: () => false,
} as unknown as AuthState;

function show(name: string, endpoints = [greetGroup]) {
  render(
    <MemoryRouter initialEntries={[`/endpoints/${name}`]}>
      <AuthContext.Provider value={auth}>
        <CatalogContext.Provider
          value={buildIndex({ ...testCatalog, endpoints })}
        >
          <Routes>
            <Route path="/endpoints/:name" element={<EndpointPage />} />
          </Routes>
        </CatalogContext.Provider>
      </AuthContext.Provider>
    </MemoryRouter>,
  );
}

describe("EndpointPage", () => {
  test("the page has the title, the doc, the name, the area and the tag of the source", () => {
    show("acme.greet");
    expect(screen.getByRole("heading", { name: "Greet API" })).toBeTruthy();
    expect(screen.getByText("The greetings.")).toBeTruthy();
    expect(screen.getByText("acme.greet")).toBeTruthy();
    expect(screen.getByText("Area Node")).toBeTruthy();
    expect(
      screen.getByTitle(
        "From the extension acme github.com/acme/osapi-greet@v0.4.0",
      ),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "Extensions" }).getAttribute("href"),
    ).toBe("/extensions");
  });

  test("each method of the spec is a card, in its order", () => {
    show("acme.greet");
    expect(
      screen.getAllByRole("heading", { level: 3 }).map((h) => h.textContent),
    ).toEqual(["GET /api/acme.greet", "POST /api/acme.greet/{name}"]);
  });

  test("a group with no method says so", () => {
    show("acme.greet", [{ ...greetGroup, methods: [] }]);
    expect(screen.getByText("The group has no method.")).toBeTruthy();
  });

  test("a group that the catalog does not have says so", () => {
    show("acme.tape");
    expect(
      screen.getByText('The catalog has no endpoint group named "acme.tape".'),
    ).toBeTruthy();
  });
});
