import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { FailedJobsCard } from "@/components/domain/failed-jobs-card";
import type { JobStats } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

const jobs: JobStats = {
  total: 128,
  submitted: 3,
  processing: 1,
  completed: 120,
  failed: 3,
  not_found: 1,
  dlq: 0,
};

const show = (canList: boolean) =>
  render(
    <MemoryRouter>
      <WithCatalog>
        <FailedJobsCard jobs={jobs} canList={canList} />
      </WithCatalog>
    </MemoryRouter>,
  );

describe("FailedJobsCard", () => {
  test("counts the failed jobs, and the not_found jobs apart", () => {
    const { container } = show(true);
    const text = container.textContent ?? "";
    expect(text).toContain("Failed jobs3");
    expect(text).toContain("of 128: 120 completed, 3 submitted, 1 not found");
  });

  test("links the card to the failed jobs and the count to the not_found jobs", () => {
    show(true);
    expect(screen.getByLabelText("Failed jobs").getAttribute("href")).toBe(
      "/admin/jobs?status=failed",
    );
    expect(
      screen
        .getByText("not found", { exact: false })
        .closest("a")
        ?.getAttribute("href"),
    ).toBe("/admin/jobs?status=not_found");
  });

  test("has no link for a role that may not read the jobs", () => {
    const { container } = show(false);
    expect(container.querySelector("a")).toBeNull();
    expect(container.textContent).toContain("1 not found");
  });
});
