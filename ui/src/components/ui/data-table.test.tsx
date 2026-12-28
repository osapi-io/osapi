import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { DataTable } from "@/components/ui/data-table";

type Row = { id: string; name: string };
const columns = [{ header: "Name", cell: (r: Row) => r.name }];

describe("DataTable", () => {
  test("a row for each item, under its headers", () => {
    render(
      <DataTable
        columns={columns}
        rows={[
          { id: "1", name: "web-01" },
          { id: "2", name: "web-02" },
        ]}
        getRowKey={(r) => r.id}
      />,
    );
    expect(screen.getByText("Name")).toBeTruthy();
    expect(screen.getByText("web-01")).toBeTruthy();
    expect(screen.getByText("web-02")).toBeTruthy();
  });

  test("an empty table says so, as the CLI does", () => {
    render(
      <DataTable columns={columns} rows={[]} getRowKey={(r: Row) => r.id} />,
    );
    expect(screen.getByText("None.")).toBeTruthy();
  });

  test("a click on a row gives the row", () => {
    const onRowClick = mock(() => {});
    render(
      <DataTable
        columns={columns}
        rows={[{ id: "1", name: "web-01" }]}
        getRowKey={(r) => r.id}
        onRowClick={onRowClick}
      />,
    );
    fireEvent.click(screen.getByText("web-01"));
    expect(onRowClick).toHaveBeenCalledWith({ id: "1", name: "web-01" });
  });

  const expandable = (open: string | null, onRowClick = mock(() => {})) => {
    const { container } = render(
      <DataTable
        columns={columns}
        rows={[
          { id: "1", name: "web-01" },
          { id: "2", name: "web-02" },
        ]}
        getRowKey={(r) => r.id}
        onRowClick={onRowClick}
        expanded={(r) => (r.id === open ? <p>detail {r.name}</p> : undefined)}
      />,
    );
    const row = (name: string) => screen.getByText(name).closest("tr")!;
    return { container, row, onRowClick };
  };

  test("an expandable row has a chevron that turns down when it is open", () => {
    const { row } = expandable("1");
    const chevron = (name: string) => row(name).querySelector("svg")!;
    expect(row("web-01").getAttribute("aria-expanded")).toBe("true");
    expect(chevron("web-01").getAttribute("class")).toContain("rotate-90");
    expect(row("web-02").getAttribute("aria-expanded")).toBe("false");
    expect(chevron("web-02").getAttribute("class")).not.toContain("rotate-90");
    expect(screen.getByText("detail web-01")).toBeDefined();
  });

  test("a row that you can click takes focus, with a visible hover and one height", () => {
    const { row } = expandable(null);
    expect(row("web-01").tabIndex).toBe(0);
    expect(row("web-01").className).toContain("hover:bg-white/[0.06]");
    expect(row("web-01").className).toContain("focus-visible:outline-2");
    expect(row("web-01").className).toContain("h-10");
  });

  test.each<[string, string, number]>([
    ["Enter on a row opens it", "Enter", 1],
    ["Space on a row opens it", " ", 1],
    ["another key does nothing", "a", 0],
  ])("%s", (_, key, calls) => {
    const { row, onRowClick } = expandable(null);
    fireEvent.keyDown(row("web-02"), { key });
    expect(onRowClick).toHaveBeenCalledTimes(calls);
    if (calls) {
      expect(onRowClick).toHaveBeenCalledWith({ id: "2", name: "web-02" });
    }
  });

  test.each<[string, boolean]>([
    ["a row that onRowClick takes looks clickable", true],
    ["a row that onRowClick does not take does not look clickable", false],
  ])("%s", (_, takes) => {
    const onRowClick = mock(() => {});
    render(
      <DataTable
        columns={columns}
        rows={[{ id: "1", name: "web-01" }]}
        getRowKey={(r) => r.id}
        onRowClick={onRowClick}
        clickable={() => takes}
      />,
    );
    const row = screen.getByText("web-01").closest("tr")!;
    expect(row.hasAttribute("tabindex")).toBe(takes);
    expect(row.className.includes("cursor-pointer")).toBe(takes);
    expect(row.className.includes("hover:")).toBe(takes);
    expect(row.className.includes("focus-visible:")).toBe(takes);
    fireEvent.click(row);
    fireEvent.keyDown(row, { key: "Enter" });
    expect(onRowClick).toHaveBeenCalledTimes(takes ? 2 : 0);
  });

  test("a key in a control of the row is the control's", () => {
    const onRowClick = mock(() => {});
    render(
      <DataTable
        columns={[
          {
            header: "Action",
            cell: (r: Row) => <button type="button">run {r.name}</button>,
          },
        ]}
        rows={[{ id: "1", name: "web-01" }]}
        getRowKey={(r) => r.id}
        onRowClick={onRowClick}
      />,
    );
    fireEvent.keyDown(screen.getByText("run web-01"), { key: "Enter" });
    expect(onRowClick).not.toHaveBeenCalled();
  });

  test("a wide table scrolls in its card", () => {
    const { container } = expandable(null);
    expect(
      container.querySelector("table")?.parentElement?.className,
    ).toContain("overflow-x-auto");
  });

  test("a table with no row click has no chevron and takes no focus", () => {
    const { container } = render(
      <DataTable
        columns={columns}
        rows={[{ id: "1", name: "web-01" }]}
        getRowKey={(r) => r.id}
      />,
    );
    const row = screen.getByText("web-01").closest("tr")!;
    expect(row.hasAttribute("tabindex")).toBe(false);
    expect(row.hasAttribute("aria-expanded")).toBe(false);
    expect(container.querySelector("svg")).toBeNull();
  });
});
