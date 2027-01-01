import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { ComponentRow } from "@/components/domain/component-row";
import { subRows } from "@/lib/registry";
import { WithCatalog } from "@/test/with-catalog";

describe("ComponentRow", () => {
  test("shows the error of a sub-component that has one", () => {
    const [pki] = subRows({
      type: "controller",
      fips_approved: null,
      components: [
        {
          type: "pki",
          status: "error",
          error: "join-requests: no bucket",
          fips_approved: null,
        },
      ],
    });
    render(<ComponentRow {...pki!} />, { wrapper: WithCatalog });
    expect(screen.getByText("error")).toBeTruthy();
    expect(screen.getByTitle("join-requests: no bucket")).toBeTruthy();
  });

  test("shows no error of one that is ok", () => {
    render(<ComponentRow name="pki" status="ok" />, { wrapper: WithCatalog });
    expect(screen.queryByTitle("join-requests: no bucket")).toBeNull();
  });

  test("a row with a page is a link in the link color, with an arrow", () => {
    render(
      <MemoryRouter>
        <ComponentRow name="reconcilers" status="ok" to="/reconcilers" />
      </MemoryRouter>,
      { wrapper: WithCatalog },
    );
    const link = screen.getByRole("link", { name: "reconcilers" });
    expect(link.getAttribute("href")).toBe("/reconcilers");
    expect(link.className).toContain("text-heading-1");
    expect(link.querySelector("svg")).toBeTruthy();
  });
});
