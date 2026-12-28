import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { StatCard } from "@/components/ui/stat-card";

describe("StatCard", () => {
  test.each<[string, string | undefined]>([
    [
      "a tile with a page is one link, with → at its top",
      "/jobs?status=failed",
    ],
    ["a tile with no page is no link and does not change on hover", undefined],
  ])("%s", (_, to) => {
    const { container } = render(
      <MemoryRouter>
        <StatCard label="Failed" value={3} to={to} />
      </MemoryRouter>,
    );
    expect(screen.queryByRole("link")?.getAttribute("href")).toBe(to);
    expect(container.querySelector(".lucide-arrow-right") !== null).toBe(!!to);
    expect(container.querySelector(".lucide-arrow-up-right")).toBeNull();
    expect(container.innerHTML.includes("hover:")).toBe(!!to);
  });
});
