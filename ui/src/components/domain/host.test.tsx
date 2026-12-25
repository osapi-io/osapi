import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { Host } from "@/components/domain/host";

const id = "238f027c5e1a4c0f9d3b6a7e8c1d2f30";
const names = new Map([[id, "web-01"]]);

describe("Host", () => {
  test.each<[string, string, string, string | null]>([
    [
      "a known machine ID shows its hostname, with the ID in its tooltip",
      id,
      "web-01",
      id,
    ],
    [
      "a key that ends with one shows the hostname",
      `accepted.${id}`,
      "accepted.web-01",
      `accepted.${id}`,
    ],
    [
      "an unknown ID shows as the ID, with no copy",
      "9a1b2c3d",
      "9a1b2c3d",
      null,
    ],
  ])("%s", (_, value, shown, tooltip) => {
    render(<Host id={value} names={names} />);
    const text = screen.getByText(shown);
    expect(text.getAttribute("title")).toBe(tooltip);
    expect(screen.queryByRole("button") !== null).toBe(tooltip !== null);
  });

  test("copy copies the machine ID, not the hostname", () => {
    const writeText = mock(async () => {});
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
    render(<Host id={id} names={names} />);
    fireEvent.click(screen.getByRole("button", { name: `Copy ${id}` }));
    expect(writeText).toHaveBeenCalledWith(id);
  });
});
