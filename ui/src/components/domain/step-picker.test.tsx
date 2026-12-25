import { describe, expect, test } from "bun:test";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { StepPicker } from "@/components/domain/step-picker";
import { testIndex } from "@/test/catalog";
import { WithCatalog } from "@/test/with-catalog";

describe("StepPicker", () => {
  test("a behavior shows how many methods of each kind it has, not a mark for each", () => {
    const step = testIndex.steps.find((s) => s.behavior)!;
    const own = testIndex.steps.filter(
      (s) => s.behavior?.name === step.behavior?.name,
    );
    render(
      <MemoryRouter>
        <WithCatalog>
          <StepPicker steps={own} allowed={() => true} onAdd={() => {}} />
        </WithCatalog>
      </MemoryRouter>,
    );
    const marks = screen
      .getAllByRole("img")
      .map((m) => [m.textContent, m.nextElementSibling?.textContent]);
    const want = (["read", "write", "action"] as const)
      .map((k) => [k, own.filter((s) => s.kind === k).length] as const)
      .filter(([, n]) => n > 0)
      .map(([k, n]) => [k[0].toUpperCase(), String(n)]);
    expect(marks).toEqual(want);
    expect(
      screen.getByPlaceholderText("Find a behavior or a method"),
    ).toBeTruthy();
  });
});
