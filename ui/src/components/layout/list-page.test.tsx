import { describe, expect, test } from "bun:test";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { ListPage } from "@/components/layout/list-page";
import { WithCatalog } from "@/test/with-catalog";

interface Row {
  name: string;
  status: string;
}

const rows: Row[] = [
  { name: "keycache", status: "paused" },
  { name: "hostname", status: "healthy" },
];

function Where() {
  const l = useLocation();
  return <p data-testid="where">{l.pathname + l.search}</p>;
}

function show(
  path = "/things?offset=20",
  to: (r: Row) => string | undefined = (r) => `/things/${r.name}`,
) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <WithCatalog>
        <Routes>
          <Route
            path="/things"
            element={
              <ListPage
                title="Things"
                description="Each thing."
                filter={{
                  options: [
                    { value: "healthy", count: 1 },
                    { value: "paused", count: 1 },
                  ],
                  total: 2,
                }}
                tabs={{
                  tabs: [{ id: "a", label: "A", count: 2 }],
                  active: "a",
                  onChange: () => {},
                }}
                rows={rows}
                getRowKey={(r) => r.name}
                status={(r) => r.status}
                name={(r) => r.name}
                to={to}
                columns={[{ header: "Kind", cell: () => "K" }]}
                page={{ limit: 20, total: 45 }}
              />
            }
          />
          <Route path="/things/:name" element={<p>a thing</p>} />
        </Routes>
        <Where />
      </WithCatalog>
    </MemoryRouter>,
  );
}

describe("ListPage", () => {
  test("the title, the line, the tabs, then Status and Name first", () => {
    show();
    expect(screen.getByRole("heading", { name: "Things" })).toBeTruthy();
    expect(screen.getByText("Each thing.")).toBeTruthy();
    expect(screen.getByRole("tab", { name: /A/ })).toBeTruthy();
    const headers = screen
      .getAllByRole("columnheader")
      .map((h) => h.textContent);
    expect(headers.slice(0, 3)).toEqual(["Status", "Name", "Kind"]);
    const first = screen.getAllByRole("row")[1];
    expect(within(first).getByText("Paused")).toBeTruthy();
    expect(
      within(first)
        .getByRole("link", { name: "keycache" })
        .getAttribute("href"),
    ).toBe("/things/keycache");
  });

  test("a chip with its count sets the filter in the URL, from the first page", () => {
    show();
    const chip = screen.getByRole("button", { name: /^Paused/ });
    expect(chip.textContent).toBe("Paused1");
    fireEvent.click(chip);
    expect(screen.getByTestId("where").textContent).toBe(
      "/things?status=paused",
    );
    fireEvent.click(screen.getByRole("button", { name: /^All/ }));
    expect(screen.getByTestId("where").textContent).toBe("/things");
  });

  test("a row opens the page of its thing, by click or Enter", () => {
    show();
    const row = screen.getAllByRole("row")[2];
    fireEvent.keyDown(row, { key: "Enter" });
    expect(screen.getByText("a thing")).toBeTruthy();
  });

  test("only a row with a page looks clickable, and it has → at its end", () => {
    show("/things", (r) =>
      r.name === "keycache" ? "/things/keycache" : undefined,
    );
    const [, withPage, without] = screen.getAllByRole("row");
    expect(withPage.tabIndex).toBe(0);
    expect(withPage.className).toContain("cursor-pointer");
    const cells = withPage.querySelectorAll("td");
    expect(
      cells[cells.length - 1].querySelector(".lucide-arrow-right"),
    ).toBeTruthy();
    expect(withPage.querySelector(".lucide-chevron-right")).toBeNull();
    expect(without.hasAttribute("tabindex")).toBe(false);
    expect(without.className).not.toContain("cursor-pointer");
    expect(without.className).not.toContain("hover:");
    expect(without.querySelector(".lucide-arrow-right")).toBeNull();
    expect(within(without).queryByRole("link")).toBeNull();
    fireEvent.click(without);
    fireEvent.keyDown(without, { key: "Enter" });
    expect(screen.getByTestId("where").textContent).toBe("/things");
  });

  test("one pagination, in the URL", () => {
    show();
    expect(screen.getByText("Page 2 of 3")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Next/ }));
    expect(screen.getByTestId("where").textContent).toBe("/things?offset=40");
  });
});
