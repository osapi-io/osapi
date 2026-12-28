import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { BehaviorList } from "@/components/domain/behavior-list";
import { testCatalog } from "@/test/catalog";

const behavior = testCatalog.behaviors.find(
  (b) => !b.internal && b.methods.length > 0,
)!;

describe("BehaviorList", () => {
  test.each<[string, boolean]>([
    ["a row opens the page of its behavior, with → at its end", true],
    ["a row that the role cannot run opens its page too, with a lock", false],
  ])("%s", (_, allowed) => {
    render(
      <MemoryRouter>
        <BehaviorList
          label="Area"
          behaviors={[behavior]}
          allowed={() => allowed}
        />
      </MemoryRouter>,
    );
    const row = screen.getByRole("link");
    expect(row.getAttribute("href")).toBe(`/behaviors/${behavior.name}`);
    expect(row.className).toContain("focus-visible:outline-2");
    expect(
      row.lastElementChild?.lastElementChild?.getAttribute("class"),
    ).toContain("lucide-arrow-right");
    expect(row.querySelector(".lucide-chevron-right")).toBeNull();
    expect(
      screen.queryByLabelText("Your role can run none of its methods") !== null,
    ).toBe(!allowed);
  });

  test.each<[string, string | undefined, string]>([
    [
      "a behavior of an extension has the tag of its source",
      "acme github.com/acme/osapi-backup@v0.4.0",
      "acmegithub.com/acme/osapi-backup@v0.4.0",
    ],
    ["a built-in has no tag", undefined, ""],
  ])("%s", (_, source, tag) => {
    render(
      <MemoryRouter>
        <BehaviorList
          label="Area"
          behaviors={[{ ...behavior, source }]}
          allowed={() => true}
        />
      </MemoryRouter>,
    );
    expect(screen.queryByTitle(/^From the extension/)?.textContent ?? "").toBe(
      tag,
    );
  });
});
