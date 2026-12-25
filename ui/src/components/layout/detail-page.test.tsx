import { describe, expect, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { DetailPage } from "@/components/layout/detail-page";
import { WithCatalog } from "@/test/with-catalog";

describe("DetailPage", () => {
  test("a breadcrumb, the title with its status and actions, Overview first and Raw last", () => {
    render(
      <MemoryRouter>
        <WithCatalog>
          <DetailPage
            parent={{ label: "Reconcilers", to: "/reconcilers" }}
            title="keycache"
            status="paused"
            subtitle="AgentKeyCache"
            actions={<button type="button">Resume</button>}
            tabs={[
              { id: "overview", label: "Overview", content: <p>overview</p> },
              { id: "keys", label: "Keys", count: 6, content: <p>keys</p> },
            ]}
            raw={{ kind: "AgentKeyCache" }}
          />
        </WithCatalog>
      </MemoryRouter>,
    );
    const crumb = screen.getByRole("navigation", { name: "Breadcrumb" });
    expect(crumb.textContent).toBe("Reconcilerskeycache");
    expect(
      screen.getByRole("link", { name: "Reconcilers" }).getAttribute("href"),
    ).toBe("/reconcilers");
    expect(screen.getByRole("heading", { name: "keycache" })).toBeTruthy();
    expect(screen.getByText("Paused")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Resume" })).toBeTruthy();
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual([
      "Overview",
      "Keys6",
      "Raw",
    ]);
    expect(screen.getByText("overview")).toBeTruthy();
    fireEvent.click(screen.getByRole("tab", { name: "Raw" }));
    expect(screen.getByText(/"AgentKeyCache"/)).toBeTruthy();
  });
});
