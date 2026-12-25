import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { Chip } from "@/components/ui/chip";

describe("Chip", () => {
  test("a static chip is text with an outline, not a button", () => {
    render(<Chip>distro:ubuntu</Chip>);
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.getByText("distro:ubuntu").className).toContain("border");
  });

  test.each<[string, boolean]>([
    ["a filter that is off is filled, and not pressed", false],
    ["a filter that is on is pressed", true],
  ])("%s", (_, active) => {
    const onClick = mock(() => {});
    render(
      <Chip count={3} active={active} onClick={onClick}>
        failed
      </Chip>,
    );
    const chip = screen.getByRole("button", { name: "failed 3" });
    expect(chip.getAttribute("aria-pressed")).toBe(String(active));
    expect(chip.className).toContain("bg-");
    fireEvent.click(chip);
    expect(onClick).toHaveBeenCalledTimes(1);
  });
});
