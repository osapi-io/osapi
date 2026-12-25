import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { Tabs } from "@/components/ui/tabs";

const tabs = [
  { id: "jobs", label: "Jobs", count: 12 },
  { id: "dlq", label: "Dead letters", count: 0 },
  { id: "system", label: "System" },
];

const show = (active: string) => {
  const onChange = mock((_: string) => {});
  render(<Tabs tabs={tabs} active={active} onChange={onChange} />);
  return onChange;
};

describe("Tabs", () => {
  test("a tab list with the active tab selected, and a count badge", () => {
    show("dlq");
    expect(screen.getByRole("tablist")).toBeDefined();
    const dlq = screen.getByRole("tab", { name: "Dead letters 0" });
    expect(dlq.getAttribute("aria-selected")).toBe("true");
    expect(dlq.tabIndex).toBe(0);
    const jobs = screen.getByRole("tab", { name: "Jobs 12" });
    expect(jobs.getAttribute("aria-selected")).toBe("false");
    expect(jobs.tabIndex).toBe(-1);
    expect(screen.getByRole("tab", { name: "System" })).toBeDefined();
  });

  test("a click selects a tab", () => {
    const onChange = show("jobs");
    fireEvent.click(screen.getByRole("tab", { name: "System" }));
    expect(onChange).toHaveBeenCalledWith("system");
  });

  test.each<[string, string, string, string]>([
    ["ArrowRight moves to the next tab", "jobs", "ArrowRight", "dlq"],
    [
      "ArrowRight from the last tab goes to the first",
      "system",
      "ArrowRight",
      "jobs",
    ],
    [
      "ArrowLeft from the first tab goes to the last",
      "jobs",
      "ArrowLeft",
      "system",
    ],
    ["Home goes to the first tab", "system", "Home", "jobs"],
    ["End goes to the last tab", "jobs", "End", "system"],
  ])("%s", (_, active, key, want) => {
    const onChange = show(active);
    const tab = screen
      .getAllByRole("tab")
      .find((t) => t.getAttribute("aria-selected") === "true")!;
    fireEvent.keyDown(tab, { key });
    expect(onChange).toHaveBeenCalledWith(want);
    expect(document.activeElement?.textContent).toContain(
      tabs.find((t) => t.id === want)!.label,
    );
  });
});
