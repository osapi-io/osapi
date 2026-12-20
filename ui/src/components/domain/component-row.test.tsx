import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { ComponentRow } from "@/components/domain/component-row";
import { subRows } from "@/lib/registry";
import { WithCatalog } from "@/test/with-catalog";

describe("ComponentRow", () => {
  test("shows the error of a sub-component that has one", () => {
    const [pki] = subRows({
      type: "controller",
      components: [
        { type: "pki", status: "error", error: "join-requests: no bucket" },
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
});
