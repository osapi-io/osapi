import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { ResultCard } from "@/components/domain/result-card";
import type { StaleDeploymentsResponse } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

const show = (run: string, result: unknown) =>
  render(
    <MemoryRouter>
      <WithCatalog>
        <ResultCard run={run} result={result} />
      </WithCatalog>
    </MemoryRouter>,
  ).container.textContent ?? "";

describe("ResultCard", () => {
  test("a stale list shows a row for each item of the response", () => {
    const stale: StaleDeploymentsResponse = {
      items: [
        {
          hostname: "web-01",
          object_name: "app.conf",
          path: "/etc/app/app.conf",
          provider: "file",
          deployed_sha: "aaaaaaaaaaaaaaaa",
          current_sha: "bbbbbbbbbbbbbbbb",
          deployed_at: "2026-12-11T10:00:00Z",
        },
      ],
      total_items: 1,
    };
    const text = show("objectstore.stale", stale);
    expect(text).toContain("1 stale deployment");
    expect(text).toContain("web-01");
    expect(text).toContain("app.conf");
    expect(text).toContain("/etc/app/app.conf");
    expect(text).toContain("sha:bbbbbbbbbbbb");
    expect(
      screen.getByRole("link", { name: "web-01" }).getAttribute("href"),
    ).toBe("/agents/web-01");
  });
});
